package app

import (
	"encoding/json"

	"github.com/imranbru99/raycast-ai-alternative-source-code/internal/platform"
	"github.com/imranbru99/raycast-ai-alternative-source-code/internal/recipe"
)

func st(op string, kv ...string) recipe.Step {
	set := map[string]string{}
	for i := 0; i+1 < len(kv); i += 2 {
		set[kv[i]] = kv[i+1]
	}
	return recipe.Step{Op: op, Set: set}
}

func cmd(name, about, keywords string, steps ...recipe.Step) draft {
	b, _ := json.Marshal(steps)
	return draft{Kind: "command", Name: name, About: about, Keywords: keywords, Body: string(b)}
}

// basics is what a new workspace starts with. All of it can be changed or deleted.
func basics() []draft {
	return []draft{
		cmd("Tidy list", "Cleans a pasted list, sorts it and drops what is there twice.", "sort unique lines", st("tidy"), st("lines", "do", "drop_empty"), st("lines", "do", "unique"), st("lines", "do", "sort")),
		cmd("Clean pasted text", "Removes double spaces, curly quotes, invisible characters and extra empty lines.", "whitespace quotes format", st("tidy")),
		cmd("CSV to table", "Makes a Markdown table from CSV.", "markdown spreadsheet", st("data", "do", "csv_table")),
		cmd("Format JSON", "Puts JSON on readable lines.", "pretty print", st("data", "do", "json_pretty")),
		cmd("Fix grammar", "Corrects spelling and grammar and leaves the style alone.", "spelling proofread", st("model", "prompt", "Correct spelling, grammar and punctuation in {selection}. Keep the language, the meaning, the line breaks and the style. Change as little as possible.")),
		{Kind: "snippet", Name: "Reply later", About: "A short answer with a date in three days.", Keywords: "email delay", Body: "Hello {argument name=\"who\"},\n\nthank you for your message. I will come back to you by {date offset=\"+3d\" format=\"dddd, D MMMM\"}.\n{cursor}\n\n{name}"},
		{Kind: "link", Name: "Look up a word", About: "Opens the dictionary at the right entry.", Keywords: "dictionary wiktionary", Body: `https://en.wiktionary.org/wiki/{argument name="word"}`},
	}
}

func (s *service) fill(ws, scope, uid int64, ds []draft) (map[string]int64, error) {
	w, err := s.a.DB.One("SELECT * FROM workspaces WHERE id=?", ws)
	if err != nil {
		return nil, err
	}
	ids := map[string]int64{}
	return ids, s.do(func(q query) error {
		for _, d := range ds {
			if err := d.check(); err != nil {
				return err
			}
			id, err := s.create(q, w, scope, uid, d, "")
			if err != nil {
				return err
			}
			ids[d.Slug] = id
		}
		return nil
	})
}

func (s *service) starter(ws, owner int64) error {
	if _, err := s.a.DB.Insert("presets", Row{"workspace_id": ws, "name": "Plain words", "text": "Short sentences. Everyday words. No exclamation marks.", "created_by": owner, "created_at": platform.Now(), "updated_at": platform.Now()}); err != nil {
		return err
	}
	_, err := s.fill(ws, 0, owner, basics())
	return err
}

