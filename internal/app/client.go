package app

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/imranbru99/raycast-ai-alternative-source-code/internal/platform"
)

const keyMark = "ts_"

// keyed serves a route for the command-line client. A personal key opens both shelves of
// the person, a key of the workspace only the team shelf.
func (s *service) keyed(pattern string, h func(c *ctx, w who) (any, error)) {
	done := func(c *ctx, w who) error {
		v, err := h(c, w)
		c.W.Header().Set("Cache-Control", "no-store")
		var ue platform.UserError
		switch {
		case err == nil:
			return c.JSON(200, v)
		case errors.As(err, &ue):
			return c.JSON(422, Row{"error": string(ue)})
		case errors.Is(err, platform.ErrNotFound):
			return c.JSON(404, Row{"error": "there is nothing with this name on your shelf or on the team shelf"})
		case errors.Is(err, context.Canceled):
			return nil
		}
		slog.Error("client", "path", c.R.URL.Path, "err", err)
		return c.JSON(500, Row{"error": "internal error"})
	}
	team := s.workspaceKey(pattern, func(c *ctx) error {
		key := strings.TrimPrefix(c.R.Header.Get("Authorization"), "Bearer ")
		return done(c, who{ws: c.WS, name: c.User.S("name"), zone: person(c).zone, limit: "runkey:" + platform.Hash(key), via: "api"})
	})
	s.a.Mux.HandleFunc(pattern, func(w http.ResponseWriter, r *http.Request) {
		key, _ := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !strings.HasPrefix(key, keyMark) {
			team.ServeHTTP(w, r)
			return
		}
		c := &ctx{W: w, R: r, App: s.a}
		k, _ := s.a.DB.One("SELECT k.*,m.role FROM clientkeys k JOIN members m ON m.workspace_id=k.workspace_id AND m.user_id=k.user_id JOIN users u ON u.id=k.user_id AND u.status='active' WHERE k.hash=?", platform.Hash(key))
		if k == nil {
			_ = c.JSON(401, Row{"error": "missing or invalid key"})
			return
		}
		c.WS, _ = s.a.DB.One("SELECT * FROM workspaces WHERE id=?", k.I("workspace_id"))
		c.User, _ = s.a.DB.One("SELECT * FROM users WHERE id=?", k.I("user_id"))
		c.Role = k.S("role")
		if c.WS == nil || c.User == nil || c.WS.S("status") != "active" {
			_ = c.JSON(403, Row{"error": "workspace is not active"})
			return
		}
		if !s.a.Allow("clientkey:"+k.S("id"), 120, time.Minute) {
			w.Header().Set("Retry-After", "60")
			_ = c.JSON(429, Row{"error": "rate limit reached: 120 requests per minute"})
			return
		}
		if k.I("last_used") < platform.Now()-30 {
			_, _ = s.a.DB.Run("UPDATE clientkeys SET last_used=? WHERE id=?", platform.Now(), k.I("id"))
		}
		p := person(c)
		p.via = "client"
		_ = done(c, p)
	})
}

// workspaceKey builds a route that checks keys of the workspace the way the rest of the API
// does. It runs while the program starts, before anything is served.
func (s *service) workspaceKey(pattern string, h platform.Handler) http.Handler {
	outer := s.a.Mux
	defer func() { s.a.Mux = outer }()
	s.a.Mux = http.NewServeMux()
	s.a.API(pattern, "viewer", h)
	return s.a.Mux
}

// named finds an item by its short name. The own shelf comes first, team/name and
// mine/name choose a shelf.
func (s *service) named(w who, slug string) (Row, error) {
	shelf, rest, ok := strings.Cut(slug, "/")
	if !ok {
		shelf, rest = "", slug
	}
	if ok && shelf != "team" && shelf != "mine" {
		return nil, platform.ErrNotFound
	}
	r, err := s.a.DB.One("SELECT * FROM items WHERE workspace_id=?1 AND slug=?2 AND ((scope=0 AND ?4<>'mine') OR (scope=?3 AND ?3<>0 AND ?4<>'team')) ORDER BY scope DESC LIMIT 1", w.ws.I("id"), rest, w.uid, shelf)
	if err == nil && r == nil {
		err = platform.ErrNotFound
	}
	return r, err
}

