package recipe

import (
	"strings"
	"unicode"
)

// Piece is a part of a comparison. Kind is " " for the same, "-" for gone and "+" for new.
type Piece struct {
	Kind string `json:"k"`
	Text string `json:"t"`
}

// Lines compares two texts line by line.
func Lines(a, b string) []Piece {
	return compare(strings.SplitAfter(a, "\n"), strings.SplitAfter(b, "\n"))
}

// Words compares two texts word by word. ok is false when they are too long for that.
func Words(a, b string) (ps []Piece, ok bool) {
	x, y := tokens(a), tokens(b)
	if x == nil || y == nil {
		return nil, false
	}
	return compare(x, y), true
}

func tokens(s string) []string {
	if len(s) > 40_000 {
		return nil
	}
	out, start, last := []string{}, 0, -1
	for i, r := range s {
		k := 0
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r):
			k = 1
		case unicode.IsSpace(r):
			k = 2
		default:
			k = 3
		}
		if i > start && (k != last || k == 3 || r == '\n') {
			out = append(out, s[start:i])
			start = i
		}
		last = k
	}
	if start < len(s) {
		out = append(out, s[start:])
	}
	return out
}

func compare(a, b []string) []Piece {
	out := []Piece{}
	add := func(k string, ts ...string) {
		if len(ts) == 0 {
			return
		}
		t := strings.Join(ts, "")
		if t == "" {
			return
		}
		if n := len(out); n > 0 && out[n-1].Kind == k {
			out[n-1].Text += t
			return
		}
		out = append(out, Piece{k, t})
	}
	i := 0
	for i < len(a) && i < len(b) && a[i] == b[i] {
		i++
	}
	add(" ", a[:i]...)
	x, y := a[i:], b[i:]
	j := 0
	for j < len(x) && j < len(y) && x[len(x)-1-j] == y[len(y)-1-j] {
		j++
	}
	tail := x[len(x)-j:]
	x, y = x[:len(x)-j], y[:len(y)-j]
	if len(x)*len(y) > 4_000_000 { // too different to look closer
		add("-", x...)
		add("+", y...)
		add(" ", tail...)
		return out
	}
	n, m := len(x), len(y)
	l := make([]int32, (n+1)*(m+1))
	for p := n - 1; p >= 0; p-- {
		for q := m - 1; q >= 0; q-- {
			if x[p] == y[q] {
				l[p*(m+1)+q] = l[(p+1)*(m+1)+q+1] + 1
			} else {
				l[p*(m+1)+q] = max(l[(p+1)*(m+1)+q], l[p*(m+1)+q+1])
			}
		}
	}
	p, q := 0, 0
	for p < n && q < m {
		switch {
		case x[p] == y[q]:
			add(" ", x[p])
			p, q = p+1, q+1
		case l[(p+1)*(m+1)+q] >= l[p*(m+1)+q+1]:
			add("-", x[p])
			p++
		default:
			add("+", y[q])
			q++
		}
	}
	add("-", x[p:]...)
	add("+", y[q:]...)
	add(" ", tail...)
	return out
}
