package app

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strconv"
	"strings"

	"github.com/imranbru99/raycast-ai-alternative-source-code/internal/platform"
	"github.com/imranbru99/raycast-ai-alternative-source-code/internal/recipe"
)

var slugRe = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// draft is what an editor sends or an import file holds.
type draft struct {
	Kind, Slug, Name, About, Keywords, Body string
}

// check makes a draft safe to store.
func (d *draft) check() error {
	d.Name, d.About, d.Keywords = strings.Join(strings.Fields(d.Name), " "), strings.TrimSpace(d.About), strings.Join(strings.Fields(d.Keywords), " ")
	d.Body = strings.ReplaceAll(d.Body, "\r\n", "\n")
	if d.Name == "" || len([]rune(d.Name)) > 80 {
		return fail("Give it a name of up to 80 characters.")
	}
	if len(d.About) > 500 || len(d.Keywords) > 200 {
		return fail("The description can have 500 characters and the keywords 200.")
	}
	if d.Slug = strings.ToLower(strings.TrimSpace(d.Slug)); d.Slug == "" {
		if d.Slug = strings.Trim(platform.Trunc(50, recipe.Slug(d.Name)), "-…"); d.Slug == "" {
			d.Slug = d.Kind + "-" + platform.Token(3)
		}
	}
	if len(d.Slug) > 60 || !slugRe.MatchString(d.Slug) {
		return fail("The short name can have small letters a to z, digits and single hyphens.")
	}
	if d.Kind == "link" {
		d.Body = strings.TrimSpace(d.Body)
	}
	if len(d.Body) > 100_000 {
		return fail("That is too long.")
	}
	p, err := parse(d.Kind, d.Body)
	if err != nil {
		return told(err)
	}
	if p.cmd != nil { // keep all settings in one tidy form, so that versions compare well
		b, err := json.Marshal(p.cmd.Steps)
		if err != nil {
			return err
		}
		d.Body = string(b)
	}
	return nil
}

func (d draft) row() Row {
	return Row{"kind": d.Kind, "slug": d.Slug, "name": d.Name, "about": d.About, "keywords": d.Keywords, "body": d.Body}
}

func draftOf(r Row) draft {
	return draft{r.S("kind"), r.S("slug"), r.S("name"), r.S("about"), r.S("keywords"), r.S("body")}
}

// item finds something on the team shelf or on the shelf of the person. The shelves of
// other people do not exist for anybody else, whatever their role is.
func (s *service) item(c *ctx, id int64) (Row, error) {
	r, err := s.a.DB.One("SELECT i.*,u.name AS author FROM items i LEFT JOIN users u ON u.id=i.user_id WHERE i.id=? AND i.workspace_id=? AND i.scope IN(0,?)", id, c.WSID(), c.UID())
	if err == nil && r == nil {
		err = platform.ErrNotFound
	}
	return r, err
}

func mine(it Row) bool { return it.I("scope") != 0 }

// create puts a new item on a shelf. It runs inside of a transaction.
func (s *service) create(q query, ws Row, scope, uid int64, d draft, note string) (int64, error) {
	if limit, ok := s.a.PlanOf(ws).Limits["items"]; ok && limit >= 0 {
		n, err := one(q, "SELECT COUNT(*) AS n FROM items WHERE workspace_id=?", ws.I("id"))
		if err != nil {
			return 0, err
		}
		if n.I("n") >= limit {
			return 0, fail("Your plan includes %d items on all shelves together. Delete some or upgrade.", limit)
		}
	}
	if t, err := one(q, "SELECT name FROM items WHERE workspace_id=? AND scope=? AND slug=?", ws.I("id"), scope, d.Slug); err != nil || t != nil {
		if err == nil {
			err = fail("The short name %s is taken by “%s” on this shelf.", d.Slug, t.S("name"))
		}
		return 0, err
	}
	r := d.row()
	r["workspace_id"], r["scope"], r["user_id"], r["created_at"], r["updated_at"] = ws.I("id"), scope, uid, platform.Now(), platform.Now()
	id, err := insert(q, "items", r)
	if err != nil {
		return 0, err
	}
	return id, version(q, ws.I("id"), id, 1, uid, d, note)
}

