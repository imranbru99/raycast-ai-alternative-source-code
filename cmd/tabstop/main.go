// Command tabstop runs the commands of a Tabstop shelf in a terminal.
package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"
	"unicode/utf8"
)

const usage = `tabstop runs the commands of your shelf on text.

  tabstop run NAME [--arg name=value] [--clip FILE] < text
  tabstop snippet NAME [--arg name=value]
  tabstop link NAME [--arg name=value]
  tabstop ask [--preset NAME] QUESTION
  tabstop list [--kind command|snippet|link] [WORD]
  tabstop show NAME
  tabstop login ADDRESS

NAME is the short name. team/NAME and mine/NAME choose a shelf.
Text comes from standard input, or from a file with --in FILE.

The address and the key come from TABSTOP_URL and TABSTOP_KEY, or from the file
that "tabstop login" writes. Only you may read that file.

Exit codes: 0 done, 1 the command did not work, 2 wrong use, 3 the key is not
accepted, 4 the server cannot be reached.
`

// failure carries the exit code.
type failure struct {
	code int
	text string
}

func (f failure) Error() string { return f.text }

func bad(code int, f string, a ...any) error { return failure{code, fmt.Sprintf(f, a...)} }

const most = 1_000_000

func main() {
	x, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	err := start(x, os.Args[1:], os.Stdin, os.Stdout, os.Stderr)
	interrupted := x.Err() != nil
	stop()
	if err == nil {
		return
	}
	// The reader of a pipe may stop early, as head does. That is no error.
	if errors.Is(err, syscall.EPIPE) || errors.Is(err, io.ErrClosedPipe) {
		return
	}
	if interrupted {
		os.Exit(130)
	}
	fmt.Fprintln(os.Stderr, "tabstop:", clean(err.Error()))
	var f failure
	if errors.As(err, &f) {
		os.Exit(f.code)
	}
	os.Exit(1)
}

// clean removes control characters, so that a server cannot write to the terminal with them.
func clean(s string) string {
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return r
		}
		if r < 32 || r >= 127 && r < 160 {
			return -1
		}
		return r
	}, s)
}

func terminal(f any) bool {
	o, ok := f.(*os.File)
	if !ok {
		return false
	}
	i, err := o.Stat()
	return err == nil && i.Mode()&fs.ModeCharDevice != 0 && o.Name() != os.DevNull
}

type options struct {
	words                  []string
	args                   map[string]string
	clip, in, preset, kind string
}

func read(as []string) (options, error) {
	o := options{args: map[string]string{}}
	for i := 0; i < len(as); i++ {
		a := as[i]
		if a == "--" {
			o.words = append(o.words, as[i+1:]...)
			break
		}
		if !strings.HasPrefix(a, "--") {
			o.words = append(o.words, a)
			continue
		}
		name, v, ok := strings.Cut(a, "=")
		if !ok {
			if i++; i >= len(as) {
				return o, bad(2, "%s needs a value", a)
			}
			v = as[i]
		}
		switch name {
		case "--arg":
			k, val, ok := strings.Cut(v, "=")
			if !ok || k == "" {
				return o, bad(2, "write --arg name=value")
			}
			o.args[k] = val
		case "--clip":
			o.clip = v
		case "--in":
			o.in = v
		case "--preset":
			o.preset = v
		case "--kind":
			o.kind = v
		default:
			return o, bad(2, "there is no option %s", name)
		}
	}
	return o, nil
}