func (s *service) clientRoutes() {
	a := s.a
	page := func(c *ctx, secret string) error {
		ks, err := a.DB.All("SELECT id,name,prefix,created_at,last_used FROM clientkeys WHERE workspace_id=? AND user_id=? ORDER BY id", c.WSID(), c.UID())
		if err != nil {
			return err
		}
		return c.Render("client", Row{"Title": "Command line", "Keys": ks, "Secret": secret, "Base": a.Cfg.BaseURL})
	}
	a.Member("GET /app/client", "viewer", func(c *ctx) error { return page(c, "") })
	a.Member("POST /app/client", "viewer", func(c *ctx) error {
		name := platform.Trunc(60, c.F("name"))
		if name == "" {
			return fail("Give the key a name, such as the name of the computer.")
		}
		key := keyMark + platform.Token(24)
		n, err := a.DB.Changed("INSERT INTO clientkeys(workspace_id,user_id,name,prefix,hash,created_at) SELECT ?1,?2,?3,?4,?5,?6 WHERE (SELECT COUNT(*) FROM clientkeys WHERE workspace_id=?1 AND user_id=?2)<10", c.WSID(), c.UID(), name, key[:9], platform.Hash(key), platform.Now())
		if err != nil {
			return err
		}
		if n == 0 {
			return fail("You can have 10 keys. Remove one that you no longer use.")
		}
		c.Audit("clientkey.create", name)
		c.W.Header().Set("Cache-Control", "no-store")
		return page(c, key)
	})
	a.Member("POST /app/client/{id}/remove", "viewer", func(c *ctx) error {
		n, err := a.DB.Changed("DELETE FROM clientkeys WHERE id=? AND workspace_id=? AND user_id=?", c.ID("id"), c.WSID(), c.UID())
		if err == nil && n == 0 {
			err = platform.ErrNotFound
		}
		return errOr(err, func() error {
			c.Audit("clientkey.remove", "")
			return c.Go("/app/client", "The key stopped working.")
		})
	})

	s.keyed("GET /api/v1/me", func(c *ctx, w who) (any, error) {
		shelf := "both"
		if w.uid == 0 {
			shelf = "team"
		}
		return Row{"name": w.name, "workspace": c.WS.S("name"), "shelves": shelf, "model": s.model(c.WS).Ready()}, nil
	})
	s.keyed("GET /api/v1/items", func(c *ctx, w who) (any, error) {
		cs, err := s.cards(c.WSID(), w.uid)
		if err != nil {
			return nil, err
		}
		q, kind, out := strings.ToLower(c.F("q")), c.F("kind"), []card{}
		for _, k := range cs {
			if (kind == "" || k.Kind == kind) && strings.Contains(strings.ToLower(k.Name+" "+k.Slug+" "+k.Keywords), q) {
				out = append(out, k)
			}
		}
		return Row{"items": out}, nil
	})
	s.keyed("GET /api/v1/items/{slug...}", func(c *ctx, w who) (any, error) {
		it, err := s.named(w, c.R.PathValue("slug"))
		if err != nil {
			return nil, err
		}
		p, err := parse(it.S("kind"), it.S("body"))
		if err != nil {
			return nil, told(err)
		}
		return Row{"shelf": shelfName(it), "version": it.I("rev"), "args": p.args, "text": p.text, "clip": p.clip, "model": p.models > 0, "item": pack(it)}, nil
	})
	s.keyed("POST /api/v1/run/{slug...}", func(c *ctx, w who) (any, error) {
		j := job{}
		if err := body(c, &j); err != nil {
			return nil, err
		}
		it, err := s.named(w, c.R.PathValue("slug"))
		if err != nil {
			return nil, err
		}
		return s.run(c.R.Context(), w, it, j)
	})
	s.keyed("POST /api/v1/ask", func(c *ctx, w who) (any, error) {
		in := struct{ Text, Preset string }{}
		if err := body(c, &in); err != nil {
			return nil, err
		}
		return s.quick(c.R.Context(), w, "ask", in.Text, in.Preset)
	})
}
