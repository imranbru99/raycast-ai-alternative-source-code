// Package recipe is the engine behind commands, snippets and links.
//
// A template is read once, before any text of a person is filled in. Filled text is never
// read again, so a text that contains {selection} or anything else stays plain text.
package recipe

import (
	"crypto/rand"
	"fmt"
	"math/big"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"
)

// Limits of one run.
const (
	MaxText  = 1_000_000 // bytes of input
	MaxOut   = 2_000_000 // bytes of a result, also between two steps
	MaxSteps = 12
	MaxModel = 3
	maxTmpl  = 20_000
	maxArg   = 20_000
)

// Problem is an error that can be shown to the person who runs a recipe.
type Problem string

func (p Problem) Error() string { return string(p) }

func problem(f string, a ...any) error { return Problem(fmt.Sprintf(f, a...)) }

// Node is a piece of a template: fixed text, or a placeholder.
type Node struct {
	Lit  string
	Name string
	Attr map[string]string
	Mods []string
}

// Arg is a value that the person is asked for.
type Arg struct {
	Name     string   `json:"name"`
	Type     string   `json:"type"` // text, choice, number, date
	Options  []string `json:"options,omitempty"`
	Default  string   `json:"default,omitempty"`
	Required bool     `json:"required"`
}

// Env holds the values of one run.
type Env struct {
	Selection, Clipboard string
	Args                 map[string]string
	Now                  time.Time // in the time zone of the person
	Who                  string
}

var (
	names     = []string{"selection", "clipboard", "text", "argument", "date", "time", "datetime", "weekday", "uuid", "name", "cursor"}
	modifiers = []string{"trim", "upper", "lower", "json", "url", "quote"}
	argName   = regexp.MustCompile(`^[\p{L}\p{N}][\p{L}\p{N} _-]{0,39}$`)
)

// Parse reads a template. Braces that do not start a known placeholder stay as they are,
// and \{date} writes the placeholder itself.
func Parse(s string) ([]Node, error) {
	if len(s) > maxTmpl {
		return nil, problem("This text is too long. The limit is %d characters.", maxTmpl)
	}
	if !utf8.ValidString(s) {
		return nil, Problem("This text is not valid UTF-8.")
	}
	var out []Node
	var lit strings.Builder
	for i := 0; i < len(s); {
		if s[i] == '\\' && known(s[i+1:]) {
			lit.WriteByte('{')
			i += 2
			continue
		}
		if s[i] != '{' || !known(s[i:]) {
			lit.WriteByte(s[i])
			i++
			continue
		}
		n, size, err := placeholder(s[i:])
		if err != nil {
			return nil, err
		}
		if lit.Len() > 0 {
			out = append(out, Node{Lit: lit.String()})
			lit.Reset()
		}
		out = append(out, n)
		i += size
	}
	if lit.Len() > 0 {
		out = append(out, Node{Lit: lit.String()})
	}
	return out, nil
}

// word reads the small letters after the opening brace.
func word(s string) string {
	i := 1
	for i < len(s) && s[i] >= 'a' && s[i] <= 'z' {
		i++
	}
	return s[1:i]
}

func known(s string) bool {
	if s == "" || s[0] != '{' {
		return false
	}
	w := word(s)
	return slices.Contains(names, w) && len(s) > len(w)+1 && strings.IndexByte("} |", s[len(w)+1]) >= 0
}

