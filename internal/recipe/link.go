package recipe

import (
	"net/url"
	"strconv"
	"strings"
	"unicode"
)

// Link is a web address with placeholders. The program that opens it and the host are fixed:
// placeholders may only stand behind them.
type Link struct {
	Nodes []Node
	Host  string // empty for mailto
	head  string // scheme and host as written
}

// ParseLink reads an address and refuses everything that could lead somewhere unexpected.
func ParseLink(s string) (*Link, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, Problem("Write an address.")
	}
	ns, err := Parse(s)
	if err != nil {
		return nil, err
	}
	for _, n := range ns {
		if n.Name == "cursor" {
			return nil, Problem("{cursor} has no meaning in an address.")
		}
		if strings.IndexFunc(n.Lit, func(r rune) bool {
			return r <= ' ' || r == 0x7f || r == '\\' || unicode.IsSpace(r) || unicode.Is(unicode.C, r)
		}) >= 0 {
			return nil, Problem("An address cannot contain spaces, line breaks, backslashes or invisible characters.")
		}
	}
	lead := ns[0].Lit
	scheme, rest, ok := strings.Cut(lead, ":")
	scheme = strings.ToLower(scheme)
	if !ok || scheme != "http" && scheme != "https" && scheme != "mailto" {
		return nil, Problem("An address starts with https://, http:// or mailto: written out in full.")
	}
	if scheme == "mailto" {
		return &Link{Nodes: ns, head: "mailto:"}, nil
	}
	if !strings.HasPrefix(rest, "//") {
		return nil, Problem("Two slashes belong behind " + scheme + ":")
	}
	rest = rest[2:]
	end := strings.IndexAny(rest, "/?#")
	if end < 0 {
		if len(ns) > 1 {
			return nil, Problem("The host must be written out and end with a slash. A placeholder may only stand behind it.")
		}
		end = len(rest)
	}
	host := rest[:end]
	if strings.Contains(host, "@") {
		return nil, Problem("A name in front of the host hides where an address leads. Remove the part before @.")
	}
	for _, r := range host {
		if r > 126 {
			return nil, Problem("Write a host with letters outside of a to z in its xn-- form, so that nobody mistakes it for another one.")
		}
	}
	u, err := url.Parse(scheme + "://" + host + "/")
	if err == nil && u.Port() != "" {
		if n, e := strconv.Atoi(u.Port()); e != nil || n < 1 || n > 65535 {
			u.Host = ""
		}
	}
	if err != nil || u.Hostname() == "" || strings.ContainsAny(host, "%,;!$&'()*+=<>\"`{}|^") {
		return nil, Problem("The host in this address is not valid.")
	}
	return &Link{Nodes: ns, Host: strings.ToLower(u.Host), head: scheme + "://" + host}, nil
}

// Build fills an address. Each value is encoded for its place, so it cannot add another
// part, another parameter or another host.
func (l *Link) Build(e Env) (out string, err error) {
	defer rescue(&err)
	b := buf{g: newGas()}
	for _, n := range l.Nodes {
		if n.Name == "" {
			b.add(n.Lit)
			continue
		}
		v := e.value(n, e.Selection)
		if len(n.Mods) == 0 || n.Mods[len(n.Mods)-1] != "url" {
			v = escapeURL(v)
		}
		b.add(v)
	}
	out = b.String()
	if len(out) > 8000 {
		return "", Problem("The address became longer than 8,000 characters. Use a shorter text.")
	}
	if l.Host == "" {
		if u, err := url.Parse(out); err != nil || u.Scheme != "mailto" {
			return "", Problem("This does not make a valid address.")
		}
		return out, nil
	}
	path := strings.TrimPrefix(out, l.head)
	if i := strings.IndexAny(path, "?#"); i >= 0 {
		path = path[:i]
	}
	tmpl := ""
	for _, n := range l.Nodes {
		tmpl += n.Lit
		if n.Name != "" {
			tmpl += "\x00"
		}
	}
	tmpl = strings.TrimPrefix(tmpl, l.head)
	if i := strings.IndexAny(tmpl, "?#"); i >= 0 {
		tmpl = tmpl[:i]
	}
	parts := strings.Split(path, "/")
	for i, t := range strings.Split(tmpl, "/") {
		if strings.Contains(t, "\x00") && i < len(parts) && (parts[i] == "." || parts[i] == "..") {
			return "", Problem("A value of only dots would change the path of the address.")
		}
	}
	u, err := url.Parse(out)
	if err != nil || strings.ToLower(u.Host) != l.Host || u.User != nil {
		return "", Problem("This does not make a valid address.")
	}
	return out, nil
}
