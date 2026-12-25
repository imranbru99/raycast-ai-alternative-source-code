package recipe

import (
	"math"
	"math/big"
	"strings"
	"unicode"
	"unicode/utf8"
)

// The calculator works with exact fractions, so 0.1 + 0.2 is 0.3. Numbers and depth are
// limited: nobody can keep the server busy with 9^9^9^9.
const maxBits = 4096

type calc struct {
	s     string
	i     int
	depth int
}

type num struct {
	*big.Rat
	pct bool
}

// Calc works out one expression with + - * / ^ %, brackets and a few functions.
func Calc(s string) (r *big.Rat, err error) {
	defer rescue(&err)
	if len(s) > 2000 {
		return nil, Problem("A calculation can have up to 2,000 characters.")
	}
	c := &calc{s: strings.NewReplacer("×", "*", "·", "*", "÷", "/", "−", "-", "–", "-", "**", "^").Replace(s)}
	v := c.sum()
	c.space()
	if c.i < len(c.s) {
		c.fail()
	}
	return v.Rat, nil
}

func (c *calc) fail() {
	rest := c.s[min(c.i, len(c.s)):]
	r, _ := utf8.DecodeRuneInString(rest)
	switch {
	case rest == "":
		panic(stop("The calculation is not finished."))
	case r == ',':
		panic(stop("Write numbers like 1200.50, without a comma."))
	}
	panic(stop("I cannot calculate at “" + clip(rest, 20) + "”."))
}

func (c *calc) space() {
	for c.i < len(c.s) && (c.s[c.i] == ' ' || c.s[c.i] == '\t') {
		c.i++
	}
}

func (c *calc) take(ch byte) bool {
	c.space()
	if c.i < len(c.s) && c.s[c.i] == ch {
		c.i++
		return true
	}
	return false
}

func size(r *big.Rat) *big.Rat {
	if r.Num().BitLen() > maxBits || r.Denom().BitLen() > maxBits {
		panic(stop("The numbers in this calculation become too long."))
	}
	return r
}

func (c *calc) sum() num {
	if c.depth++; c.depth > 100 {
		panic(stop("There are too many brackets inside each other."))
	}
	defer func() { c.depth-- }()
	v := c.product()
	for {
		add := c.take('+')
		if !add && !c.take('-') {
			return v
		}
		w := c.product()
		if w.pct && !v.pct { // 200 + 19% means 19% of 200
			w.Rat = new(big.Rat).Mul(v.Rat, w.Rat)
		}
		if add {
			v = num{size(new(big.Rat).Add(v.Rat, w.Rat)), v.pct && w.pct}
		} else {
			v = num{size(new(big.Rat).Sub(v.Rat, w.Rat)), v.pct && w.pct}
		}
	}
}

func (c *calc) product() num {
	v := c.sign()
	for {
		switch {
		case c.take('*'):
			v = num{size(new(big.Rat).Mul(v.Rat, c.sign().Rat)), false}
		case c.take('/'):
			w := c.sign()
			if w.Sign() == 0 {
				panic(stop("Dividing by zero has no result."))
			}
			v = num{size(new(big.Rat).Quo(v.Rat, w.Rat)), false}
		default:
			return v
		}
	}
}

func (c *calc) sign() num {
	neg := false
	for {
		if c.take('-') {
			neg = !neg
		} else if !c.take('+') {
			break
		}
	}
	v := c.power()
	if neg {
		v.Rat = new(big.Rat).Neg(v.Rat)
	}
	return v
}

func (c *calc) power() num {
	if c.depth++; c.depth > 100 {
		panic(stop("There are too many brackets inside each other."))
	}
	defer func() { c.depth-- }()
	v := c.atom()
	if c.take('^') {
		w := c.sign()
		v = num{pow(v.Rat, w.Rat), false}
	}
	for c.take('%') {
		v = num{new(big.Rat).Quo(v.Rat, big.NewRat(100, 1)), true}
	}
	return v
}

