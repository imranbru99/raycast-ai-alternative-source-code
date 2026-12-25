package app

import (
	"log/slog"
	"strconv"

	"github.com/imranbru99/raycast-ai-alternative-source-code/internal/platform"
	"github.com/imranbru99/raycast-ai-alternative-source-code/internal/recipe"
)

// forget removes what is older than people allow, and the history of those who left.
func (s *service) forget() {
	for _, q := range []string{
		"DELETE FROM past WHERE created_at < ? - 86400*COALESCE((SELECT days FROM habits h WHERE h.workspace_id=past.workspace_id AND h.user_id=past.user_id),30)",
		"DELETE FROM past WHERE created_at < ? AND NOT EXISTS(SELECT 1 FROM members m WHERE m.workspace_id=past.workspace_id AND m.user_id=past.user_id)",
	} {
		if _, err := s.a.DB.Run(q, platform.Now()); err != nil {
			slog.Error("history", "err", err)
		}
	}
}

// historyRoutes are about the person alone. No role can open the history of somebody else.
func (s *service) historyRoutes() {
	a := s.a
	a.Member("GET /app/history", "viewer", func(c *ctx) error {
		rs, err := a.DB.All("SELECT id,item_id,kind,name,input,output,problem,via,created_at FROM past WHERE workspace_id=? AND user_id=? ORDER BY id DESC LIMIT 100", c.WSID(), c.UID())
		if err != nil {
			return err
		}
		keep, days := s.keeps(c.WSID(), c.UID())
		return c.Render("history", Row{"Title": "History", "Rows": rs, "Keep": keep, "Days": days})
	})
	a.Member("GET /app/history/{id}", "viewer", func(c *ctx) error {
		r, err := a.DB.One("SELECT * FROM past WHERE id=? AND workspace_id=? AND user_id=?", c.ID("id"), c.WSID(), c.UID())
		if err != nil {
			return err
		}
		if r == nil {
			return platform.ErrNotFound
		}
		data := Row{"Title": r.S("name"), "R": r}
		if r.S("kind") == "command" && r.S("problem") == "" {
			if d, ok := recipe.Words(r.S("input"), r.S("output")); ok {
				data["Diff"] = d
			}
		}
		return c.Render("past", data)
	})
	a.Member("POST /app/history/{id}/delete", "viewer", func(c *ctx) error {
		n, err := a.DB.Changed("DELETE FROM past WHERE id=? AND workspace_id=? AND user_id=?", c.ID("id"), c.WSID(), c.UID())
		if err == nil && n == 0 {
			err = platform.ErrNotFound
		}
		return errOr(err, func() error { return c.Go("/app/history", "Deleted.") })
	})
	a.Member("POST /app/history", "viewer", func(c *ctx) error {
		days, _ := strconv.ParseInt(c.F("days"), 10, 64)
		if days != 1 && days != 7 && days != 30 && days != 90 {
			return fail("Choose 1, 7, 30 or 90 days.")
		}
		keep := c.F("keep") == "1"
		err := s.do(func(q query) error {
			if _, err := q.Exec("INSERT INTO habits(workspace_id,user_id,keep,days) VALUES(?,?,?,?) ON CONFLICT(workspace_id,user_id) DO UPDATE SET keep=excluded.keep,days=excluded.days", c.WSID(), c.UID(), keep, days); err != nil {
				return err
			}
			if !keep || c.F("clear") == "1" { // off means that nothing stays, not even the counts for the order
				for _, t := range []string{"past", "uses"} {
					if _, err := q.Exec("DELETE FROM "+t+" WHERE workspace_id=? AND user_id=?", c.WSID(), c.UID()); err != nil {
						return err
					}
				}
				return nil
			}
			_, err := q.Exec("DELETE FROM past WHERE workspace_id=? AND user_id=? AND created_at<?", c.WSID(), c.UID(), platform.Now()-days*86400)
			return err
		})
		if err != nil {
			return err
		}
		if !keep {
			return c.Go("/app/history", "History is off and everything in it was deleted.")
		}
		return c.Go("/app/history", "Saved.")
	})
}