func version(q query, ws, id, rev, uid int64, d draft, note string) error {
	_, err := insert(q, "versions", Row{"workspace_id": ws, "item_id": id, "rev": rev, "name": d.Name, "about": d.About, "keywords": d.Keywords, "body": d.Body, "user_id": uid, "note": platform.Trunc(200, note), "created_at": platform.Now()})
	return err
}

// clash tells that somebody else saved in the meantime.
type clash struct{ now Row }

func (clash) Error() string { return "Somebody saved a newer version in the meantime." }

// change saves a new version when rev is still the current one.
func (s *service) change(q query, ws, id, rev, uid int64, d draft, note string) error {
	now, err := one(q, "SELECT * FROM items WHERE id=? AND workspace_id=?", id, ws)
	if err != nil {
		return err
	}
	if now == nil {
		return platform.ErrNotFound
	}
	if now.I("rev") != rev {
		return clash{now}
	}
	d.Kind = now.S("kind")
	if t, err := one(q, "SELECT name FROM items WHERE workspace_id=? AND scope=? AND slug=? AND id<>?", ws, now.I("scope"), d.Slug, id); err != nil || t != nil {
		if err == nil {
			err = fail("The short name %s is taken by “%s” on this shelf.", d.Slug, t.S("name"))
		}
		return err
	}
	if draftOf(now) == d {
		return nil
	}
	if _, err := q.Exec("UPDATE items SET slug=?,name=?,about=?,keywords=?,body=?,rev=rev+1,updated_at=? WHERE id=?", d.Slug, d.Name, d.About, d.Keywords, d.Body, platform.Now(), id); err != nil {
		return err
	}
	return version(q, ws, id, rev+1, uid, d, note)
}

// said is one step in words, for people who read a command before they trust it.
type said struct {
	Label, Help string
	Set         [][2]string
	Model       bool
}

func sayBody(kind, body string) []said {
	if kind != "command" {
		return nil
	}
	p, err := parse(kind, body)
	if err != nil {
		return nil
	}
	out := []said{}
	for _, st := range p.cmd.Steps {
		op := recipe.OpOf(st.Op)
		x := said{Label: op.Label, Help: op.Help, Model: st.Op == "model"}
		for _, f := range op.Params {
			v := st.Set[f.Name]
			for _, o := range f.Options {
				if o[0] == v {
					v = o[1]
				}
			}
			if v != "" {
				x.Set = append(x.Set, [2]string{f.Label, v})
			}
		}
		out = append(out, x)
	}
	return out
}

// plain writes an item as lines, so that two versions can be compared.
func plain(d draft) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Name: %s\nShort name: %s\n", d.Name, d.Slug)
	if d.About != "" {
		fmt.Fprintf(&b, "Description: %s\n", d.About)
	}
	if d.Keywords != "" {
		fmt.Fprintf(&b, "Keywords: %s\n", d.Keywords)
	}
	if d.Kind != "command" {
		b.WriteString("\n" + d.Body + "\n")
		return b.String()
	}
	for i, st := range sayBody(d.Kind, d.Body) {
		fmt.Fprintf(&b, "\nStep %d: %s\n", i+1, st.Label)
		for _, v := range st.Set {
			fmt.Fprintf(&b, "  %s: %s\n", v[0], strings.ReplaceAll(v[1], "\n", "\n    "))
		}
	}
	return b.String()
}

func versionDraft(it, v Row) draft {
	return draft{it.S("kind"), it.S("slug"), v.S("name"), v.S("about"), v.S("keywords"), v.S("body")}
}

func form(c *ctx) draft {
	return draft{c.F("kind"), c.F("slug"), c.F("name"), c.F("about"), c.F("keywords"), c.R.FormValue("body")}
}