func placeholder(s string) (Node, int, error) {
	n := Node{Name: word(s), Attr: map[string]string{}}
	i, bad := len(n.Name)+1, func(why string) (Node, int, error) {
		show := []rune(strings.SplitN(s, "\n", 2)[0])
		if len(show) > 40 {
			show = append(show[:40], '…')
		}
		return n, 0, problem("The placeholder %s %s. Write \\{ in front of it to keep it as text.", string(show), why)
	}
	space := func() {
		for i < len(s) && s[i] == ' ' {
			i++
		}
	}
	for {
		space()
		switch {
		case i >= len(s):
			return bad("has no closing brace")
		case s[i] == '}':
			return n, i + 1, check(&n)
		case s[i] == '|':
			i++
			space()
			j := i
			for i < len(s) && s[i] >= 'a' && s[i] <= 'z' {
				i++
			}
			if !slices.Contains(modifiers, s[j:i]) {
				return bad("needs one of " + strings.Join(modifiers, ", ") + " after the |")
			}
			n.Mods = append(n.Mods, s[j:i])
		default:
			j := i
			for i < len(s) && s[i] >= 'a' && s[i] <= 'z' {
				i++
			}
			k := s[j:i]
			if k == "" || !strings.HasPrefix(s[i:], `="`) {
				return bad(`is not finished. Its settings look like name="value"`)
			}
			i += 2
			var v strings.Builder
			for i < len(s) && s[i] != '"' {
				if s[i] == '\\' && i+1 < len(s) && (s[i+1] == '"' || s[i+1] == '\\') {
					i++
				}
				v.WriteByte(s[i])
				i++
			}
			if i >= len(s) {
				return bad("has no closing quotation mark")
			}
			i++
			if _, twice := n.Attr[k]; twice {
				return bad("has " + k + " twice")
			}
			n.Attr[k] = v.String()
		}
	}
}

func check(n *Node) error {
	allowed := map[string][]string{"argument": {"name", "type", "options", "default"}, "date": {"format", "offset"}, "time": {"format", "offset"}, "datetime": {"format", "offset"}, "weekday": {"offset"}}[n.Name]
	for k := range n.Attr {
		if !slices.Contains(allowed, k) {
			return problem("{%s} has no setting called %s.", n.Name, k)
		}
	}
	if o := n.Attr["offset"]; o != "" {
		if _, err := Shift(time.Unix(0, 0), o); err != nil {
			return err
		}
	}
	if n.Name != "argument" {
		return nil
	}
	a := n.arg()
	if !argName.MatchString(a.Name) {
		return Problem(`An argument needs a name of up to 40 letters, for example {argument name="tone"}.`)
	}
	if !slices.Contains([]string{"text", "choice", "number", "date"}, a.Type) {
		return problem("The argument %s has the unknown type %s. Use text, choice, number or date.", a.Name, a.Type)
	}
	if a.Type == "choice" && (len(a.Options) < 2 || len(a.Options) > 40) {
		return problem("The argument %s needs 2 to 40 options, separated by commas.", a.Name)
	}
	if a.Default != "" {
		if err := a.Fits(a.Default); err != nil {
			return problem("The default of the argument %s does not fit: %s", a.Name, err)
		}
	}
	return nil
}

func (n Node) arg() Arg {
	a := Arg{Name: strings.TrimSpace(n.Attr["name"]), Type: n.Attr["type"], Default: n.Attr["default"]}
	for o := range strings.SplitSeq(n.Attr["options"], ",") {
		if o = strings.TrimSpace(o); o != "" && !slices.Contains(a.Options, o) {
			a.Options = append(a.Options, o)
		}
	}
	if a.Type == "" {
		a.Type = "text"
		if len(a.Options) > 0 {
			a.Type = "choice"
		}
	}
	_, has := n.Attr["default"]
	a.Required = !has
	return a
}

// Fits checks one value against the type of an argument.
func (a Arg) Fits(v string) error {
	switch {
	case !utf8.ValidString(v):
		return problem("%s is not valid UTF-8.", a.Name)
	case len(v) > maxArg:
		return problem("%s is too long.", a.Name)
	case a.Type == "choice" && !slices.Contains(a.Options, v):
		return problem("%s must be one of %s.", a.Name, strings.Join(a.Options, ", "))
	case a.Type == "number":
		if _, ok := number(v); !ok {
			return problem("%s must be a number such as 12 or 0.5.", a.Name)
		}
	case a.Type == "date":
		if _, err := time.Parse("2006-01-02", v); err != nil {
			return problem("%s must be a date such as 2027-03-05.", a.Name)
		}
	}
	return nil
}

var plainNumber = regexp.MustCompile(`^-?\d{1,30}(\.\d{1,30})?$`)

