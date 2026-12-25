package recipe

import (
	"bytes"
	"encoding/base64"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"html"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Param is a setting of a step. Settings with Fill may contain placeholders.
type Param struct {
	Name    string      `json:"name"`
	Label   string      `json:"label"`
	Type    string      `json:"type"` // select, text, area
	Options [][2]string `json:"options,omitempty"`
	Default string      `json:"default"`
	Hint    string      `json:"hint,omitempty"`
	Fill    bool        `json:"fill"`
	Need    bool        `json:"need"`
}

// Op is a kind of step.
type Op struct {
	Key    string  `json:"key"`
	Label  string  `json:"label"`
	Help   string  `json:"help"`
	Params []Param `json:"params"`
}

func pick(name, label, def string, kv ...string) Param {
	p := Param{Name: name, Label: label, Type: "select", Default: def}
	for i := 0; i < len(kv); i += 2 {
		p.Options = append(p.Options, [2]string{kv[i], kv[i+1]})
	}
	return p
}

var yesNo = []string{"no", "No", "yes", "Yes"}

// Ops is everything that a command can do. The editor and the checks both read this list.
var Ops = []Op{
	{"model", "Ask the language model", "Sends your instruction and the text to the connected model.", []Param{
		{Name: "prompt", Label: "Instruction", Type: "area", Fill: true, Need: true, Hint: "Rewrite the text in a {argument name=\"tone\" options=\"formal, friendly\"} tone."},
		{Name: "voice", Label: "Preset", Type: "text", Hint: "Name of a preset, or empty"}}},
	{"template", "Put into a template", "Builds a new text around the old one.", []Param{{Name: "template", Label: "Template", Type: "area", Default: "{text}", Fill: true, Need: true}}},
	{"replace", "Find and replace", "Plain text, or a pattern with $1 in the replacement.", []Param{
		{Name: "find", Label: "Find", Type: "text", Fill: true, Need: true}, {Name: "with", Label: "Replace with", Type: "text", Fill: true},
		pick("as", "Read as", "plain", "plain", "Plain text", "pattern", "Pattern"), pick("case", "Capital letters", "same", "same", "Must be the same", "any", "Do not matter")}},
	{"filter", "Keep or drop lines", "Works line by line.", []Param{pick("do", "What", "keep", "keep", "Keep lines with", "drop", "Drop lines with"), {Name: "find", Label: "Text", Type: "text", Fill: true, Need: true},
		pick("as", "Read as", "plain", "plain", "Plain text", "pattern", "Pattern"), pick("case", "Capital letters", "any", "any", "Do not matter", "same", "Must be the same")}},
	{"lines", "Arrange lines", "Sorts, numbers and cleans a list.", []Param{pick("do", "What", "sort", "sort", "Sort A to Z", "sort_desc", "Sort Z to A", "sort_number", "Sort by number", "reverse", "Turn around", "unique", "Drop repeated lines", "drop_empty", "Drop empty lines", "number", "Number the lines", "bullet", "Make bullet points", "unbullet", "Remove bullets and numbers")}},
	{"affix", "Start and end of each line", "Adds text in front of and behind each line.", []Param{{Name: "before", Label: "In front", Type: "text", Fill: true}, {Name: "after", Label: "Behind", Type: "text", Fill: true}}},
	{"join", "Join lines", "Makes one line of many.", []Param{{Name: "with", Label: "Put between", Type: "text", Default: ", ", Fill: true}}},
	{"split", "Split into lines", "Starts a new line at each separator.", []Param{{Name: "at", Label: "Split at", Type: "text", Default: ",", Fill: true, Need: true}}},
	{"tidy", "Clean up", "Spaces, line breaks and marks that copying leaves behind.", []Param{pick("what", "What", "all", "all", "Everything below", "spaces", "Double spaces and line ends", "blank", "Extra empty lines", "quotes", "Curly quotes to straight ones", "hidden", "Invisible characters")}},
	{"case", "Change case", "Capital and small letters.", []Param{pick("to", "To", "sentence", "sentence", "Sentence case", "title", "Title Case", "upper", "UPPER CASE", "lower", "lower case", "camel", "camelCase", "snake", "snake_case", "kebab", "kebab-case")}},
	{"extract", "Collect from the text", "One result on each line, each only once.", []Param{pick("what", "What", "links", "links", "Web addresses", "emails", "Email addresses", "numbers", "Numbers")}},
	{"count", "Count", "Characters, words, lines and reading time.", []Param{}},
	{"data", "Convert data", "JSON, CSV and tables.", []Param{pick("do", "What", "json_pretty", "json_pretty", "Format JSON", "json_compact", "Compact JSON", "csv_json", "CSV to JSON", "json_csv", "JSON to CSV", "csv_table", "CSV to a Markdown table")}},
	{"code", "Encode or decode", "For addresses, HTML and Base64.", []Param{pick("do", "What", "url", "url", "Encode for an address", "unurl", "Decode from an address", "html", "Escape HTML", "unhtml", "Unescape HTML", "base64", "To Base64", "unbase64", "From Base64", "json", "As a JSON string", "slug", "As a short name for addresses")}},
	{"calc", "Calculate", "Exact, with + - * / ^ %, brackets, round, min, max, sum, avg, abs and sqrt.", []Param{{Name: "expr", Label: "Calculation", Type: "text", Fill: true, Hint: "Empty: calculate each line of the text"}, pick("show", "Show", "result", "result", "Results", "both", "Calculation = result", "total", "Results and total"), pick("places", "Decimals", "6", "0", "0", "2", "2", "4", "4", "6", "6", "12", "12")}},
	{"units", "Convert units", "Finds amounts such as 12 lb or 30 °C anywhere in the text.", []Param{pick("to", "To", "metric", append([]string{"metric", "Metric", "imperial", "US units"}, unitChoices()...)...), pick("places", "Decimals", "2", "0", "0", "1", "1", "2", "2", "4", "4")}},
	{"time", "Dates and time zones", "One date or time on each line.", []Param{{Name: "from", Label: "Time zone of the text", Type: "text", Hint: "Empty: your own"}, {Name: "to", Label: "Change to time zone", Type: "text", Hint: "Asia/Tokyo"}, {Name: "add", Label: "Add", Type: "text", Hint: "+3d or -1mo", Fill: true}, {Name: "format", Label: "Write as", Type: "text", Default: "YYYY-MM-DD HH:mm", Need: true, Hint: "long, iso, unix or D MMM YYYY"}}},
	{"terms", "House words", "Writes names and terms as in the shared list.", []Param{}},
}

// OpOf finds a kind of step.
func OpOf(key string) *Op {
	for i := range Ops {
		if Ops[i].Key == key {
			return &Ops[i]
		}
	}
	return nil
}

// Step is one part of a command.
type Step struct {
	Op  string            `json:"op"`
	Set map[string]string `json:"set"`
}

// Recipe is a command that was read and checked.
type Recipe struct {
	Steps  []Step
	Args   []Arg
	Models int
	// NeedText tells that the command starts from the text; NeedClip that it uses the second text.
	NeedText, NeedClip bool
	tmpl               []map[string][]Node
}

// Read checks the steps of a command. Afterwards each step has all settings.
func Read(steps []Step) (*Recipe, error) {
	if len(steps) == 0 {
		return nil, Problem("Add at least one step.")
	}
	if len(steps) > MaxSteps {
		return nil, problem("A command can have up to %d steps.", MaxSteps)
	}
	r, all := &Recipe{}, [][]Node{}
	for i, st := range steps {
		op := OpOf(st.Op)
		at := func(err error) error { return problem("Step %d: %s", i+1, err) }
		if op == nil {
			return nil, problem("Step %d: there is no step called %s.", i+1, clip(st.Op, 30))
		}
		set, tm := map[string]string{}, map[string][]Node{}
		for k := range st.Set {
			if !slices.ContainsFunc(op.Params, func(p Param) bool { return p.Name == k }) {
				return nil, at(problem("%s has no setting called %s.", op.Label, clip(k, 30)))
			}
		}
		for _, p := range op.Params {
			v, given := st.Set[p.Name]
			if !given {
				v = p.Default
			}
			if p.Type == "select" && !slices.ContainsFunc(p.Options, func(o [2]string) bool { return o[0] == v }) {
				return nil, at(problem("%s cannot be %s.", p.Label, clip(v, 30)))
			}
			if p.Need && v == "" {
				return nil, at(problem("%s is empty.", p.Label))
			}
			if p.Type != "area" && len(v) > 1000 {
				return nil, at(problem("%s is too long.", p.Label))
			}
			if p.Fill {
				ns, err := Parse(v)
				if err != nil {
					return nil, at(err)
				}
				if Uses(ns, "cursor") {
					return nil, at(Problem("{cursor} only works in snippets."))
				}
				tm[p.Name] = ns
				all = append(all, ns)
				r.NeedClip = r.NeedClip || Uses(ns, "clipboard")
				r.NeedText = r.NeedText || Uses(ns, "selection") || i == 0 && Uses(ns, "text")
			}
			set[p.Name] = v
		}
		switch st.Op {
		case "model":
			r.Models++
		case "replace", "filter":
			if set["as"] == "pattern" {
				// placeholders stand for plain text, so the fixed parts must make sense around it
				if _, err := pattern(joined(tm["find"], "x"), false); err != nil {
					return nil, at(err)
				}
			}
		case "time":
			for _, z := range []string{set["from"], set["to"]} {
				if _, err := zone(z, time.UTC); err != nil {
					return nil, at(err)
				}
			}
		}
		if i == 0 && !(st.Op == "template" || st.Op == "calc" && set["expr"] != "" || st.Op == "model") {
			r.NeedText = true
		}
		r.Steps, r.tmpl = append(r.Steps, Step{st.Op, set}), append(r.tmpl, tm)
	}
	if r.Models > MaxModel {
		return nil, problem("A command can ask the model up to %d times.", MaxModel)
	}
	var err error
	r.Args, err = Args(all...)
	return r, err
}

func joined(ns []Node, with string) string {
	s := ""
	for _, n := range ns {
		if n.Name != "" {
			s += with
		}
		s += n.Lit
	}
	return s
}

func zone(name string, own *time.Location) (*time.Location, error) {
	if name == "" {
		return own, nil
	}
	l, err := time.LoadLocation(name)
	if err != nil || name == "Local" {
		return nil, problem("%s is not a known time zone. Write one like Europe/Lisbon.", clip(name, 40))
	}
	return l, nil
}

func eachLine(g *gas, s string, fn func(string) (string, bool, error)) (string, error) {
	b, first := buf{g: g}, true
	for l := range strings.SplitSeq(s, "\n") {
		g.tick()
		v, keep, err := fn(l)
		if err != nil {
			return "", err
		}
		if !keep {
			continue
		}
		if !first {
			b.add("\n")
		}
		first = false
		b.add(v)
	}
	return b.String(), nil
}

var (
	bullet    = regexp.MustCompile(`^(\s*)(?:[-*+•–◦▪]|\(?\d{1,4}[.)])\s+`)
	spaces    = regexp.MustCompile(`[ \t\x{00a0}\x{2000}-\x{200a}\x{202f}\x{3000}]+`)
	blanks    = regexp.MustCompile(`\n{3,}`)
	leading   = regexp.MustCompile(`[-+]?\d+(?:\.\d+)?`)
	links     = regexp.MustCompile(`(?i)\bhttps?://[^\s<>"'` + "`" + `)\]}]+`)
	emails    = regexp.MustCompile(`(?i)[a-z0-9._%+-]{1,64}@[a-z0-9-]{1,63}(?:\.[a-z0-9-]{1,63})+`)
	amounts   = regexp.MustCompile(`[-+]?\d+(?:[.,]\d+)*`)
	straight  = strings.NewReplacer("“", `"`, "”", `"`, "„", `"`, "«", `"`, "»", `"`, "‘", "'", "’", "'", "‚", "'", "…", "...", "–", "-", "—", "-")
	invisible = strings.NewReplacer("\u200b", "", "\u200c", "", "\u200d", "", "\u2060", "", "\ufeff", "", "\u00ad", "", "\u200e", "", "\u200f", "", "\u202a", "", "\u202b", "", "\u202c", "", "\u202d", "", "\u202e", "")
)

func arrange(g *gas, s, do string) (string, error) {
	if do == "number" || do == "bullet" || do == "unbullet" || do == "drop_empty" {
		n := 0
		return eachLine(g, s, func(l string) (string, bool, error) {
			empty := strings.TrimSpace(l) == ""
			switch {
			case do == "drop_empty":
				return l, !empty, nil
			case empty:
				return l, true, nil
			}
			l = bullet.ReplaceAllString(l, "$1")
			n++
			if do == "number" {
				l = strconv.Itoa(n) + ". " + strings.TrimLeft(l, " \t")
			} else if do == "bullet" {
				l = "- " + strings.TrimLeft(l, " \t")
			}
			return l, true, nil
		})
	}
	ls := strings.Split(s, "\n")
	switch do {
	case "reverse":
		slices.Reverse(ls)
	case "unique":
		seen := map[string]bool{}
		ls = slices.DeleteFunc(ls, func(l string) bool {
			if strings.TrimSpace(l) == "" {
				return false
			}
			was := seen[l]
			seen[l] = true
			return was
		})
	default:
		type line struct {
			s, k string
			n    float64
			has  bool
		}
		ks := make([]line, 0, len(ls))
		for _, l := range ls {
			g.tick()
			if strings.TrimSpace(l) == "" {
				continue // empty lines have no place in a sorted list
			}
			x := line{s: l, k: strings.ToLower(strings.TrimSpace(l))}
			if do == "sort_number" {
				if m := leading.FindString(l); m != "" {
					x.n, _ = strconv.ParseFloat(m, 64)
					x.has = true
				}
			}
			ks = append(ks, x)
		}
		slices.SortStableFunc(ks, func(a, b line) int {
			if do == "sort_number" && (a.has || b.has) {
				if a.has != b.has {
					return map[bool]int{true: -1, false: 1}[a.has]
				}
				if a.n != b.n {
					return map[bool]int{true: -1, false: 1}[a.n < b.n]
				}
			}
			return strings.Compare(a.k, b.k)
		})
		if do == "sort_desc" {
			slices.Reverse(ks)
		}
		ls = ls[:0]
		for _, k := range ks {
			ls = append(ls, k.s)
		}
	}
	return strings.Join(ls, "\n"), nil
}

func tidy(s, what string) string {
	all := what == "all"
	s = strings.ReplaceAll(s, "\r\n", "\n")
	if all || what == "hidden" {
		s = invisible.Replace(s)
	}
	if all || what == "quotes" {
		s = straight.Replace(s)
	}
	if all || what == "spaces" {
		ls := strings.Split(s, "\n")
		for i, l := range ls {
			in := len(l) - len(strings.TrimLeft(l, " \t"))
			ls[i] = strings.TrimRightFunc(l[:in]+spaces.ReplaceAllString(l[in:], " "), unicode.IsSpace)
		}
		s = strings.Join(ls, "\n")
	}
	if all || what == "blank" {
		s = blanks.ReplaceAllString(s, "\n\n")
	}
	if all {
		s = strings.Trim(s, "\n")
	}
	return s
}

// parts splits a name such as "HTTPServer port_2" into its words.
func parts(s string) []string {
	out, cur, rs := []string{}, []rune{}, []rune(s)
	end := func() {
		if len(cur) > 0 {
			out = append(out, string(cur))
			cur = nil
		}
	}
	for i, r := range rs {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && !unicode.IsMark(r) {
			end()
			continue
		}
		if unicode.IsUpper(r) && i > 0 && (unicode.IsLower(rs[i-1]) || unicode.IsUpper(rs[i-1]) && i+1 < len(rs) && unicode.IsLower(rs[i+1])) {
			end()
		}
		cur = append(cur, r)
	}
	end()
	return out
}

func first(s string) string {
	r, n := utf8.DecodeRuneInString(s)
	if n == 0 {
		return ""
	}
	return string(unicode.ToTitle(r)) + s[n:]
}

func changeCase(g *gas, s, to string) (string, error) {
	switch to {
	case "upper":
		return strings.ToUpper(s), nil
	case "lower":
		return strings.ToLower(s), nil
	case "camel", "snake", "kebab":
		return eachLine(g, s, func(l string) (string, bool, error) {
			ws := parts(l)
			for i, w := range ws {
				ws[i] = strings.ToLower(w)
				if to == "camel" && i > 0 {
					ws[i] = first(ws[i])
				}
			}
			return strings.Join(ws, map[string]string{"camel": "", "snake": "_", "kebab": "-"}[to]), true, nil
		})
	}
	var b strings.Builder
	start, inWord := true, false
	for _, r := range s {
		letter := unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r)
		switch {
		case letter && (to == "title" && !inWord || to == "sentence" && start):
			b.WriteRune(unicode.ToTitle(r))
			start = false
		case letter:
			b.WriteString(strings.ToLower(string(r)))
		default:
			b.WriteRune(r)
			if strings.ContainsRune(".!?\n", r) {
				start = true
			}
		}
		inWord = letter || inWord && (r == '\'' || r == '’')
	}
	return b.String(), nil
}

