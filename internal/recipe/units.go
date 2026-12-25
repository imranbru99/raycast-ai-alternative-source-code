package recipe

import (
	"math/big"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

type unit struct {
	key, label, kind, system string
	factor                   string // to the base unit of its kind, exact
	names                    []string
}

var units = []unit{
	{"km", "Kilometres", "length", "metric", "1000", []string{"km", "kilometre", "kilometres", "kilometer", "kilometers"}},
	{"m", "Metres", "length", "metric", "1", []string{"m", "metre", "metres", "meter", "meters"}},
	{"cm", "Centimetres", "length", "metric", "0.01", []string{"cm", "centimetre", "centimetres", "centimeter", "centimeters"}},
	{"mm", "Millimetres", "length", "metric", "0.001", []string{"mm", "millimetre", "millimetres", "millimeter", "millimeters"}},
	{"mi", "Miles", "length", "imperial", "1609.344", []string{"mi", "mile", "miles"}},
	{"yd", "Yards", "length", "imperial", "0.9144", []string{"yd", "yard", "yards"}},
	{"ft", "Feet", "length", "imperial", "0.3048", []string{"ft", "foot", "feet"}},
	{"inch", "Inches", "length", "imperial", "0.0254", []string{"inch", "inches"}},
	{"kg", "Kilograms", "mass", "metric", "1", []string{"kg", "kilogram", "kilograms", "kilo", "kilos"}},
	{"g", "Grams", "mass", "metric", "0.001", []string{"g", "gram", "grams"}},
	{"lb", "Pounds", "mass", "imperial", "0.45359237", []string{"lb", "lbs", "pound", "pounds"}},
	{"oz", "Ounces", "mass", "imperial", "0.028349523125", []string{"oz", "ounce", "ounces"}},
	{"l", "Litres", "volume", "metric", "1", []string{"l", "litre", "litres", "liter", "liters"}},
	{"ml", "Millilitres", "volume", "metric", "0.001", []string{"ml", "millilitre", "millilitres", "milliliter", "milliliters"}},
	{"gal", "US gallons", "volume", "imperial", "3.785411784", []string{"gal", "gallon", "gallons"}},
	{"cup", "US cups", "volume", "imperial", "0.2365882365", []string{"cup", "cups"}},
	{"floz", "US fluid ounces", "volume", "imperial", "0.0295735295625", []string{"fl oz", "fluid ounce", "fluid ounces"}},
	{"kmh", "Kilometres per hour", "speed", "metric", "1", []string{"km/h", "kph"}},
	{"mph", "Miles per hour", "speed", "imperial", "1.609344", []string{"mph"}},
	{"m2", "Square metres", "area", "metric", "1", []string{"m²", "m2", "sqm", "square metres", "square meters"}},
	{"ft2", "Square feet", "area", "imperial", "0.09290304", []string{"ft²", "ft2", "sq ft", "square feet"}},
	{"c", "Celsius", "heat", "metric", "", []string{"°c", "degrees celsius"}},
	{"f", "Fahrenheit", "heat", "imperial", "", []string{"°f", "degrees fahrenheit"}},
}

func unitChoices() []string {
	out := []string{}
	for _, u := range units {
		out = append(out, u.key, u.label)
	}
	return out
}

func (u unit) sign() string {
	switch u.key {
	case "c", "f":
		return strings.ToUpper(u.names[0])
	case "l":
		return "L"
	}
	return u.names[0]
}

// the partner in the other system, chosen so that amounts stay easy to read
var partner = map[string]string{"km": "mi", "m": "ft", "cm": "inch", "mm": "inch", "mi": "km", "yd": "m", "ft": "m", "inch": "cm", "kg": "lb", "g": "oz", "lb": "kg", "oz": "g", "l": "gal", "ml": "floz", "gal": "l", "cup": "ml", "floz": "ml", "kmh": "mph", "mph": "kmh", "m2": "ft2", "ft2": "m2", "c": "f", "f": "c"}

type unitName struct {
	name string
	of   *unit
}

// unitNames has the longest names first, so that "kg" is not read as "k".
var unitNames = func() []unitName {
	ns := []unitName{}
	for i := range units {
		for _, n := range units[i].names {
			ns = append(ns, unitName{n, &units[i]})
		}
	}
	slices.SortStableFunc(ns, func(a, b unitName) int { return len(b.name) - len(a.name) })
	return ns
}()

// amount reads an amount such as "-12.5 lb" at the start of s. The number and the unit end
// at the given places. n is how far the digits go when it is no amount.
func amount(s string) (number, end int, u *unit, n int) {
	digits := func(i int) int {
		for i < len(s) && s[i] >= '0' && s[i] <= '9' {
			i++
		}
		return i
	}
	i := 0
	if s[0] == '-' {
		i = 1
	}
	whole := digits(i)
	if whole == i || whole-i > 15 {
		return 0, 0, nil, max(whole, 1)
	}
	number = whole
	if number+1 < len(s) && s[number] == '.' {
		if f := digits(number + 1); f > number+1 && f-number <= 11 {
			number = f
		}
	}
	at := number
	if strings.HasPrefix(s[at:], " ") {
		at++
	} else if strings.HasPrefix(s[at:], "\u00a0") {
		at += 2
	}
	for _, x := range unitNames {
		if e := at + len(x.name); e <= len(s) && strings.EqualFold(s[at:e], x.name) {
			r, _ := utf8.DecodeRuneInString(s[e:])
			if e == len(s) || !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '²' {
				return number, e, x.of, number
			}
		}
	}
	return 0, 0, nil, number
}

func unitOf(match func(unit) bool) *unit {
	for i := range units {
		if match(units[i]) {
			return &units[i]
		}
	}
	return nil
}

func convertUnits(g *gas, s, to string, places int) (string, error) {
	hit, other := false, false
	out, err := eachLine(g, s, func(l string) (string, bool, error) {
		b, last, prev := buf{g: g}, 0, ' '
		for i := 0; i < len(l); {
			r, size := utf8.DecodeRuneInString(l[i:])
			if !(r >= '0' && r <= '9' || r == '-') || prev == '.' || prev == ',' || unicode.IsLetter(prev) || unicode.IsDigit(prev) {
				prev, i = r, i+size
				continue
			}
			g.tick()
			number, end, from, n := amount(l[i:])
			if from == nil {
				prev, _ = utf8.DecodeLastRuneInString(l[:i+n])
				i += n
				continue
			}
			key := to
			if to == "metric" || to == "imperial" {
				if key = ""; from.system != to {
					key = partner[from.key]
				}
			}
			into := unitOf(func(u unit) bool { return u.key == key })
			if into == nil || into.kind != from.kind || into.key == from.key {
				other = other || into != nil && into.kind != from.kind
				hit = hit || into == nil || into.key == from.key
				prev, _ = utf8.DecodeLastRuneInString(l[:i+end])
				i += end
				continue
			}
			hit = true
			v, _ := new(big.Rat).SetString(l[i : i+number])
			switch {
			case from.key == "c":
				v = v.Add(v.Mul(v, big.NewRat(9, 5)), big.NewRat(32, 1))
			case from.key == "f":
				v = v.Mul(v.Sub(v, big.NewRat(32, 1)), big.NewRat(5, 9))
			default:
				a, _ := new(big.Rat).SetString(from.factor)
				c, _ := new(big.Rat).SetString(into.factor)
				v = v.Quo(v.Mul(v, a), c)
			}
			b.add(l[last:i])
			b.add(Decimal(v, places) + " " + into.sign())
			prev, _ = utf8.DecodeLastRuneInString(l[:i+end])
			i += end
			last = i
		}
		b.add(l[last:])
		return b.String(), true, nil
	})
	if err == nil && !hit {
		if other {
			return "", Problem("The amounts in this text cannot be changed to that unit.")
		}
		return "", Problem("I found no amounts such as 12 lb or 30 °C in this text.")
	}
	return out, err
}
