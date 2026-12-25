package app

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"runtime"
	"strings"
	"time"

	"github.com/imranbru99/raycast-ai-alternative-source-code/internal/agent"
	"github.com/imranbru99/raycast-ai-alternative-source-code/internal/platform"
	"github.com/imranbru99/raycast-ai-alternative-source-code/internal/recipe"
)

type (
	// Row is a database record.
	Row = platform.Row
	ctx = platform.Ctx
)

// An item belongs to the team when scope is 0, otherwise to the person with that number.
// rev counts its versions, and every save names the version that it started from.
const schema = `
CREATE TABLE IF NOT EXISTS items(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE, scope INTEGER NOT NULL, user_id INTEGER NOT NULL, kind TEXT NOT NULL, slug TEXT NOT NULL, name TEXT NOT NULL, about TEXT NOT NULL DEFAULT '', keywords TEXT NOT NULL DEFAULT '', body TEXT NOT NULL, rev INTEGER NOT NULL DEFAULT 1, created_at INTEGER NOT NULL, updated_at INTEGER NOT NULL, UNIQUE(workspace_id,scope,slug));
CREATE TABLE IF NOT EXISTS versions(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL, item_id INTEGER NOT NULL REFERENCES items(id) ON DELETE CASCADE, rev INTEGER NOT NULL, name TEXT NOT NULL, about TEXT NOT NULL, keywords TEXT NOT NULL, body TEXT NOT NULL, user_id INTEGER NOT NULL, note TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL, UNIQUE(item_id,rev));
CREATE TABLE IF NOT EXISTS proposals(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE, target_id INTEGER NOT NULL DEFAULT 0, base_rev INTEGER NOT NULL DEFAULT 0, kind TEXT NOT NULL, slug TEXT NOT NULL, name TEXT NOT NULL, about TEXT NOT NULL, keywords TEXT NOT NULL, body TEXT NOT NULL, note TEXT NOT NULL DEFAULT '', user_id INTEGER NOT NULL, status TEXT NOT NULL DEFAULT 'open', reviewer_id INTEGER NOT NULL DEFAULT 0, answer TEXT NOT NULL DEFAULT '', created_at INTEGER NOT NULL, decided_at INTEGER);
CREATE INDEX IF NOT EXISTS ix_proposals ON proposals(workspace_id,status,id);
CREATE TABLE IF NOT EXISTS past(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE, item_id INTEGER NOT NULL DEFAULT 0, kind TEXT NOT NULL, name TEXT NOT NULL, args TEXT NOT NULL DEFAULT '{}', input TEXT NOT NULL, output TEXT NOT NULL, problem TEXT NOT NULL DEFAULT '', model INTEGER NOT NULL DEFAULT 0, via TEXT NOT NULL DEFAULT 'web', created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS ix_past ON past(workspace_id,user_id,id);
CREATE TABLE IF NOT EXISTS uses(workspace_id INTEGER NOT NULL, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE, item_id INTEGER NOT NULL REFERENCES items(id) ON DELETE CASCADE, n INTEGER NOT NULL, last_at INTEGER NOT NULL, PRIMARY KEY(workspace_id,user_id,item_id));
CREATE TABLE IF NOT EXISTS habits(workspace_id INTEGER NOT NULL, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE, keep INTEGER NOT NULL DEFAULT 1, days INTEGER NOT NULL DEFAULT 30, PRIMARY KEY(workspace_id,user_id));
CREATE TABLE IF NOT EXISTS clientkeys(id INTEGER PRIMARY KEY AUTOINCREMENT, workspace_id INTEGER NOT NULL REFERENCES workspaces(id) ON DELETE CASCADE, user_id INTEGER NOT NULL REFERENCES users(id) ON DELETE CASCADE, name TEXT NOT NULL, prefix TEXT NOT NULL, hash TEXT NOT NULL UNIQUE, created_at INTEGER NOT NULL, last_used INTEGER);
`

type service struct {
	a    *platform.App
	gate chan struct{} // how many texts are worked on at the same time
}

func newService(a *platform.App) *service {
	return &service{a: a, gate: make(chan struct{}, max(2, runtime.NumCPU()/2))}
}

// Setup registers modules, pages and background work.
func Setup(bg context.Context, a *platform.App) error {
	s := newService(a)
	for _, m := range modules() {
		if err := a.AddResource(m); err != nil {
			return err
		}
	}
	if _, err := a.DB.Exec(schema); err != nil {
		return err
	}
	s.benchRoutes()
	s.shelfRoutes()
	s.reviewRoutes()
	s.portRoutes()
	s.historyRoutes()
	s.clientRoutes()
	a.Dashboard = s.bench
	a.Starter = s.starter
	a.Every(bg, time.Hour, func(context.Context) { s.forget() })
	return nil
}