func count(s string) string {
	words, sentences, mark := 0, 0, false
	for _, w := range strings.FieldsFunc(s, unicode.IsSpace) {
		if strings.IndexFunc(w, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) >= 0 {
			words++
			mark = true
		}
		if mark && strings.ContainsAny(strings.TrimRight(w, `"'”’)»`), ".!?") && strings.ContainsAny(w[max(0, len(w)-6):], ".!?") {
			sentences++
			mark = false
		}
	}
	if mark {
		sentences++
	}
	chars, solid, lines := utf8.RuneCountInString(s), 0, 0
	for _, r := range s {
		if !unicode.IsSpace(r) {
			solid++
		}
	}
	if s != "" {
		lines = strings.Count(strings.TrimSuffix(s, "\n"), "\n") + 1
	}
	read := "under a minute"
	if m := (words + 110) / 220; m > 0 {
		read = strconv.Itoa(m) + " min"
	}
	return fmt.Sprintf("Characters: %d\nWithout spaces: %d\nWords: %d\nSentences: %d\nLines: %d\nReading time: %s", chars, solid, words, sentences, lines, read)
}

func collect(g *gas, s, what string) string {
	re := map[string]*regexp.Regexp{"links": links, "emails": emails, "numbers": amounts}[what]
	seen, b := map[string]bool{}, buf{g: g}
	for _, m := range re.FindAllString(s, 100_000) {
		m = strings.TrimRight(m, ".,;:!?")
		k := m
		if what == "emails" {
			k = strings.ToLower(m)
		}
		if m == "" || seen[k] {
			continue
		}
		seen[k] = true
		if b.Len() > 0 {
			b.add("\n")
		}
		b.add(m)
	}
	return b.String()
}

