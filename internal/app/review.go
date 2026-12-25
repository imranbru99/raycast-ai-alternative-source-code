package app

import (
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/imranbru99/raycast-ai-alternative-source-code/internal/platform"
	"github.com/imranbru99/raycast-ai-alternative-source-code/internal/recipe"
)

// propose keeps a copy of the draft for a reviewer. Later changes on the own shelf do not
// reach it, so a reviewer decides about exactly the text that is shown.
func (s *service) propose(q query, c *ctx, d draft, target, base int64, note string) error {
	n, err := one(q, "SELECT COUNT(*) AS n, COALESCE(SUM(slug=?),0) AS same FROM proposals WHERE workspace_id=? AND user_id=? AND status='open'", d.Slug, c.WSID(), c.UID())
	if err != nil {
		return err
	}
	if n.I("same") > 0 {
		return fail("Your last suggestion for %s is still waiting. Take it back first.", d.Slug)
	}
	if n.I("n") >= 30 {
		return fail("30 of your suggestions are waiting. Let somebody look at them first.")
	}
	r := d.row()
	r["workspace_id"], r["user_id"], r["target_id"], r["base_rev"], r["note"], r["created_at"] = c.WSID(), c.UID(), target, base, platform.Trunc(500, note), platform.Now()
	_, err = insert(q, "proposals", r)
	return err
}

func (s *service) reviewRoutes() {
	a := s.a
	// Editors see what they sent. Managers see everything that was sent to the team.
	see := func(c *ctx) (string, []any) {
		if c.Can("manager") {
			return "p.workspace_id=?", []any{c.WSID()}
		}
		return "p.workspace_id=? AND p.user_id=?", []any{c.WSID(), c.UID()}
	}
	a.Member("GET /app/reviews", "editor", func(c *ctx) error {
		where, args := see(c)
		open, err := a.DB.All("SELECT p.*,u.name AS who,i.name AS target,i.rev AS now_rev,i.kind AS t_kind,i.slug AS t_slug,i.about AS t_about,i.keywords AS t_keywords,i.body AS t_body FROM proposals p LEFT JOIN users u ON u.id=p.user_id LEFT JOIN items i ON i.id=p.target_id AND i.workspace_id=p.workspace_id WHERE "+where+" AND p.status='open' ORDER BY p.id LIMIT 100", args...)
		if err != nil {
			return err
		}
		for _, p := range open {
			d := draftOf(p)
			if p.I("target_id") > 0 && p.S("target") != "" {
				p["diff"] = recipe.Lines(plain(draft{p.S("t_kind"), p.S("t_slug"), p.S("target"), p.S("t_about"), p.S("t_keywords"), p.S("t_body")}), plain(d))
				p["stale"] = p.I("now_rev") != p.I("base_rev")
			} else {
				p["text"], p["stale"] = plain(d), p.I("target_id") > 0
			}
			p["own"] = p.I("user_id") == c.UID()
			if q, err := parse(d.Kind, d.Body); err == nil && q.models > 0 {
				p["asks"] = true
			}
		}
		done, err := a.DB.All("SELECT p.id,p.name,p.kind,p.status,p.answer,p.decided_at,u.name AS who,r.name AS reviewer FROM proposals p LEFT JOIN users u ON u.id=p.user_id LEFT JOIN users r ON r.id=p.reviewer_id WHERE "+where+" AND p.status<>'open' ORDER BY p.decided_at DESC,p.id DESC LIMIT 30", args...)
		return errOr(err, func() error {
			return c.Render("reviews", Row{"Title": "Reviews", "Open": open, "Done": done, "Decide": c.Can("manager")})
		})
	})
	a.Member("POST /app/reviews/{id}/decide", "manager", func(c *ctx) error {
		yes, id := c.F("decision") == "approve", int64(0)
		var p Row
		err := s.do(func(q query) (err error) {
			if p, err = one(q, "SELECT * FROM proposals WHERE id=? AND workspace_id=?", c.ID("id"), c.WSID()); err != nil {
				return err
			}
			if p == nil {
				return platform.ErrNotFound
			}
			if p.S("status") != "open" {
				return fail("This suggestion was decided already.")
			}
			status := "rejected"
			if yes {
				status = "approved"
				d := draftOf(p)
				if err := d.check(); err != nil {
					return err
				}
				if id = p.I("target_id"); id == 0 {
					id, err = s.create(q, c.WS, 0, p.I("user_id"), d, p.S("note"))
				} else {
					err = s.change(q, c.WSID(), id, p.I("base_rev"), p.I("user_id"), d, p.S("note"))
				}
				if _, ok := err.(clash); ok {
					return fail("The team version changed after this suggestion was sent. Decline it and ask for a new one, so that nobody's work is lost.")
				}
				if err == platform.ErrNotFound {
					return fail("The item was deleted from the team shelf in the meantime.")
				}
				if err != nil {
					return err
				}
			}
			_, err = q.Exec("UPDATE proposals SET status=?,reviewer_id=?,answer=?,decided_at=? WHERE id=?", status, c.UID(), platform.Trunc(500, c.F("answer")), platform.Now(), p.I("id"))
			return err
		})
		if err != nil {
			if e, ok := err.(platform.UserError); ok {
				return c.Fail("/app/reviews", string(e))
			}
			return err
		}
		if yes {
			c.Audit("shelf.approve", p.S("name"))
			a.Notify(p.I("user_id"), "“"+p.S("name")+"” is now on the team shelf", fmt.Sprintf("/app/shelf/%d", id))
			return c.Go("/app/reviews", "It is on the team shelf now.")
		}
		c.Audit("shelf.decline", p.S("name"))
		a.Notify(p.I("user_id"), "“"+p.S("name")+"” was not taken onto the team shelf", "/app/reviews")
		return c.Go("/app/reviews", "Declined. The author still has it on their own shelf.")
	})
	a.Member("POST /app/reviews/{id}/withdraw", "editor", func(c *ctx) error {
		n, err := a.DB.Changed("DELETE FROM proposals WHERE id=? AND workspace_id=? AND user_id=? AND status='open'", c.ID("id"), c.WSID(), c.UID())
		if err == nil && n == 0 {
			err = platform.ErrNotFound
		}
		return errOr(err, func() error { return c.Go("/app/reviews", "Taken back.") })
	})
}