func modules() []*platform.Resource {
	return []*platform.Resource{
		{Key: "presets", Title: "Presets", Singular: "preset", Icon: "chat", Order: "name", Desc: "How the language model should write. A question or a model step can name one of them.", Fields: []platform.Field{
			{Name: "name", Label: "Name", Type: "text", Required: true, List: true, Help: "Steps refer to this name."},
			{Name: "text", Label: "Instructions", Type: "textarea", Required: true, List: true, Help: "For example: Short sentences. British spelling. No exclamation marks."},
		}, Check: func(c *ctx, r Row) error {
			if len(r.S("name")) > 60 || len(r.S("text")) > 4000 {
				return platform.UserError("A preset can have a name of 60 and instructions of 4,000 characters.")
			}
			return unique(c, "presets", "name", r)
		}},
		{Key: "housewords", Title: "House words", Singular: "house word", Icon: "book", Order: "word", Desc: "Names and terms as your team writes them. The step “House words” puts them right in any text.", Fields: []platform.Field{
			{Name: "word", Label: "Often written as", Type: "text", Required: true, List: true, Help: "Capital letters do not matter. Only whole words are changed."},
			{Name: "wanted", Label: "Should be", Type: "text", Required: true, List: true},
			{Name: "why", Label: "Note", Type: "text", List: true},
		}, Check: func(c *ctx, r Row) error {
			if len(r.S("word")) > 120 || len(r.S("wanted")) > 120 {
				return platform.UserError("A house word can have up to 120 characters.")
			}
			return unique(c, "housewords", "word", r)
		}},
	}
}

func unique(c *ctx, table, field string, r Row) error {
	if c.App.DB.Int("SELECT COUNT(*) FROM "+table+" WHERE workspace_id=? AND lower("+field+")=lower(?) AND id<>?", c.WSID(), r.S(field), c.ID("id")) > 0 {
		return platform.UserError("“" + r.S(field) + "” is already in the list.")
	}
	return nil
}

func fail(f string, a ...any) error { return platform.UserError(fmt.Sprintf(f, a...)) }

// told makes a problem of the engine readable for the person.
func told(err error) error {
	var p recipe.Problem
	if errors.As(err, &p) {
		return platform.UserError(p)
	}
	return err
}

func (s *service) model(ws Row) agent.Model {
	t := 0.2
	if ws.S("llm_base") != "" && ws.S("llm_model") != "" {
		return agent.Model{Base: ws.S("llm_base"), Name: ws.S("llm_model"), Key: s.a.Open(ws.S("llm_key")), AllowPrivate: s.a.Cfg.AllowPrivateNet, Temperature: &t, MaxTokens: 4000}
	}
	return agent.Model{Base: s.a.Cfg.LLMBase, Name: s.a.Cfg.LLMModel, Key: s.a.Cfg.LLMKey, AllowPrivate: true, Temperature: &t, MaxTokens: 4000}
}

type query interface {
	Query(string, ...any) (*sql.Rows, error)
	Exec(string, ...any) (sql.Result, error)
}

func one(q query, text string, args ...any) (Row, error) {
	rs, err := q.Query(text, args...)
	if err != nil {
		return nil, err
	}
	defer rs.Close()
	cols, err := rs.Columns()
	if err != nil || !rs.Next() {
		return nil, errors.Join(err, rs.Err())
	}
	vals, ptrs, r := make([]any, len(cols)), make([]any, len(cols)), Row{}
	for i := range vals {
		ptrs[i] = &vals[i]
	}
	if err := rs.Scan(ptrs...); err != nil {
		return nil, err
	}
	for i, c := range cols {
		r[c] = vals[i]
	}
	return r, nil
}

func insert(q query, table string, r Row) (int64, error) {
	cols, marks, args := []string{}, []string{}, []any{}
	for k, v := range r {
		cols, marks, args = append(cols, k), append(marks, "?"), append(args, v)
	}
	res, err := q.Exec("INSERT INTO "+table+"("+strings.Join(cols, ",")+") VALUES("+strings.Join(marks, ",")+")", args...)
	if err != nil {
		return 0, err
	}
	return res.LastInsertId()
}

// do runs fn in one transaction. The database lets only one writer in at a time.
func (s *service) do(fn func(query) error) error {
	t, err := s.a.DB.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = t.Rollback() }()
	if err := fn(t); err != nil {
		return err
	}
	return t.Commit()
}

// who is the person behind a request, on the web or with the command-line client.
type who struct {
	ws    Row
	uid   int64 // 0 for a key of the workspace, which sees the team shelf only
	name  string
	zone  *time.Location
	limit string // what the rate limit counts
	via   string
}

func person(c *ctx) who {
	l, err := time.LoadLocation(c.User.S("timezone"))
	if err != nil {
		l = time.UTC
	}
	return who{ws: c.WS, uid: c.UID(), name: c.User.S("name"), zone: l, limit: fmt.Sprintf("run:%d", c.UID()), via: "web"}
}