func jsonText(s string) string {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	_ = e.Encode(s)
	t := strings.TrimSuffix(b.String(), "\n")
	return t[1 : len(t)-1]
}

// deep reports whether brackets are nested further than is sensible to indent.
func deep(s string) bool {
	d, in := 0, false
	for i := 0; i < len(s); i++ {
		switch c := s[i]; {
		case in && c == '\\':
			i++
		case c == '"':
			in = !in
		case in:
		case c == '{' || c == '[':
			if d++; d > 100 {
				return true
			}
		case c == '}' || c == ']':
			d--
		}
	}
	return false
}

func jsonProblem(s string, err error) error {
	at := int64(len(s))
	switch e := err.(type) {
	case *json.SyntaxError:
		at = e.Offset
	case *json.UnmarshalTypeError:
		at = e.Offset
	}
	line := strings.Count(s[:min(int(at), len(s))], "\n") + 1
	return problem("This is not valid JSON. The first problem is in line %d.", line)
}

func table(s string) ([][]string, error) {
	head, _, _ := strings.Cut(strings.TrimLeft(s, "\ufeff\n"), "\n")
	r := csv.NewReader(strings.NewReader(strings.TrimLeft(s, "\ufeff\n")))
	for _, c := range ";\t|" {
		if strings.Count(head, string(c)) > strings.Count(head, string(r.Comma)) {
			r.Comma = c
		}
	}
	r.LazyQuotes, r.FieldsPerRecord = true, -1
	rs, err := r.ReadAll()
	if err != nil {
		return nil, Problem("This is not a table that I can read as CSV.")
	}
	if len(rs) == 0 {
		return nil, Problem("There is no table in this text.")
	}
	n := 0
	for _, x := range rs {
		n = max(n, len(x))
	}
	if n > 500 {
		return nil, Problem("A table can have up to 500 columns.")
	}
	if n*len(rs) > 1_000_000 {
		return nil, Problem("This table has too many cells.")
	}
	seen := map[string]bool{}
	for i := range n {
		if i >= len(rs[0]) {
			rs[0] = append(rs[0], "")
		}
		h := strings.TrimSpace(rs[0][i])
		if h == "" {
			h = "column " + strconv.Itoa(i+1)
		}
		for k, base := 2, h; seen[h]; k++ {
			h = base + " " + strconv.Itoa(k)
		}
		seen[h] = true
		rs[0][i] = h
	}
	for i := range rs {
		for len(rs[i]) < n {
			rs[i] = append(rs[i], "")
		}
	}
	return rs, nil
}

