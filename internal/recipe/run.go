package recipe

import (
	"context"
	"errors"
	"math/big"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// Material is a text that goes to the model as data, next to the instruction.
type Material struct{ Name, Text string }

// Ask is one question to a model. The instruction comes from the recipe. Free text of the
// person is never part of it: the instruction only names the material.
type Ask struct {
	Instruction, Voice string
	Material           []Material
}

// Tools are what a run may use from outside.
type Tools struct {
	Model func(context.Context, Ask) (string, error)
	Terms [][2]string // as written, as wanted
}

// Trace tells what one step did.
type Trace struct {
	Label  string `json:"label"`
	Millis int64  `json:"millis"`
	Size   int    `json:"size"`
	Model  bool   `json:"model"`
}

// Run carries out a command. It returns the steps that were done, also after a problem.
func (r *Recipe) Run(x context.Context, e Env, t Tools) (out string, done []Trace, err error) {
	for _, s := range []string{e.Selection, e.Clipboard} {
		if len(s) > MaxText {
			return "", nil, Problem("The text is larger than 1 MB.")
		}
		if !utf8.ValidString(s) {
			return "", nil, Problem("The text is not valid UTF-8.")
		}
	}
	e.Selection, e.Clipboard = strings.ReplaceAll(e.Selection, "\r\n", "\n"), strings.ReplaceAll(e.Clipboard, "\r\n", "\n")
	if e.Args, err = Settle(r.Args, e.Args); err != nil {
		return "", nil, err
	}
	if r.NeedText && strings.TrimSpace(e.Selection) == "" {
		return "", nil, Problem("This command needs a text to work on.")
	}
	out = e.Selection
	left := RunTime
	for i, st := range r.Steps {
		if err := x.Err(); err != nil {
			return "", done, err
		}
		began := time.Now()
		next, err := r.step(x, i, &e, out, t, left)
		took := time.Since(began)
		if st.Op != "model" {
			left -= took
		}
		if err != nil {
			var p Problem
			if errors.As(err, &p) && len(r.Steps) > 1 {
				err = problem("Step %d, %s: %s", i+1, strings.ToLower(OpOf(st.Op).Label), string(p))
			}
			return "", done, err
		}
		if len(next) > MaxOut {
			return "", done, Problem("The result became larger than 2 MB, so it was stopped.")
		}
		out = next
		done = append(done, Trace{OpOf(st.Op).Label, took.Milliseconds(), utf8.RuneCountInString(out), st.Op == "model"})
	}
	return out, done, nil
}

func (r *Recipe) step(x context.Context, i int, e *Env, s string, t Tools, left time.Duration) (out string, err error) {
	defer rescue(&err)
	st, tm, g := r.Steps[i], r.tmpl[i], &gas{until: time.Now().Add(left)}
	fill := func(k string) string {
		v, err := e.fill(g, tm[k], s, nil)
		if err != nil {
			panic(stop(err.Error()))
		}
		return v
	}
	set := st.Set
	switch st.Op {
	case "model":
		return ask(x, g, e, r.Args, tm["prompt"], s, set["voice"], t)
	case "template":
		return fill("template"), nil
	case "replace", "filter":
		fold := set["case"] == "any"
		if set["as"] != "pattern" {
			find := fill("find")
			if find == "" {
				return "", Problem("There is nothing to look for.")
			}
			if utf8.RuneCountInString(find) > 1000 {
				return "", Problem("The text to look for can have up to 1,000 characters.")
			}
			if st.Op == "replace" {
				return replacePlain(g, s, find, fill("with"), fold), nil
			}
			return eachLine(g, s, func(l string) (string, bool, error) {
				return l, contains(g, l, find, fold) == (set["do"] == "keep"), nil
			})
		}
		find, err := e.fill(g, tm["find"], s, func(_ Node, v string) (string, error) { return quoteMeta(v), nil })
		if err != nil {
			return "", err
		}
		re, err := pattern(find, fold)
		if err != nil {
			return "", err
		}
		if st.Op == "filter" {
			return eachLine(g, s, func(l string) (string, bool, error) {
				g.now()
				return l, re.MatchString(l) == (set["do"] == "keep"), nil
			})
		}
		with, err := e.fill(g, tm["with"], s, func(_ Node, v string) (string, error) { return strings.ReplaceAll(v, "$", "$$"), nil })
		if err != nil {
			return "", err
		}
		return replacePattern(g, s, re, with), nil
	case "lines":
		return arrange(g, s, set["do"])
	case "affix":
		before, after := fill("before"), fill("after")
		return eachLine(g, s, func(l string) (string, bool, error) {
			if strings.TrimSpace(l) == "" {
				return l, true, nil
			}
			return before + l + after, true, nil
		})
	case "join":
		b, with, n := buf{g: g}, fill("with"), 0
		for l := range strings.SplitSeq(s, "\n") {
			if l = strings.TrimSpace(l); l == "" {
				continue
			}
			if n++; n > 1 {
				b.add(with)
			}
			b.add(l)
		}
		return b.String(), nil
	case "split":
		b, at := buf{g: g}, fill("at")
		if at == "" {
			return "", Problem("There is nothing to split at.")
		}
		n := 0
		for l := range strings.SplitSeq(s, at) {
			if n++; n > 1 {
				b.add("\n")
			}
			b.add(strings.TrimSpace(l))
		}
		return b.String(), nil
	case "tidy":
		return tidy(s, set["what"]), nil
	case "case":
		return changeCase(g, s, set["to"])
	case "extract":
		return collect(g, s, set["what"]), nil
	case "count":
		return count(s), nil
	case "data":
		return convert(g, s, set["do"])
	case "code":
		return encode(s, set["do"])
	case "calc":
		return calculate(g, e, tm["expr"], s, set)
	case "units":
		n, _ := strconv.Atoi(set["places"])
		return convertUnits(g, s, set["to"], n)
	case "time":
		return times(g, e, s, set, fill("add"))
	case "terms":
		return house(g, s, t.Terms), nil
	}
	return "", Problem("This step does not exist.")
}

func quoteMeta(s string) string {
	var b strings.Builder
	for _, r := range s {
		if strings.ContainsRune(`\.+*?()|[]{}^$`, r) {
			b.WriteByte('\\')
		}
		b.WriteRune(r)
	}
	return b.String()
}

func calculate(g *gas, e *Env, expr []Node, s string, set map[string]string) (string, error) {
	places, _ := strconv.Atoi(set["places"])
	if len(expr) > 0 {
		// a value takes part as a number, it can never add operators
		v, err := e.fill(g, expr, s, func(n Node, v string) (string, error) {
			r, ok := number(strings.TrimSpace(v))
			if !ok {
				return "", problem("%s must be a number to calculate with it.", either(n.Attr["name"], "The text"))
			}
			return "(" + r.FloatString(30) + ")", nil
		})
		if err != nil {
			return "", err
		}
		r, err := Calc(v)
		if err != nil {
			return "", err
		}
		if set["show"] == "both" {
			shown, _ := e.fill(g, expr, s, func(_ Node, v string) (string, error) { return strings.TrimSpace(v), nil })
			return shown + " = " + Decimal(r, places), nil
		}
		return Decimal(r, places), nil
	}
	total, n := new(big.Rat), 0
	out, err := eachLine(g, s, func(l string) (string, bool, error) {
		if n++; strings.TrimSpace(l) == "" {
			return l, true, nil
		}
		g.now()
		r, err := Calc(l)
		if err != nil {
			return "", false, problem("Line %d: %s", n, err)
		}
		total = size(new(big.Rat).Add(total, r))
		if set["show"] == "both" {
			return strings.TrimSpace(l) + " = " + Decimal(r, places), true, nil
		}
		return Decimal(r, places), true, nil
	})
	if err == nil && set["show"] == "total" {
		out = strings.TrimRight(out, "\n") + "\nTotal: " + Decimal(total, places)
	}
	return out, err
}

func times(g *gas, e *Env, s string, set map[string]string, add string) (string, error) {
	from, err := zone(set["from"], e.Now.Location())
	if err != nil {
		return "", err
	}
	to, err := zone(set["to"], from)
	if err != nil {
		return "", err
	}
	return eachLine(g, s, func(l string) (string, bool, error) {
		if l = strings.TrimSpace(l); l == "" {
			return l, true, nil
		}
		t, err := when(l, from, e.Now)
		if err != nil {
			return "", false, err
		}
		if t, err = Shift(t, add); err != nil {
			return "", false, err
		}
		return Format(t.In(to), set["format"]), true, nil
	})
}

// house writes names and terms as the team wants them. Only whole words count.
func house(g *gas, s string, terms [][2]string) string {
	type term struct {
		find []rune
		with string
	}
	by := map[rune][]term{}
	add := func(find, with string) {
		if f := []rune(strings.TrimSpace(find)); len(f) > 0 {
			by[fold(f[0])] = append(by[fold(f[0])], term{f, with})
		}
	}
	for _, t := range terms {
		add(t[0], t[1])
	}
	for _, t := range terms { // a name such as Wi-Fi is also put right when only its capitals are wrong
		if strings.ToLower(t[1]) != t[1] {
			add(t[1], t[1])
		}
	}
	part := func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) || r == '_' }
	b, last, prev := buf{g: g}, 0, ' '
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		best, with := 0, ""
		if !part(prev) || !part(r) {
			for _, t := range by[fold(r)] {
				g.tick()
				n := startsWith(s[i:], t.find, true)
				if n <= best {
					continue
				}
				after, _ := utf8.DecodeRuneInString(s[i+n:])
				if i+n < len(s) && part(after) && part(t.find[len(t.find)-1]) {
					continue
				}
				best, with = n, t.with
			}
		}
		if best > 0 {
			b.add(s[last:i])
			if unicode.IsUpper(r) && strings.ToLower(with) == with {
				with = first(with) // the start of a sentence stays one
			}
			b.add(with)
			prev, _ = utf8.DecodeLastRuneInString(s[:i+best])
			i += best
			last = i
			continue
		}
		prev = r
		i += size
	}
	b.add(s[last:])
	return b.String()
}