func (s *service) editPage(c *ctx, title string, data Row) error {
	data["Title"], data["Ops"] = title, recipe.Ops
	ps, err := s.a.DB.All("SELECT name FROM presets WHERE workspace_id=? ORDER BY name", c.WSID())
	if err != nil {
		return err
	}
	names := []string{}
	for _, p := range ps {
		names = append(names, p.S("name"))
	}
	data["Presets"], data["Model"] = names, s.model(c.WS).Ready()
	return c.Render("item_edit", data)
}

func (s *service) shelfRoutes() {
	a := s.a
	a.Member("GET /app/shelf", "viewer", func(c *ctx) error {
		kind, q := c.F("kind"), platform.Trunc(80, c.F("q"))
		cs, err := s.cards(c.WSID(), c.UID())
		if err != nil {
			return err
		}
		own, team := []card{}, []card{}
		for _, k := range cs {
			if kind != "" && k.Kind != kind || q != "" && !strings.Contains(strings.ToLower(k.Name+" "+k.Slug+" "+k.Keywords+" "+k.About), strings.ToLower(q)) {
				continue
			}
			if k.Shelf == "team" {
				team = append(team, k)
			} else {
				own = append(own, k)
			}
		}
		return c.Render("shelf", Row{"Title": "Shelf", "Own": own, "Team": team, "Kind": kind, "Q": q, "All": len(cs), "Limit": a.PlanOf(c.WS).Limits["items"], "Used": a.DB.Int("SELECT COUNT(*) FROM items WHERE workspace_id=?", c.WSID())})
	})
	a.Member("GET /app/shelf/new", "editor", func(c *ctx) error {
		d := draft{Kind: c.F("kind")}
		switch d.Kind {
		case "snippet", "link":
		default:
			d.Kind, d.Body = "command", `[{"op":"tidy","set":{}}]`
		}
		return s.editPage(c, "New "+d.Kind, Row{"D": d, "Shelf": "mine"})
	})
	a.Member("POST /app/shelf", "editor", func(c *ctx) error {
		d, shelf := form(c), c.F("shelf")
		scope := c.UID()
		if shelf == "team" {
			if !c.Can("manager") {
				return platform.ErrForbidden
			}
			scope = 0
		}
		var id int64
		err := d.check()
		if err == nil {
			err = s.do(func(q query) error {
				id, err = s.create(q, c.WS, scope, c.UID(), d, c.F("note"))
				return err
			})
		}
		if e, ok := err.(platform.UserError); ok { // nothing that was typed gets lost
			d := form(c)
			if d.Kind != "snippet" && d.Kind != "link" {
				d.Kind = "command"
			}
			return s.editPage(c, "New "+d.Kind, Row{"D": d, "Shelf": shelf, "Problem": string(e)})
		}
		if err != nil {
			return err
		}
		if scope == 0 { // the names of personal items stay out of the log that managers read
			c.Audit("shelf.create", d.Name)
		}
		return c.Go(fmt.Sprintf("/app/shelf/%d", id), "Saved. Open the palette and type its name.")
	})
	a.Member("GET /app/shelf/{id}", "viewer", func(c *ctx) error {
		it, err := s.item(c, c.ID("id"))
		if err != nil {
			return err
		}
		p, err := parse(it.S("kind"), it.S("body"))
		if err != nil {
			return told(err)
		}
		vs, err := a.DB.All("SELECT v.id,v.rev,v.note,v.created_at,u.name AS who FROM versions v LEFT JOIN users u ON u.id=v.user_id WHERE v.item_id=? AND v.workspace_id=? ORDER BY v.rev DESC LIMIT 100", it.I("id"), c.WSID())
		if err != nil {
			return err
		}
		data := Row{"Title": it.S("name"), "It": it, "Steps": sayBody(it.S("kind"), it.S("body")), "Args": p.args, "Versions": vs, "Mine": mine(it), "Models": p.models, "Model": s.model(c.WS).Ready()}
		data["CanEdit"] = c.Can("editor") && (mine(it) || c.Can("manager"))
		data["Open"], err = a.DB.One("SELECT id FROM proposals WHERE workspace_id=? AND slug=? AND user_id=? AND status='open'", c.WSID(), it.S("slug"), c.UID())
		if err != nil {
			return err
		}
		if p.link != nil {
			data["Host"] = p.link.Host
		}
		return c.Render("item", data)
	})
	a.Member("GET /app/shelf/{id}/edit", "editor", func(c *ctx) error {
		it, err := s.item(c, c.ID("id"))
		if err != nil {
			return err
		}
		return s.editPage(c, "Edit "+it.S("name"), Row{"D": draftOf(it), "It": it, "Rev": it.I("rev"), "Suggest": !mine(it) && !c.Can("manager")})
	})
	a.Member("POST /app/shelf/{id}", "editor", func(c *ctx) error {
		it, err := s.item(c, c.ID("id"))
		if err != nil {
			return err
		}
		d := form(c)
		d.Kind = it.S("kind")
		typed := d
		rev, _ := strconv.ParseInt(c.F("rev"), 10, 64)
		suggest := !mine(it) && !c.Can("manager")
		page := Row{"D": typed, "It": it, "Rev": rev, "Suggest": suggest, "Note": c.F("note")}
		if err = d.check(); err == nil {
			err = s.do(func(q query) error {
				if suggest {
					return s.propose(q, c, d, it.I("id"), rev, c.F("note"))
				}
				return s.change(q, c.WSID(), it.I("id"), rev, c.UID(), d, c.F("note"))
			})
		}
		switch e := err.(type) {
		case nil:
		case platform.UserError:
			page["Problem"] = string(e)
			return s.editPage(c, "Edit "+it.S("name"), page)
		case clash:
			page["Problem"], page["Rev"], page["Now"] = "Somebody saved version "+e.now.S("rev")+" while you were writing. Your text is still here, nothing was saved yet. Compare, then save again to put yours on top.", e.now.I("rev"), recipe.Lines(plain(draftOf(e.now)), plain(d))
			c.W.Header().Set("Content-Type", "text/html; charset=utf-8")
			c.W.WriteHeader(http.StatusConflict)
			return s.editPage(c, "Edit "+it.S("name"), page)
		default:
			return err
		}
		to := fmt.Sprintf("/app/shelf/%d", it.I("id"))
		if suggest {
			a.NotifyWorkspace(c.WSID(), "manager", c.User.S("name")+" suggests a change to “"+it.S("name")+"”", "/app/reviews")
			return c.Go(to, "Your change waits for a review. Until then everybody uses the current version.")
		}
		if !mine(it) {
			c.Audit("shelf.update", d.Name)
		}
		return c.Go(to, "Saved.")
	})
	a.Member("GET /app/shelf/{id}/versions/{rev}", "viewer", func(c *ctx) error {
		it, err := s.item(c, c.ID("id"))
		if err != nil {
			return err
		}
		get := func(rev int64) (Row, error) {
			return a.DB.One("SELECT v.*,u.name AS who FROM versions v LEFT JOIN users u ON u.id=v.user_id WHERE v.item_id=? AND v.workspace_id=? AND v.rev=?", it.I("id"), c.WSID(), rev)
		}
		v, err := get(c.ID("rev"))
		if err != nil {
			return err
		}
		if v == nil {
			return platform.ErrNotFound
		}
		with := it.I("rev")
		if n, e := strconv.ParseInt(c.F("with"), 10, 64); e == nil {
			with = n
		}
		o, err := get(with)
		if err != nil {
			return err
		}
		if o == nil {
			return platform.ErrNotFound
		}
		if o.I("rev") < v.I("rev") {
			o, v = v, o
		}
		return c.Render("version", Row{"Title": it.S("name"), "It": it, "Old": v, "New": o, "Diff": recipe.Lines(plain(versionDraft(it, v)), plain(versionDraft(it, o))), "CanEdit": c.Can("editor") && (mine(it) || c.Can("manager"))})
	})
	a.Member("POST /app/shelf/{id}/versions/{rev}/restore", "editor", func(c *ctx) error {
		it, err := s.item(c, c.ID("id"))
		if err != nil {
			return err
		}
		if !mine(it) && !c.Can("manager") {
			return platform.ErrForbidden
		}
		rev, _ := strconv.ParseInt(c.F("rev"), 10, 64)
		to := fmt.Sprintf("/app/shelf/%d", it.I("id"))
		err = s.do(func(q query) error {
			v, err := one(q, "SELECT * FROM versions WHERE item_id=? AND workspace_id=? AND rev=?", it.I("id"), c.WSID(), c.ID("rev"))
			if err != nil {
				return err
			}
			if v == nil {
				return platform.ErrNotFound
			}
			d := versionDraft(it, v)
			if err := d.check(); err != nil {
				return err
			}
			return s.change(q, c.WSID(), it.I("id"), rev, c.UID(), d, "Version "+v.S("rev")+" again")
		})
		if _, ok := err.(clash); ok {
			return c.Fail(to, "Somebody saved a newer version in the meantime. Look at it first.")
		}
		if err != nil {
			return err
		}
		if !mine(it) {
			c.Audit("shelf.restore", it.S("name"))
		}
		return c.Go(to, "The old version is current again.")
	})
	a.Member("POST /app/shelf/{id}/copy", "editor", func(c *ctx) error {
		it, err := s.item(c, c.ID("id"))
		if err != nil {
			return err
		}
		d, id := draftOf(it), int64(0)
		err = s.do(func(q query) error {
			for base, n := d.Slug, 2; ; n++ {
				t, err := one(q, "SELECT id FROM items WHERE workspace_id=? AND scope=? AND slug=?", c.WSID(), c.UID(), d.Slug)
				if err != nil {
					return err
				}
				if t == nil {
					break
				}
				d.Slug = strings.TrimRight(base[:min(len(base), 55)], "-") + "-" + strconv.Itoa(n)
			}
			id, err = s.create(q, c.WS, c.UID(), c.UID(), d, "Copied")
			return err
		})
		if err != nil {
			return err
		}
		return c.Go(fmt.Sprintf("/app/shelf/%d", id), "This copy is yours. When you run it by its short name, yours comes first.")
	})
	a.Member("POST /app/shelf/{id}/delete", "editor", func(c *ctx) error {
		it, err := s.item(c, c.ID("id"))
		if err != nil {
			return err
		}
		if !mine(it) && !c.Can("manager") {
			return platform.ErrForbidden
		}
		if _, err := a.DB.Run("DELETE FROM items WHERE id=? AND workspace_id=?", it.I("id"), c.WSID()); err != nil {
			return err
		}
		if !mine(it) {
			c.Audit("shelf.delete", it.S("name"))
		}
		return c.Go("/app/shelf", "Deleted, with all its versions.")
	})
	a.Member("POST /app/shelf/{id}/propose", "editor", func(c *ctx) error {
		it, err := s.item(c, c.ID("id"))
		if err != nil {
			return err
		}
		if !mine(it) {
			return fail("This is on the team shelf already.")
		}
		err = s.do(func(q query) error {
			t, err := one(q, "SELECT id,rev,kind FROM items WHERE workspace_id=? AND scope=0 AND slug=?", c.WSID(), it.S("slug"))
			if err != nil {
				return err
			}
			if t != nil && t.S("kind") != it.S("kind") {
				return fail("The team shelf has a %s with this short name. Choose another one.", t.S("kind"))
			}
			return s.propose(q, c, draftOf(it), t.I("id"), t.I("rev"), c.F("note"))
		})
		if err != nil {
			return err
		}
		a.NotifyWorkspace(c.WSID(), "manager", c.User.S("name")+" would like to share “"+it.S("name")+"”", "/app/reviews")
		return c.Go(fmt.Sprintf("/app/shelf/%d", it.I("id")), "Sent for review. It stays on your shelf too.")
	})
}