func convert(g *gas, s, do string) (string, error) {
	switch do {
	case "json_pretty", "json_compact":
		if deep(s) {
			return "", Problem("This JSON has more than 100 levels.")
		}
		var b bytes.Buffer
		var err error
		if do == "json_pretty" {
			err = json.Indent(&b, []byte(strings.TrimSpace(s)), "", "  ")
		} else {
			err = json.Compact(&b, []byte(s))
		}
		if err != nil {
			return "", jsonProblem(s, err)
		}
		return b.String(), nil
	case "csv_json":
		rs, err := table(s)
		if err != nil {
			return "", err
		}
		b := buf{g: g}
		b.add("[")
		for i, r := range rs[1:] {
			if i > 0 {
				b.add(",")
			}
			b.add("\n  {")
			for j, v := range r {
				if j > 0 {
					b.add(", ")
				}
				b.add(`"` + jsonText(rs[0][j]) + `": "` + jsonText(v) + `"`)
			}
			b.add("}")
		}
		b.add("\n]")
		return b.String(), nil
	case "csv_table":
		rs, err := table(s)
		if err != nil {
			return "", err
		}
		b := buf{g: g}
		for i, r := range rs {
			for _, v := range r {
				b.add("| " + strings.ReplaceAll(strings.Join(strings.Fields(v), " "), "|", `\|`) + " ")
			}
			b.add("|\n")
			if i == 0 {
				b.add(strings.Repeat("| --- ", len(r)) + "|\n")
			}
		}
		return strings.TrimSuffix(b.String(), "\n"), nil
	}
	return jsonCSV(g, s)
}