func errOr(err error, fn func() error) error {
	if err != nil {
		return err
	}
	return fn()
}

// parcel is a shelf as a file.
type parcel struct {
	Format  string   `json:"format"`
	Version int      `json:"version"`
	Items   []packed `json:"items"`
}

type packed struct {
	Kind     string        `json:"kind"`
	Slug     string        `json:"slug"`
	Name     string        `json:"name"`
	About    string        `json:"about,omitempty"`
	Keywords string        `json:"keywords,omitempty"`
	Steps    []recipe.Step `json:"steps,omitempty"`
	Text     string        `json:"text,omitempty"`
}

const format = "tabstop-shelf"

func pack(r Row) packed {
	p := packed{Kind: r.S("kind"), Slug: r.S("slug"), Name: r.S("name"), About: r.S("about"), Keywords: r.S("keywords")}
	if p.Kind == "command" {
		_ = json.Unmarshal([]byte(r.S("body")), &p.Steps)
	} else {
		p.Text = r.S("body")
	}
	return p
}

func (p packed) draft() draft {
	d := draft{p.Kind, p.Slug, p.Name, p.About, p.Keywords, p.Text}
	if p.Kind == "command" {
		b, _ := json.Marshal(p.Steps)
		d.Body = string(b)
	}
	return d
}

func (s *service) portRoutes() {
	a := s.a
	a.Member("GET /app/port", "viewer", func(c *ctx) error {
		return c.Render("port", Row{"Title": "Import and export"})
	})
	a.Member("GET /app/export.json", "viewer", func(c *ctx) error {
		scope, name := c.UID(), "my-shelf"
		if c.F("shelf") == "team" {
			scope, name = 0, "team-shelf"
		}
		rs, err := a.DB.All("SELECT * FROM items WHERE workspace_id=? AND scope=? ORDER BY slug", c.WSID(), scope)
		if err != nil {
			return err
		}
		p := parcel{format, 1, []packed{}}
		for _, r := range rs {
			p.Items = append(p.Items, pack(r))
		}
		c.W.Header().Set("Content-Type", "application/json; charset=utf-8")
		c.W.Header().Set("Content-Disposition", `attachment; filename="`+name+`.json"`)
		c.W.Header().Set("Cache-Control", "no-store")
		e := json.NewEncoder(c.W)
		e.SetEscapeHTML(false)
		e.SetIndent("", "  ")
		return e.Encode(p)
	})
	a.Member("POST /app/import", "editor", func(c *ctx) error {
		same, scope := c.F("same"), c.UID()
		if c.F("shelf") == "team" {
			if !c.Can("manager") {
				return platform.ErrForbidden
			}
			scope = 0
		}
		text := c.R.FormValue("text")
		if f, _, err := c.R.FormFile("file"); err == nil {
			b, err := io.ReadAll(io.LimitReader(f, 5<<20))
			_ = f.Close()
			if err != nil {
				return err
			}
			if len(b) > 0 {
				text = string(b)
			}
		}
		p := parcel{}
		if json.Unmarshal([]byte(strings.TrimPrefix(text, "\ufeff")), &p) != nil || p.Format != format {
			return c.Fail("/app/port", "This is not a shelf file. Use a file that was made with Export.")
		}
		if p.Version != 1 {
			return c.Fail("/app/port", "This file comes from a newer version.")
		}
		if len(p.Items) == 0 || len(p.Items) > 1000 {
			return c.Fail("/app/port", "A file can hold 1 to 1,000 items.")
		}
		added, replaced, skipped := 0, 0, 0
		err := s.do(func(q query) error {
			for i, x := range p.Items {
				d := x.draft()
				err := d.check()
				if err == nil {
					var t Row
					if t, err = one(q, "SELECT * FROM items WHERE workspace_id=? AND scope=? AND slug=?", c.WSID(), scope, d.Slug); err != nil {
						return err
					}
					switch {
					case t == nil:
						_, err = s.create(q, c.WS, scope, c.UID(), d, "Imported")
						added++
					case same != "replace":
						skipped++
					case t.S("kind") != d.Kind:
						err = fail("The shelf has a %s with this short name.", t.S("kind"))
					default:
						err = s.change(q, c.WSID(), t.I("id"), t.I("rev"), c.UID(), d, "Imported")
						replaced++
					}
				}
				if e, ok := err.(platform.UserError); ok {
					return fail("Nothing was imported. Item %d, %s: %s", i+1, platform.Trunc(40, either(x.Name, x.Slug)), e)
				}
				if err != nil {
					return err
				}
			}
			return nil
		})
		if e, ok := err.(platform.UserError); ok {
			return c.Fail("/app/port", string(e))
		}
		if err != nil {
			return err
		}
		if scope == 0 {
			c.Audit("shelf.import", fmt.Sprintf("%d new, %d replaced", added, replaced))
		}
		return c.Go("/app/shelf", fmt.Sprintf("%d added, %d replaced, %d left as they were.", added, replaced, skipped))
	})
}

func either(a, b string) string {
	if a != "" {
		return a
	}
	return b
}