// ask prepares a question. Choices, numbers and dates were checked and stand in the
// instruction itself. Everything that somebody can type freely goes along as material.
func ask(x context.Context, g *gas, e *Env, args []Arg, prompt []Node, s, voice string, t Tools) (string, error) {
	if t.Model == nil {
		return "", Problem("No language model is connected. A manager can add one under Settings. Commands without this step work now.")
	}
	q := Ask{Voice: voice}
	name := map[string]string{}
	give := func(key, label, text string) string {
		if n, ok := name[key]; ok {
			return n
		}
		n := label
		name[key] = "the material “" + n + "”"
		q.Material = append(q.Material, Material{n, text})
		return name[key]
	}
	free := func(k string) bool {
		return slices.ContainsFunc(args, func(a Arg) bool { return a.Name == k && a.Type == "text" })
	}
	v, err := e.fill(g, prompt, s, func(n Node, v string) (string, error) {
		switch n.Name {
		case "selection", "text":
			val := e.Selection
			key, label := "selection", "original text"
			if n.Name == "text" || s == e.Selection {
				val, key, label = s, "text", "text"
			}
			return give(key, label, val), nil
		case "clipboard":
			return give("clipboard", "second text", e.Clipboard), nil
		case "name":
			return give("name", "name of the person", v), nil
		case "argument":
			if k := strings.TrimSpace(n.Attr["name"]); free(k) {
				return give("arg "+k, k, v), nil
			}
		}
		return v, nil
	})
	if err != nil {
		return "", err
	}
	if !Uses(prompt, "selection", "text") && strings.TrimSpace(s) != "" {
		give("text", "text", s)
	}
	q.Instruction = v
	total := 0
	for _, m := range q.Material {
		total += len(m.Text)
	}
	if total > 60_000 {
		return "", Problem("The text is too long for the language model. The limit here is 60,000 characters.")
	}
	a, err := t.Model(x, q)
	if err != nil {
		return "", err
	}
	a = strings.TrimSpace(a)
	if !utf8.ValidString(a) {
		a = strings.ToValidUTF8(a, "�")
	}
	if strings.HasPrefix(a, "```") && strings.HasSuffix(a, "```") && strings.Count(a, "```") == 2 && !strings.Contains(s, "```") {
		if _, in, ok := strings.Cut(a, "\n"); ok {
			a = strings.TrimSpace(strings.TrimSuffix(in, "```"))
		}
	}
	if a == "" {
		return "", Problem("The model gave an empty answer. Your text is unchanged.")
	}
	b := buf{g: newGas()}
	b.add(a)
	return b.String(), nil
}