func jsonCSV(g *gas, s string) (string, error) {
	if deep(s) {
		return "", Problem("This JSON has more than 100 levels.")
	}
	var list []json.RawMessage
	if err := json.Unmarshal([]byte(s), &list); err != nil {
		if !json.Valid([]byte(s)) {
			return "", jsonProblem(s, json.Unmarshal([]byte(s), new(any)))
		}
		list = []json.RawMessage{json.RawMessage(s)}
	}
	cell := func(m json.RawMessage) string {
		var t string
		if json.Unmarshal(m, &t) == nil {
			return t
		}
		var b bytes.Buffer
		_ = json.Compact(&b, m)
		return b.String()
	}
	head, at, rs := []string{}, map[string]int{}, []map[string]string{}
	for _, m := range list {
		g.tick()
		d := json.NewDecoder(bytes.NewReader(m))
		if t, err := d.Token(); err != nil || t != json.Delim('{') {
			return "", Problem("For CSV, the JSON must be a list of objects, such as [{\"name\": \"Ana\"}].")
		}
		row := map[string]string{}
		for d.More() {
			k, err := d.Token()
			if err != nil {
				return "", jsonProblem(s, err)
			}
			var v json.RawMessage
			if err := d.Decode(&v); err != nil {
				return "", jsonProblem(s, err)
			}
			key, _ := k.(string)
			if _, ok := at[key]; !ok {
				if at[key] = len(head); len(head) >= 500 {
					return "", Problem("A table can have up to 500 columns.")
				}
				head = append(head, key)
			}
			row[key] = cell(v)
		}
		rs = append(rs, row)
	}
	if len(head) == 0 {
		return "", Problem("There are no values in this JSON.")
	}
	if len(head)*len(rs) > 1_000_000 {
		return "", Problem("This table has too many cells.")
	}
	b := buf{g: g}
	w := csv.NewWriter(writer{&b})
	_ = w.Write(head)
	for _, r := range rs {
		rec := make([]string, len(head))
		for i, h := range head {
			rec[i] = r[h]
		}
		_ = w.Write(rec)
	}
	w.Flush()
	return strings.TrimSuffix(b.String(), "\n"), nil
}