func start(x context.Context, as []string, in io.Reader, out, info io.Writer) error {
	if len(as) == 0 || slices.Contains([]string{"help", "-h", "--help"}, as[0]) {
		_, err := io.WriteString(out, usage)
		return err
	}
	verb := as[0]
	o, err := read(as[1:])
	if err != nil {
		return err
	}
	want := func(n int, what string) error {
		if len(o.words) != n {
			return bad(2, "write: tabstop %s %s", verb, what)
		}
		return nil
	}
	if verb == "login" {
		if err := want(1, "ADDRESS"); err != nil {
			return err
		}
		return login(x, o.words[0], in, info)
	}
	if !slices.Contains([]string{"run", "snippet", "link", "ask", "list", "show"}, verb) {
		return bad(2, "there is no command %q. See: tabstop help", verb)
	}
	c, err := connect()
	if err != nil {
		return err
	}
	switch verb {
	case "run", "snippet", "link":
		if err := want(1, "NAME"); err != nil {
			return err
		}
		// Everything is read before the request starts, so a slow pipe holds no connection.
		text, err := input(o.in, in)
		if err != nil {
			return err
		}
		clip := ""
		if o.clip != "" {
			if clip, err = input(o.clip, nil); err != nil {
				return err
			}
		}
		r := struct{ Kind, Output, Host string }{}
		// One line break at the end belongs to the file, not to the text.
		body, ended := strings.CutSuffix(text, "\n")
		if err := c.call(x, "POST", "/api/v1/run/"+path(o.words[0]), map[string]any{"text": body, "clipboard": clip, "args": o.args}, &r); err != nil {
			return err
		}
		if verb == "snippet" && r.Kind != "snippet" || verb == "link" && r.Kind != "link" {
			return bad(2, "%s is a %s. Use: tabstop run %s", o.words[0], r.Kind, o.words[0])
		}
		if ended || r.Kind == "link" || terminal(out) {
			r.Output += "\n"
		}
		return write(out, r.Output)
	case "ask":
		q := strings.Join(o.words, " ")
		if q == "" {
			if q, err = input(o.in, in); err != nil {
				return err
			}
		}
		r := struct{ Output string }{}
		if err := c.call(x, "POST", "/api/v1/ask", map[string]any{"text": q, "preset": o.preset}, &r); err != nil {
			return err
		}
		return write(out, r.Output+"\n")
	case "show":
		if err := want(1, "NAME"); err != nil {
			return err
		}
		var r json.RawMessage
		if err := c.call(x, "GET", "/api/v1/items/"+path(o.words[0]), nil, &r); err != nil {
			return err
		}
		var b bytes.Buffer
		if err := json.Indent(&b, r, "", "  "); err != nil {
			return bad(1, "the server sent something that is not JSON")
		}
		return write(out, b.String()+"\n")
	}
	r := struct {
		Items []struct{ Kind, Slug, Name, Shelf string }
	}{}
	if err := c.call(x, "GET", "/api/v1/items?"+url.Values{"kind": {o.kind}, "q": {strings.Join(o.words, " ")}}.Encode(), nil, &r); err != nil {
		return err
	}
	w := bufio.NewWriter(out)
	for _, i := range r.Items {
		fmt.Fprintf(w, "%-8s %-5s %-28s %s\n", clean(i.Kind), clean(i.Shelf), clean(i.Slug), clean(i.Name))
	}
	return w.Flush()
}

// write sends the result. In a terminal, control characters stay out.
func write(w io.Writer, s string) error {
	if terminal(w) {
		s = clean(s)
	}
	_, err := io.WriteString(w, s)
	return err
}

func path(name string) string {
	ps := strings.Split(name, "/")
	for i := range ps {
		ps[i] = url.PathEscape(ps[i])
	}
	return strings.Join(ps, "/")
}

func input(file string, in io.Reader) (string, error) {
	if file != "" && file != "-" {
		f, err := os.Open(file)
		if err != nil {
			return "", bad(2, "%s cannot be read", file)
		}
		defer func() { _ = f.Close() }()
		in = f
	} else if in == nil || terminal(in) {
		return "", nil // nobody pipes anything in, and some commands need no text
	}
	b, err := io.ReadAll(io.LimitReader(in, most+2))
	if err != nil {
		return "", bad(2, "the text could not be read")
	}
	if len(b) > most+1 {
		return "", bad(2, "the text is larger than 1 MB")
	}
	if !utf8.Valid(b) {
		return "", bad(2, "the text is not valid UTF-8")
	}
	return strings.ReplaceAll(string(b), "\r\n", "\n"), nil
}

type client struct{ base, key string }

func file() (string, error) {
	if f := os.Getenv("TABSTOP_CONFIG"); f != "" {
		return f, nil
	}
	d, err := os.UserConfigDir()
	if err != nil {
		return "", bad(2, "there is no folder for settings. Set TABSTOP_URL and TABSTOP_KEY")
	}
	return filepath.Join(d, "tabstop", "config"), nil
}

func connect() (*client, error) {
	c := &client{os.Getenv("TABSTOP_URL"), os.Getenv("TABSTOP_KEY")}
	if c.base == "" || c.key == "" {
		if c.base != "" || c.key != "" {
			return nil, bad(2, "set both TABSTOP_URL and TABSTOP_KEY. A key is only sent to the address that it was given for")
		}
		name, err := file()
		if err != nil {
			return nil, err
		}
		f, err := os.Open(name)
		if err != nil {
			return nil, bad(2, "not connected. Use: tabstop login ADDRESS, or set TABSTOP_URL and TABSTOP_KEY")
		}
		defer func() { _ = f.Close() }()
		i, err := f.Stat()
		if err != nil || !i.Mode().IsRegular() {
			return nil, bad(2, "%s is not a file", name)
		}
		if runtime.GOOS != "windows" && i.Mode().Perm()&0o077 != 0 {
			return nil, bad(2, "other people on this computer can read %s. Use: chmod 600 on it", name)
		}
		b, err := io.ReadAll(io.LimitReader(f, 10_000))
		if err != nil {
			return nil, bad(2, "%s cannot be read", name)
		}
		for l := range strings.SplitSeq(string(b), "\n") {
			k, v, _ := strings.Cut(l, "=")
			switch strings.TrimSpace(k) {
			case "url":
				c.base = strings.TrimSpace(v)
			case "key":
				c.key = strings.TrimSpace(v)
			}
		}
	}
	base, err := address(c.base)
	if err != nil {
		return nil, err
	}
	if c.base = base; c.key == "" || strings.ContainsFunc(c.key, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return nil, bad(3, "the key is empty or has characters that no key has")
	}
	return c, nil
}