func pow(a, e *big.Rat) *big.Rat {
	if !e.IsInt() {
		x, _ := a.Float64()
		y, _ := e.Float64()
		return float(math.Pow(x, y))
	}
	if !e.Num().IsInt64() || e.Num().Int64() > maxBits || e.Num().Int64() < -maxBits {
		if a.IsInt() && a.Num().IsInt64() && a.Num().Int64() >= 0 && a.Num().Int64() <= 1 && e.Sign() > 0 {
			return a
		}
		panic(stop("The numbers in this calculation become too long."))
	}
	n := e.Num().Int64()
	if n < 0 {
		if a.Sign() == 0 {
			panic(stop("Dividing by zero has no result."))
		}
		a, n = new(big.Rat).Inv(a), -n
	}
	if int64(max(a.Num().BitLen(), a.Denom().BitLen())-1)*n > maxBits {
		panic(stop("The numbers in this calculation become too long."))
	}
	k := big.NewInt(n)
	return size(new(big.Rat).SetFrac(new(big.Int).Exp(a.Num(), k, nil), new(big.Int).Exp(a.Denom(), k, nil)))
}

func float(f float64) *big.Rat {
	r := new(big.Rat)
	if math.IsNaN(f) || math.IsInf(f, 0) || r.SetFloat64(f) == nil {
		panic(stop("This calculation has no result."))
	}
	return r
}

func (c *calc) atom() num {
	c.space()
	if c.take('(') {
		v := c.sum()
		if !c.take(')') {
			c.fail()
		}
		return num{v.Rat, false}
	}
	j := c.i
	for c.i < len(c.s) && (c.s[c.i] >= '0' && c.s[c.i] <= '9' || c.s[c.i] == '.') {
		c.i++
	}
	if c.i > j {
		t := c.s[j:c.i]
		r, ok := new(big.Rat).SetString(t)
		if !ok || len(t) > 200 || strings.Count(t, ".") > 1 || t == "." {
			c.i = j
			c.fail()
		}
		return num{r, false}
	}
	for c.i < len(c.s) && unicode.IsLetter(rune(c.s[c.i])) {
		c.i++
	}
	name := strings.ToLower(c.s[j:c.i])
	if name == "pi" {
		return num{float(math.Pi), false}
	}
	if name == "" || !c.take('(') {
		c.i = j
		c.fail()
	}
	args := []*big.Rat{c.sum().Rat}
	for c.take(',') {
		args = append(args, c.sum().Rat)
	}
	if !c.take(')') {
		c.fail()
	}
	v := args[0]
	switch name {
	case "min", "max", "sum", "avg":
		for _, a := range args[1:] {
			if name == "min" && a.Cmp(v) < 0 || name == "max" && a.Cmp(v) > 0 {
				v = a
			}
			if name == "sum" || name == "avg" {
				v = size(new(big.Rat).Add(v, a))
			}
		}
		if name == "avg" {
			v = new(big.Rat).Quo(v, big.NewRat(int64(len(args)), 1))
		}
		return num{v, false}
	case "round":
		if len(args) <= 2 {
			n := int64(0)
			if len(args) == 2 {
				if !args[1].IsInt() || !args[1].Num().IsInt64() || args[1].Num().Int64() < 0 || args[1].Num().Int64() > 20 {
					panic(stop("round takes 0 to 20 decimals."))
				}
				n = args[1].Num().Int64()
			}
			r, _ := new(big.Rat).SetString(v.FloatString(int(n)))
			return num{r, false}
		}
	case "abs":
		if len(args) == 1 {
			return num{new(big.Rat).Abs(v), false}
		}
	case "sqrt":
		if len(args) == 1 {
			if v.Sign() < 0 {
				panic(stop("A negative number has no square root here."))
			}
			a, b := new(big.Int).Sqrt(v.Num()), new(big.Int).Sqrt(v.Denom())
			if r := new(big.Rat).SetFrac(a, b); new(big.Rat).Mul(r, r).Cmp(v) == 0 {
				return num{r, false}
			}
			f, _ := v.Float64()
			return num{float(math.Sqrt(f)), false}
		}
	default:
		panic(stop("I do not know the function " + clip(name, 20) + ". Known: min, max, sum, avg, round, abs, sqrt."))
	}
	panic(stop("The function " + name + " has too many values."))
}

// Decimal writes a number with at most n places and without zeros at the end.
func Decimal(r *big.Rat, n int) string {
	s := r.FloatString(n)
	if strings.Contains(s, ".") {
		s = strings.TrimRight(strings.TrimRight(s, "0"), ".")
	}
	if s == "-0" {
		return "0"
	}
	return s
}