type writer struct{ b *buf }

func (w writer) Write(p []byte) (int, error) { w.b.add(string(p)); return len(p), nil }

func encode(s, do string) (string, error) {
	switch do {
	case "url":
		return escapeURL(s), nil
	case "unurl":
		v, err := url.QueryUnescape(s)
		if err != nil || !utf8.ValidString(v) {
			return "", Problem("This text is not a valid encoded address.")
		}
		return v, nil
	case "html":
		return html.EscapeString(s), nil
	case "unhtml":
		return html.UnescapeString(s), nil
	case "base64":
		return base64.StdEncoding.EncodeToString([]byte(s)), nil
	case "unbase64":
		t := strings.TrimRight(strings.NewReplacer("-", "+", "_", "/").Replace(strings.Join(strings.Fields(s), "")), "=")
		v, err := base64.RawStdEncoding.DecodeString(t)
		if err != nil {
			return "", Problem("This is not Base64.")
		}
		if !utf8.Valid(v) {
			return "", Problem("This Base64 holds a file, not a text.")
		}
		return string(v), nil
	case "json":
		return `"` + jsonText(s) + `"`, nil
	}
	return Slug(s), nil
}

var plainLetters = strings.NewReplacer("ä", "ae", "ö", "oe", "ü", "ue", "ß", "ss", "à", "a", "á", "a", "â", "a", "ã", "a", "å", "a", "æ", "ae", "ç", "c", "č", "c", "ć", "c", "è", "e", "é", "e", "ê", "e", "ë", "e", "ě", "e", "ì", "i", "í", "i", "î", "i", "ï", "i", "ı", "i", "ñ", "n", "ń", "n", "ò", "o", "ó", "o", "ô", "o", "õ", "o", "ø", "o", "œ", "oe", "ř", "r", "ş", "s", "š", "s", "ś", "s", "ù", "u", "ú", "u", "û", "u", "ů", "u", "ý", "y", "ž", "z", "ż", "z", "ź", "z", "ł", "l", "đ", "d", "ğ", "g")