func number(v string) (*big.Rat, bool) {
	if !plainNumber.MatchString(v) {
		return nil, false
	}
	return new(big.Rat).SetString(v)
}

// Args lists the arguments of several templates in the order of their first use.
func Args(all ...[]Node) ([]Arg, error) {
	out := []Arg{}
	for _, ns := range all {
		for _, n := range ns {
			if n.Name != "argument" {
				continue
			}
			a := n.arg()
			i := slices.IndexFunc(out, func(o Arg) bool { return o.Name == a.Name })
			switch {
			case i < 0:
				out = append(out, a)
			case len(n.Attr) == 1: // {argument name="x"} again means the one before
			case !slices.Equal(out[i].Options, a.Options) || out[i].Type != a.Type || out[i].Default != a.Default || out[i].Required != a.Required:
				return nil, problem("The argument %s is described in two different ways. Describe it once, and write only its name the next time.", a.Name)
			}
		}
	}
	if len(out) > 12 {
		return nil, Problem("Up to 12 arguments are possible.")
	}
	return out, nil
}

// Uses reports whether a template contains one of the placeholders.
func Uses(ns []Node, name ...string) bool {
	return slices.ContainsFunc(ns, func(n Node) bool { return slices.Contains(name, n.Name) })
}

// Settle checks given arguments and adds the defaults.
func Settle(args []Arg, given map[string]string) (map[string]string, error) {
	out := map[string]string{}
	for k := range given {
		if !slices.ContainsFunc(args, func(a Arg) bool { return a.Name == k }) {
			if len(args) == 0 {
				return nil, problem("There is no argument called %s. This one takes no arguments.", clip(k, 40))
			}
			have := []string{}
			for _, a := range args {
				have = append(have, a.Name)
			}
			return nil, problem("There is no argument called %s. Known: %s.", clip(k, 40), strings.Join(have, ", "))
		}
	}
	for _, a := range args {
		v := given[a.Name]
		if a.Type != "text" {
			v = strings.TrimSpace(v)
		}
		if v == "" {
			if a.Required {
				return nil, problem("%s is missing.", a.Name)
			}
			v = a.Default
		}
		if v != "" {
			if err := a.Fits(v); err != nil {
				return nil, err
			}
		}
		out[a.Name] = v
	}
	return out, nil
}

func clip(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n]) + "…"
	}
	return s
}

// value gives the text of a placeholder, before it is prepared for its place.
func (e *Env) value(n Node, text string) string {
	t := e.Now
	if o := n.Attr["offset"]; o != "" {
		t, _ = Shift(t, o)
	}
	v, f := "", n.Attr["format"]
	switch n.Name {
	case "selection":
		v = e.Selection
	case "clipboard":
		v = e.Clipboard
	case "text":
		v = text
	case "argument":
		v = e.Args[strings.TrimSpace(n.Attr["name"])]
	case "date":
		v = Format(t, either(f, "YYYY-MM-DD"))
	case "time":
		v = Format(t, either(f, "HH:mm"))
	case "datetime":
		v = Format(t, either(f, "YYYY-MM-DD HH:mm"))
	case "weekday":
		v = t.Weekday().String()
	case "uuid":
		b := make([]byte, 16)
		_, _ = rand.Read(b)
		b[6], b[8] = b[6]&15|64, b[8]&63|128
		v = fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
	case "name":
		v = e.Who
	}
	for _, m := range n.Mods {
		switch m {
		case "trim":
			v = strings.TrimSpace(v)
		case "upper":
			v = strings.ToUpper(v)
		case "lower":
			v = strings.ToLower(v)
		case "json":
			v = jsonText(v)
		case "url":
			v = escapeURL(v)
		case "quote":
			v = "> " + strings.ReplaceAll(v, "\n", "\n> ")
		}
	}
	return v
}

func either(a, b string) string {
	if a != "" {
		return a
	}
	return b
}

func escapeURL(s string) string { return strings.ReplaceAll(url.QueryEscape(s), "+", "%20") }

