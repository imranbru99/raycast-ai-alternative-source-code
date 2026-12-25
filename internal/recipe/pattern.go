package recipe

import (
	"regexp"
	"regexp/syntax"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

// gas stops a run that takes too long. The checks sit in every loop that depends on the text.
type gas struct {
	until time.Time
	n     int
}

type stop string

// RunTime is the time that all steps without a model may take together.
const RunTime = 3 * time.Second

func newGas() *gas { return &gas{until: time.Now().Add(RunTime)} }

func (g *gas) tick() {
	if g.n++; g.n&255 == 0 {
		g.now()
	}
}

func (g *gas) now() {
	if time.Now().After(g.until) {
		panic(stop("This takes too long. Use a shorter text or a simpler pattern."))
	}
}

// rescue turns a stopped run into an error.
func rescue(err *error) {
	switch v := recover().(type) {
	case nil:
	case stop:
		*err = Problem(v)
	default:
		panic(v)
	}
}

// buf collects a result and refuses to grow without end.
type buf struct {
	strings.Builder
	g *gas
}

func (b *buf) add(s string) {
	b.g.tick()
	if b.Len()+len(s) > MaxOut {
		panic(stop("The result became larger than 2 MB, so it was stopped."))
	}
	b.WriteString(s)
}

// pattern compiles an expression of the RE2 kind, which has no backtracking.
// Size and depth are limited, because the work grows with the size of the expression.
func pattern(s string, fold bool) (*regexp.Regexp, error) {
	if s == "" {
		return nil, Problem("Write what to look for.")
	}
	if len(s) > 300 {
		return nil, Problem("A pattern can have up to 300 characters.")
	}
	p := "(?m)"
	if fold {
		p = "(?mi)"
	}
	t, err := syntax.Parse(p+s, syntax.Perl)
	if err != nil {
		return nil, problem("The pattern is not valid: %s.", clip(strings.TrimPrefix(err.Error(), "error parsing regexp: "), 120))
	}
	pr, err := syntax.Compile(t.Simplify())
	if err != nil || len(pr.Inst) > 400 {
		return nil, Problem("The pattern is too large. Use fewer or smaller repetitions.")
	}
	re, err := regexp.Compile(p + s)
	if err != nil {
		return nil, Problem("The pattern is not valid.")
	}
	return re, nil
}

// expand writes a replacement: $0 is the match, $1 the first group, ${name} a named group
// and $$ the sign itself. A digit ends the number, so $1st works as people expect.
func expand(b *buf, re *regexp.Regexp, with, s string, ix []int) {
	group := func(n int) {
		if 2*n+1 < len(ix) && ix[2*n] >= 0 {
			b.add(s[ix[2*n]:ix[2*n+1]])
		}
	}
	for {
		before, after, ok := strings.Cut(with, "$")
		b.add(before)
		if !ok {
			return
		}
		name, rest, closed := strings.Cut(strings.TrimPrefix(after, "{"), "}")
		switch {
		case strings.HasPrefix(after, "$"):
			b.add("$")
			with = after[1:]
		case strings.HasPrefix(after, "{") && closed:
			n, err := strconv.Atoi(name)
			if err != nil {
				n = re.SubexpIndex(name)
			}
			if n >= 0 && n <= re.NumSubexp() {
				group(n)
			}
			with = rest
		case after != "" && after[0] >= '0' && after[0] <= '9':
			group(int(after[0] - '0'))
			with = after[1:]
		default:
			b.add("$")
			with = after
		}
	}
}

// replacePattern replaces each match. with may use $1, ${name} and $$.
//
// The standard library looks for all matches in one go, which can take quadratic time and
// cannot be stopped. The callback runs after every match, so the time is checked there.
func replacePattern(g *gas, s string, re *regexp.Regexp, with string) string {
	b := buf{g: g}
	plain := !strings.Contains(with, "$")
	var again *regexp.Regexp // the same expression, at the start of a small window
	if !plain && re.NumSubexp() > 0 {
		again = regexp.MustCompile(`\A(?s:.)(?:` + re.String() + `)`)
	}
	first := regexp.MustCompile(`\A(?:` + re.String() + `)`)
	last := 0
	_ = re.ReplaceAllStringFunc(s, func(m string) string {
		g.now()
		if m == "" {
			panic(stop("The pattern also matches places without any text. Use + instead of *, or the step for the start and end of each line."))
		}
		// where the match is: the callback gets a part of the same text
		at := last + offset(s[last:], m)
		b.add(s[last:at])
		last = at + len(m)
		switch {
		case plain:
			b.add(with)
		case again == nil:
			expand(&b, re, with, m, []int{0, len(m)})
		default:
			from, to, r := at, last, first
			if at > 0 {
				_, n := utf8.DecodeLastRuneInString(s[:at])
				from, r = at-n, again
			}
			if to < len(s) {
				_, n := utf8.DecodeRuneInString(s[to:])
				to += n
			}
			w := s[from:to]
			ix := r.FindStringSubmatchIndex(w)
			if ix == nil || ix[1] != last-from {
				ix = make([]int, 2*(re.NumSubexp()+1))
				for i := range ix {
					ix[i] = -1
				}
			}
			ix[0], ix[1] = at-from, last-from
			expand(&b, re, with, w, ix)
		}
		return ""
	})
	b.add(s[last:])
	return b.String()
}

// fold maps letters that differ only in case to the same letter, one by one, so that
// positions stay those of the original text.
func fold(r rune) rune {
	if r < utf8.RuneSelf {
		if 'A' <= r && r <= 'Z' {
			r += 'a' - 'A'
		}
		return r
	}
	low := r
	for x := unicode.SimpleFold(r); x != r; x = unicode.SimpleFold(x) {
		low = min(low, x)
	}
	if 'A' <= low && low <= 'Z' {
		low += 'a' - 'A'
	}
	return low
}

// startsWith returns how many bytes of s match all of find, or -1.
func startsWith(s string, find []rune, ignore bool) int {
	n := 0
	for _, f := range find {
		r, size := utf8.DecodeRuneInString(s[n:])
		if size == 0 || r != f && !(ignore && fold(r) == fold(f)) {
			return -1
		}
		n += size
	}
	return n
}

func contains(g *gas, s, find string, ignore bool) bool {
	if !ignore {
		return strings.Contains(s, find)
	}
	f := []rune(find)
	for i := range s {
		g.tick()
		if startsWith(s[i:], f, true) >= 0 {
			return true
		}
	}
	return find == ""
}

func replacePlain(g *gas, s, find, with string, ignore bool) string {
	b, f := buf{g: g}, []rune(find)
	last := 0
	for i := 0; i < len(s); {
		if !ignore {
			j := strings.Index(s[i:], find)
			if j < 0 {
				break
			}
			i += j
		}
		g.tick()
		if n := startsWith(s[i:], f, ignore); n > 0 {
			b.add(s[last:i])
			b.add(with)
			i += n
			last = i
			continue
		}
		_, size := utf8.DecodeRuneInString(s[i:])
		i += size
	}
	b.add(s[last:])
	return b.String()
}