// Slug makes a short name of small letters, digits and hyphens.
func Slug(s string) string {
	var b strings.Builder
	gap := false
	for _, r := range plainLetters.Replace(strings.ToLower(s)) {
		if r >= 'a' && r <= 'z' || r >= '0' && r <= '9' {
			if gap && b.Len() > 0 {
				b.WriteByte('-')
			}
			gap = false
			b.WriteRune(r)
		} else if !unicode.IsMark(r) {
			gap = true
		}
	}
	return b.String()
}

var clock = []string{time.RFC3339, "2006-01-02 15:04:05", "2006-01-02T15:04:05", "2006-01-02 15:04", "2006-01-02T15:04", "2006-01-02", "2 January 2006 15:04", "2 January 2006", "2 Jan 2006 15:04", "2 Jan 2006", "January 2, 2006", "Jan 2, 2006", "15:04"}

func when(s string, l *time.Location, now time.Time) (time.Time, error) {
	for _, f := range clock {
		t, err := time.ParseInLocation(f, s, l)
		if err != nil {
			continue
		}
		if f == "15:04" {
			d := now.In(l)
			t = time.Date(d.Year(), d.Month(), d.Day(), t.Hour(), t.Minute(), 0, 0, l)
			if t.Format(f) != s {
				return t, problem("%s does not exist today in %s, because the clocks change.", s, l)
			}
			return t, nil
		}
		if f != time.RFC3339 {
			if u, _ := time.Parse(f, s); u.Hour() != t.Hour() || u.Minute() != t.Minute() {
				return t, problem("%s does not exist in %s, because the clocks change.", s, l)
			}
		}
		return t, nil
	}
	if n, err := strconv.ParseInt(s, 10, 64); err == nil && len(s) == 10 {
		return time.Unix(n, 0).In(l), nil
	}
	return time.Time{}, problem("I cannot read “%s” as a date or time. Write it like 2027-03-05 14:30.", clip(s, 40))
}