// fill puts the values into a template. prepare may change or refuse a value for its place.
func (e *Env) fill(g *gas, ns []Node, text string, prepare func(Node, string) (string, error)) (string, error) {
	b := buf{g: g}
	for _, n := range ns {
		if n.Name == "" {
			b.add(n.Lit)
			continue
		}
		v := e.value(n, text)
		if prepare != nil {
			var err error
			if v, err = prepare(n, v); err != nil {
				return "", err
			}
		}
		b.add(v)
	}
	return b.String(), nil
}

// Snippet fills a template and tells where the writing mark goes, counted in characters
// as browsers do (UTF-16), or -1.
func Snippet(ns []Node, e Env) (text string, cursor int, err error) {
	defer rescue(&err)
	g, cursor := newGas(), -1
	b := buf{g: g}
	for _, n := range ns {
		switch n.Name {
		case "":
			b.add(n.Lit)
		case "cursor":
			if cursor < 0 {
				cursor = len(utf16.Encode([]rune(b.String())))
			}
		default:
			b.add(e.value(n, e.Selection))
		}
	}
	return b.String(), cursor, nil
}

var shiftPart = regexp.MustCompile(`^\s*([+-]?)\s*(\d{1,5})\s*(min|mo|h|d|w|y)`)

// Shift moves a time by parts such as "+3d", "-2w", "1mo" or "+1d 2h". Months keep the day
// where they can: one month after 31 January is the last day of February.
func Shift(t time.Time, s string) (time.Time, error) {
	rest, sign := strings.TrimSpace(s), 1
	for rest != "" {
		m := shiftPart.FindStringSubmatch(rest)
		if m == nil {
			return t, problem("“%s” is not a distance in time. Use min, h, d, w, mo and y, for example +3d or -1mo.", clip(s, 40))
		}
		rest = strings.TrimSpace(rest[len(m[0]):])
		if m[1] == "-" {
			sign = -1
		} else if m[1] == "+" {
			sign = 1
		}
		n, _ := strconv.Atoi(m[2])
		n *= sign
		switch m[3] {
		case "min":
			t = t.Add(time.Duration(n) * time.Minute)
		case "h":
			t = t.Add(time.Duration(n) * time.Hour)
		case "d":
			t = t.AddDate(0, 0, n)
		case "w":
			t = t.AddDate(0, 0, 7*n)
		case "mo", "y":
			if m[3] == "y" {
				n *= 12
			}
			first := time.Date(t.Year(), t.Month()+time.Month(n), 1, t.Hour(), t.Minute(), t.Second(), 0, t.Location())
			last := first.AddDate(0, 1, -1).Day()
			t = first.AddDate(0, 0, min(t.Day(), last)-1)
		}
		if t.Year() < 1 || t.Year() > 9999 {
			return t, Problem("This leads to a year outside of 1 to 9999.")
		}
	}
	return t, nil
}

// Format writes a time with YYYY, MM, DD, HH, mm and ss, month and day names, or one of the
// words iso, long, short, unix and weekday.
func Format(t time.Time, f string) string {
	switch f {
	case "iso":
		return t.Format(time.RFC3339)
	case "long":
		f = "dddd, D MMMM YYYY"
	case "short":
		f = "D MMM YYYY"
	case "unix":
		return strconv.FormatInt(t.Unix(), 10)
	case "weekday":
		f = "dddd"
	}
	var b strings.Builder
	for i := 0; i < len(f); {
		hit := false
		for _, p := range [][2]string{{"YYYY", "2006"}, {"YY", "06"}, {"MMMM", "January"}, {"MMM", "Jan"}, {"MM", "01"}, {"M", "1"}, {"DD", "02"}, {"dddd", "Monday"}, {"ddd", "Mon"}, {"D", "2"}, {"HH", "15"}, {"hh", "03"}, {"mm", "04"}, {"ss", "05"}, {"A", "PM"}} {
			if strings.HasPrefix(f[i:], p[0]) {
				b.WriteString(t.Format(p[1]))
				i, hit = i+len(p[0]), true
				break
			}
		}
		if !hit {
			b.WriteByte(f[i])
			i++
		}
	}
	return b.String()
}