// Seed fills the demo workspace. Oakmere, its product and all people are invented.
func Seed(a *platform.App, ws, owner int64) error {
	s, now := newService(a), platform.Now()
	uid := func(n string) int64 { return a.DB.Int("SELECT id FROM users WHERE email=?", n+"@demo.test") }
	manager, editor := uid("manager"), uid("editor")
	for _, p := range [][2]string{{"Oakmere voice", "Friendly and exact. Short sentences, British spelling, no exclamation marks. Say what the reader can do next."}, {"Release notes", "One line for each change. Start with what the user notices. No ticket numbers."}, {"Plain words", "Everyday words for people who do not know our product."}} {
		if _, err := a.DB.Insert("presets", Row{"workspace_id": ws, "name": p[0], "text": p[1], "created_by": owner, "created_at": now, "updated_at": now}); err != nil {
			return err
		}
	}
	for _, h := range [][3]string{{"loamsense", "LoamSense", "Our soil sensor, always in one word"}, {"loam sense", "LoamSense", ""}, {"oak mere", "Oakmere", "The company"}, {"github", "GitHub", ""}, {"wifi", "Wi-Fi", ""}, {"e-mail", "email", "House style"}, {"log in to", "sign in to", "House style"}} {
		if _, err := a.DB.Insert("housewords", Row{"workspace_id": ws, "word": h[0], "wanted": h[1], "why": h[2], "created_by": owner, "created_at": now, "updated_at": now}); err != nil {
			return err
		}
	}
	team := append(basics(),
		cmd("Fix names", "Cleans a text and writes product names as we do.", "house style terms", st("tidy"), st("terms")),
		cmd("Release notes", "Turns commit lines into a list for customers.", "changelog git", st("tidy"), st("replace", "find", `^(\w+)(\([^)]*\))?: `, "with", "", "as", "pattern"), st("filter", "do", "drop", "find", `^(merge|bump|wip)\b`, "as", "pattern"), st("terms"), st("case", "to", "sentence"), st("terms"), st("lines", "do", "unique"), st("lines", "do", "bullet")),
		cmd("Reply kindly", "Rewrites a draft in our voice.", "email support tone", st("model", "prompt", "Rewrite {selection} as a reply to a customer. Make it {argument name=\"tone\" options=\"warm, brief, formal\"}. Keep every fact, date and number.", "voice", "Oakmere voice"), st("terms")),
		cmd("Order totals", "Adds amounts, one calculation on each line.", "sum invoice", st("calc", "show", "total", "places", "2")),
		cmd("Meeting in Tokyo", "Changes times of ours to those of the Tokyo office.", "time zone japan", st("time", "to", "Asia/Tokyo", "format", "D MMM, HH:mm")),
		draft{Kind: "snippet", Name: "Sensor offline", About: "First answer when a sensor stops sending.", Keywords: "support loamsense", Body: "Hello {argument name=\"customer\"},\n\nyour LoamSense sensor {argument name=\"serial number\"} last sent a value on {argument name=\"last value\" type=\"date\"}. Please press the button on its side for five seconds. The light turns green when it is connected again.\n{cursor}\nBest wishes\n{name}, Oakmere"},
		draft{Kind: "link", Name: "Search tickets", About: "Finds tickets with the marked words.", Keywords: "support help desk", Body: "https://tickets.oakmere.example/search?q={selection}&sort=newest"},
	)
	ids, err := s.fill(ws, 0, owner, team)
	if err != nil {
		return err
	}
	own, err := s.fill(ws, editor, editor, []draft{
		cmd("Address list", "One address on each line, for the newsletter tool.", "email extract", st("extract", "what", "emails"), st("lines", "do", "sort")),
		cmd("Product slugs", "Short names for the shop from product names.", "url kebab", st("case", "to", "kebab")),
		{Kind: "snippet", Name: "Standup note", About: "My note for the morning.", Keywords: "daily", Body: "{date format=\"dddd, D MMMM\"}\nYesterday: {cursor}\nToday: \nIn the way: "},
	})
	if err != nil {
		return err
	}
	if _, err = s.fill(ws, owner, owner, []draft{{Kind: "snippet", Name: "Board intro", About: "Private draft of the owner.", Body: "Dear board, the numbers for {date format=\"MMMM YYYY\"} are attached.{cursor}"}}); err != nil {
		return err
	}
	// a second version, so that there is something to compare
	d := cmd("Fix names", "Cleans a text and writes product names as we do.", "house style terms brand", st("tidy"), st("terms"), st("replace", "find", "colour full", "with", "colourful", "case", "any"))
	if err = d.check(); err != nil {
		return err
	}
	e := cmd("Order totals", "Adds amounts and shows every line with its result.", "sum invoice money", st("tidy"), st("calc", "show", "both", "places", "2"))
	if err = e.check(); err != nil {
		return err
	}
	f := cmd("Address list", "One address on each line, for the newsletter tool.", "email extract", st("extract", "what", "emails"), st("lines", "do", "sort"))
	if err = f.check(); err != nil {
		return err
	}
	err = s.do(func(q query) error {
		if err := s.change(q, ws, ids["fix-names"], 1, manager, d, "People kept writing it apart"); err != nil {
			return err
		}
		for _, p := range []struct {
			d            draft
			target, base int64
			note         string
			ago          int64
		}{{e, ids["order-totals"], 1, "I would like to see which line gives which amount.", 5400}, {f, 0, 0, "Handy when a customer sends a long thread.", 2400}} {
			r := p.d.row()
			r["workspace_id"], r["user_id"], r["target_id"], r["base_rev"], r["note"], r["created_at"] = ws, editor, p.target, p.base, p.note, now-p.ago
			if _, err := insert(q, "proposals", r); err != nil {
				return err
			}
		}
		_, err := insert(q, "proposals", Row{"workspace_id": ws, "user_id": editor, "kind": "link", "slug": "old-wiki", "name": "Old wiki", "about": "", "keywords": "", "body": "https://wiki.oakmere.example/{argument name=\"page\"}", "status": "rejected", "reviewer_id": manager, "answer": "The wiki moves next month. Let us wait for the new address.", "created_at": now - 200000, "decided_at": now - 170000})
		return err
	})
	if err != nil {
		return err
	}
	for _, u := range []int64{owner, manager, editor} {
		for i, n := range []string{"release-notes", "fix-names", "tidy-list", "sensor-offline", "csv-to-table", "reply-kindly"} {
			if _, err := a.DB.Run("INSERT INTO uses(workspace_id,user_id,item_id,n,last_at) VALUES(?,?,?,?,?)", ws, u, ids[n], 40-6*i, now-int64(i)*7000); err != nil {
				return err
			}
		}
	}
	if _, err := a.DB.Run("INSERT INTO uses(workspace_id,user_id,item_id,n,last_at) VALUES(?,?,?,?,?)", ws, editor, own["address-list"], 25, now-900); err != nil {
		return err
	}
	for _, h := range [][4]string{{"tidy-list", "Tidy list", "beds\npots\nbeds\nhoses", "beds\nhoses\npots"}, {"fix-names", "Fix names", "The loam sense app connects over wifi.", "The LoamSense app connects over Wi-Fi."}} {
		for _, u := range []int64{owner, editor} {
			if _, err := a.DB.Insert("past", Row{"workspace_id": ws, "user_id": u, "item_id": ids[h[0]], "kind": "command", "name": h[1], "input": h[2], "output": h[3], "created_at": now - 7300}); err != nil {
				return err
			}
		}
	}
	return nil
}