// address refuses to send a key over a connection that others can read.
func address(s string) (string, error) {
	u, err := url.Parse(strings.TrimSpace(s))
	if err != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || u.Scheme != "https" && u.Scheme != "http" {
		return "", bad(2, "the address must look like https://tabstop.example.com")
	}
	if u.Scheme == "http" && os.Getenv("TABSTOP_ALLOW_HTTP") != "1" {
		ip := net.ParseIP(u.Hostname())
		if u.Hostname() != "localhost" && (ip == nil || !ip.IsLoopback()) {
			return "", bad(2, "http would show your key to others on the network. Use https, or set TABSTOP_ALLOW_HTTP=1 if you are sure")
		}
	}
	return strings.TrimRight(u.String(), "/"), nil
}

func (c *client) call(x context.Context, method, path string, send, into any) error {
	x, cancel := context.WithTimeout(x, 4*time.Minute)
	defer cancel()
	var b []byte
	if send != nil {
		var err error
		if b, err = json.Marshal(send); err != nil {
			return err
		}
	}
	r, err := http.NewRequestWithContext(x, method, c.base+path, bytes.NewReader(b))
	if err != nil {
		return bad(2, "the name has characters that are not possible")
	}
	r.Header.Set("Authorization", "Bearer "+c.key)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("User-Agent", "tabstop")
	h := &http.Client{
		Transport:     &http.Transport{Proxy: http.ProxyFromEnvironment, DialContext: (&net.Dialer{Timeout: 10 * time.Second}).DialContext, TLSHandshakeTimeout: 10 * time.Second},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }, // the key goes to one address only
	}
	a, err := h.Do(r)
	if err != nil {
		if errors.Is(x.Err(), context.Canceled) {
			return x.Err()
		}
		var ue *url.Error
		if errors.As(err, &ue) {
			err = ue.Err
		}
		return bad(4, "%s cannot be reached: %v", c.base, err)
	}
	defer func() { _ = a.Body.Close() }()
	got, err := io.ReadAll(io.LimitReader(a.Body, 40<<20))
	if err != nil {
		return bad(4, "the connection to %s broke off", c.base)
	}
	if a.StatusCode/100 == 3 {
		return bad(4, "%s sends you to another address. Use that one directly", c.base)
	}
	isJSON := strings.HasPrefix(a.Header.Get("Content-Type"), "application/json")
	if a.StatusCode != 200 {
		p := struct{ Error string }{}
		if !isJSON || json.Unmarshal(got, &p) != nil || p.Error == "" {
			p.Error = "the server answered " + a.Status
		}
		switch a.StatusCode {
		case 401, 403:
			return bad(3, "%s", p.Error)
		case 502, 503, 504:
			return bad(4, "%s", p.Error)
		}
		return bad(1, "%s", p.Error)
	}
	if !isJSON || json.Unmarshal(got, into) != nil {
		return bad(4, "%s does not answer like Tabstop. Check the address", c.base)
	}
	return nil
}

func login(x context.Context, to string, in io.Reader, info io.Writer) error {
	base, err := address(to)
	if err != nil {
		return err
	}
	fmt.Fprintf(info, "Make a key at %s/app/client and paste it here. It stays visible while you type.\nKey: ", base)
	l, err := bufio.NewReader(io.LimitReader(in, 1000)).ReadString('\n')
	if err != nil && err != io.EOF {
		return bad(2, "the key could not be read")
	}
	key := strings.TrimSpace(l)
	if key == "" || strings.ContainsFunc(key, func(r rune) bool { return r <= ' ' || r > '~' }) {
		return bad(3, "that is not a key")
	}
	me := struct{ Name, Workspace string }{}
	if err := (&client{base, key}).call(x, "GET", "/api/v1/me", nil, &me); err != nil {
		return err
	}
	name, err := file()
	if err != nil {
		return err
	}
	if err := store(name, "url="+base+"\nkey="+key+"\n"); err != nil {
		return bad(1, "%s cannot be written", name)
	}
	fmt.Fprintf(info, "Hello %s. You are connected to %s.\n", clean(me.Name), clean(me.Workspace))
	return nil
}

// store writes a new file with narrow rights and moves it into place. The key is never in
// a file that others can read, also when an older file was open to them.
func store(name, text string) error {
	if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(name), ".config-*") // made with 0600
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(f.Name()) }()
	if _, err = f.WriteString(text); err == nil {
		err = f.Sync()
	}
	if e := f.Close(); err == nil {
		err = e
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), name)
}
