package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf16"
	"unicode/utf8"
)

// Exit codes: 0 the hub accepted the call, 1 it refused or couldn't be reached, 2 the command line was wrong.
const (
	exitOK     = 0
	exitRefuse = 1
	exitUsage  = 2
)

// AsWorker reports whether the client runs inside a worker the hub started.
func AsWorker() bool { return os.Getenv("IMGR_TOKEN") != "" && os.Getenv("IMGR_URL") != "" }

func visible(c Command, worker bool) bool {
	if worker {
		return c.Role != "owner"
	}
	return true
}

func usageLine(c Command) string {
	s := "imgr " + c.Name
	if c.IDParam {
		first, _, _ := strings.Cut(c.Positional, " ")
		s += " " + first
	}
	for _, f := range c.Flags {
		v := "--" + f.Name
		if !f.Bool {
			v += " " + f.Arg
		}
		if f.Required {
			s += " " + v
		} else {
			s += " [" + v + "]"
		}
	}
	if c.TextField != "" {
		s += " [--file PATH]"
	}
	pos := c.Positional
	if c.IDParam {
		_, pos, _ = strings.Cut(c.Positional, " ")
	}
	if pos != "" {
		s += " " + pos
	}
	return s
}

const textHelp = `The text can be given in one of three ways:
  from a file              %s --file PATH     (best for long text, or text with quotes or line breaks)
  on standard input        %s -
  as the argument          %s "short text"
`

// CommandHelp is one command's help text.
func CommandHelp(c Command) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n\nUsage: %s\n", c.Summary, usageLine(c))
	if len(c.Flags) > 0 || c.TextField != "" {
		b.WriteString("\nOptions:\n")
		for _, f := range c.Flags {
			arg := ""
			if !f.Bool {
				arg = " " + f.Arg
			}
			req := ""
			if f.Required {
				req = " (required)"
			}
			fmt.Fprintf(&b, "  --%s%s\n      %s%s\n", f.Name, arg, f.Desc, req)
		}
		if c.TextField != "" {
			b.WriteString("  --file PATH\n      read the text from this file (UTF-8)\n")
		}
	}
	if c.TextField != "" {
		lead := "imgr " + c.Name
		if c.IDParam {
			first, _, _ := strings.Cut(c.Positional, " ")
			lead += " " + first
		}
		for _, f := range c.Flags {
			if f.Required {
				lead += " --" + f.Name + " " + f.Arg
			}
		}
		b.WriteString("\n" + fmt.Sprintf(textHelp, lead, lead, lead))
	}
	if c.Notes != "" {
		b.WriteString("\n" + c.Notes + "\n")
	}
	return b.String()
}

// TopHelp is the list of commands.
func TopHelp(worker bool) string {
	var b strings.Builder
	b.WriteString("imgr: talk to the Intent Manager hub from a shell.\n\nUsage: imgr <command> [options]\n\nCommands:\n")
	for _, c := range Commands {
		if visible(c, worker) {
			fmt.Fprintf(&b, "  %-17s %s\n", c.Name, c.Summary)
		}
	}
	if !worker {
		fmt.Fprintf(&b, "  %-17s %s\n", "serve", "Run the hub (imgr serve --help for its options).")
	}
	b.WriteString("\nRun 'imgr <command> --help' for one command, or 'imgr help --all' for all of them.\n")
	b.WriteString("Results are printed as plain text. Exit code 0 means the hub accepted the call;\n" +
		"1 means it refused or couldn't be reached (the reason is printed); 2 means the command line was wrong.\n")
	if worker {
		b.WriteString("The hub address, token and your identity come from the environment\n" +
			"(IMGR_URL, IMGR_TOKEN, IMGR_WORKER); they are already set for you. imgr works from any directory.\n")
	} else {
		b.WriteString("The hub's address and the owner's token are read from hub.json in the hub's data folder\n" +
			"(" + DataDir() + "; IMGR_HOME overrides it).\n")
	}
	return b.String()
}

// AllHelp is the list of commands followed by every command's help. With worker set, it holds
// only what a worker may call: this is the goal packet's tool section.
func AllHelp(worker bool) string {
	var b strings.Builder
	b.WriteString(TopHelp(worker))
	for _, c := range Commands {
		if visible(c, worker) {
			b.WriteString("\n--- imgr " + c.Name + " ---\n" + CommandHelp(c))
		}
	}
	return b.String()
}

type usageError struct {
	c   *Command
	msg string
}

func (e usageError) Error() string { return e.msg }

func usage(c *Command, msg string) error { return usageError{c, msg} }

// Main runs the client and returns the exit code.
func Main(args []string) int {
	return run(args, os.Stdin, os.Stdout, os.Stderr)
}

func run(args []string, stdin io.Reader, stdout, stderr io.Writer) int {
	worker := AsWorker()
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" || args[0] == "help" {
		if len(args) > 1 && args[1] == "--all" {
			fmt.Fprint(stdout, AllHelp(worker))
			return exitOK
		}
		if len(args) > 1 && args[0] == "help" {
			args = []string{args[1], "--help"}
		} else {
			fmt.Fprint(stdout, TopHelp(worker))
			return exitOK
		}
	}
	c := Find(args[0])
	if c == nil || !visible(*c, worker) {
		fmt.Fprintln(stderr, "imgr: unknown command: "+args[0])
		fmt.Fprintln(stderr, "Run 'imgr --help' for the list of commands.")
		return exitUsage
	}
	req, err := build(*c, args[1:], stdin)
	if errors.Is(err, errHelp) {
		fmt.Fprint(stdout, CommandHelp(*c))
		return exitOK
	}
	if err != nil {
		fmt.Fprintln(stderr, "imgr: "+err.Error())
		fmt.Fprintln(stderr, "Usage: "+usageLine(*c)+"\nRun 'imgr "+c.Name+" --help' for details.")
		return exitUsage
	}
	conn, err := connect()
	if err != nil {
		fmt.Fprintln(stderr, "imgr: "+err.Error())
		return exitRefuse
	}
	out, err := conn.call(req)
	if err != nil {
		fmt.Fprintln(stderr, "imgr: "+err.Error())
		return exitRefuse
	}
	fmt.Fprintln(stdout, out)
	return exitOK
}

var errHelp = errors.New("help")

// Request is one REST call, built from a command line.
type Request struct {
	Method, Path string
	Body         map[string]any
}

func build(c Command, rest []string, stdin io.Reader) (Request, error) {
	vals := map[string]string{}
	bools := map[string]bool{}
	var pos []string
	file, haveFile := "", false
	for i := 0; i < len(rest); i++ {
		a := rest[i]
		if a == "--" {
			pos = append(pos, rest[i+1:]...)
			break
		}
		if a == "--help" || a == "-h" {
			return Request{}, errHelp
		}
		if !strings.HasPrefix(a, "--") || a == "-" {
			pos = append(pos, a)
			continue
		}
		name, val, hasVal := strings.Cut(a[2:], "=")
		if name == "file" && c.TextField != "" {
			if !hasVal {
				if i+1 >= len(rest) {
					return Request{}, usage(&c, "option --file needs a value")
				}
				i++
				val = rest[i]
			}
			file, haveFile = val, true
			continue
		}
		var f *Flag
		for j := range c.Flags {
			if c.Flags[j].Name == name {
				f = &c.Flags[j]
			}
		}
		if f == nil {
			return Request{}, usage(&c, "unknown option: --"+name)
		}
		if f.Bool {
			if hasVal {
				return Request{}, usage(&c, "option --"+name+" takes no value")
			}
			bools[name] = true
			continue
		}
		if !hasVal {
			if i+1 >= len(rest) {
				return Request{}, usage(&c, "option --"+name+" needs a value")
			}
			i++
			val = rest[i]
		}
		vals[name] = val
	}

	body := map[string]any{}
	path := c.Path
	if c.IDParam {
		if len(pos) == 0 {
			first, _, _ := strings.Cut(c.Positional, " ")
			return Request{}, usage(&c, "missing "+first)
		}
		path = strings.Replace(path, "{id}", pos[0], 1)
		pos = pos[1:]
	}
	for _, f := range c.Flags {
		key := f.JSONKey()
		switch {
		case f.Bool:
			if bools[f.Name] {
				body[key] = true
			}
		case vals[f.Name] != "" || hasKey(vals, f.Name):
			v := vals[f.Name]
			if _, dup := body[key]; dup {
				return Request{}, usage(&c, "give --"+f.Name+" or its alternative, not both")
			}
			switch {
			case f.FromFile:
				data, err := os.ReadFile(v)
				if err != nil {
					return Request{}, usage(&c, "cannot read --"+f.Name+": "+err.Error())
				}
				text, err := cleanText(data)
				if err != nil {
					return Request{}, usage(&c, "--"+f.Name+": "+err.Error())
				}
				body[key] = text
			case f.List:
				var list []string
				for _, p := range strings.Split(v, ",") {
					if p = strings.TrimSpace(p); p != "" {
						list = append(list, p)
					}
				}
				body[key] = list
			default:
				body[key] = v
			}
		case f.Required:
			return Request{}, usage(&c, "missing --"+f.Name)
		}
	}

	switch {
	case c.TextField != "":
		var text string
		var err error
		switch {
		case haveFile:
			if len(pos) > 0 {
				return Request{}, usage(&c, "give the text as an argument or with --file, not both")
			}
			data, rerr := os.ReadFile(file)
			if rerr != nil {
				return Request{}, usage(&c, "cannot read --file: "+rerr.Error())
			}
			if text, err = cleanText(data); err != nil {
				return Request{}, usage(&c, "--file: "+err.Error())
			}
		case len(pos) == 0 || (len(pos) == 1 && pos[0] == "-"):
			data, rerr := readStdin(stdin)
			if rerr != nil {
				return Request{}, usage(&c, rerr.Error())
			}
			if text, err = cleanText(data); err != nil {
				return Request{}, usage(&c, "standard input: "+err.Error())
			}
			if strings.TrimSpace(text) == "" {
				return Request{}, usage(&c, "no text given: standard input was empty; pass the text as an argument, with --file PATH, or on standard input")
			}
		default:
			text = strings.Join(pos, " ")
		}
		body[c.TextField] = text
	case c.ListField != "":
		if c.ListRequired && len(pos) == 0 {
			return Request{}, usage(&c, "missing "+c.Positional)
		}
		if pos == nil {
			pos = []string{}
		}
		body[c.ListField] = pos
	case c.OneField != "":
		if len(pos) != 1 {
			return Request{}, usage(&c, "expected exactly one "+c.Positional)
		}
		body[c.OneField] = pos[0]
	default:
		if len(pos) > 0 {
			return Request{}, usage(&c, "unexpected argument: "+pos[0])
		}
	}
	return Request{Method: c.Method, Path: path, Body: body}, nil
}

func hasKey(m map[string]string, k string) bool { _, ok := m[k]; return ok }

// stdinWait is how long the client waits for standard input before giving up.
var stdinWait = 15 * time.Second

func readStdin(r io.Reader) ([]byte, error) {
	if f, ok := r.(*os.File); ok {
		if st, err := f.Stat(); err == nil && st.Mode()&os.ModeCharDevice != 0 {
			return nil, errors.New("no text given: pass it as an argument, with --file PATH, or on standard input")
		}
	}
	type res struct {
		data []byte
		err  error
	}
	ch := make(chan res, 1)
	go func() {
		data, err := io.ReadAll(r)
		ch <- res{data, err}
	}()
	select {
	case got := <-ch:
		return got.data, got.err
	case <-time.After(stdinWait):
		return nil, errors.New("no text given: standard input never arrived; pass the text as an argument, with --file PATH, or on standard input")
	}
}

// cleanText turns file or standard-input bytes into text: it drops a byte-order mark, decodes
// UTF-16 that has one, normalizes line endings, drops the trailing line break a shell adds,
// and refuses bytes that aren't text.
func cleanText(data []byte) (string, error) {
	switch {
	case bytes.HasPrefix(data, []byte{0xEF, 0xBB, 0xBF}):
		data = data[3:]
	case bytes.HasPrefix(data, []byte{0xFF, 0xFE}), bytes.HasPrefix(data, []byte{0xFE, 0xFF}):
		le := data[0] == 0xFF
		data = data[2:]
		if len(data)%2 != 0 {
			return "", errors.New("UTF-16 text with an odd number of bytes")
		}
		u := make([]uint16, len(data)/2)
		for i := range u {
			if le {
				u[i] = uint16(data[2*i]) | uint16(data[2*i+1])<<8
			} else {
				u[i] = uint16(data[2*i])<<8 | uint16(data[2*i+1])
			}
		}
		data = []byte(string(utf16.Decode(u)))
	}
	if !utf8.Valid(data) {
		return "", errors.New("not valid UTF-8 text")
	}
	if bytes.IndexByte(data, 0) >= 0 {
		return "", errors.New("contains a NUL byte; is it text?")
	}
	s := strings.ReplaceAll(string(data), "\r\n", "\n")
	return strings.TrimRight(s, "\r\n"), nil
}

// DataDir is where the hub keeps its state and hub.json.
func DataDir() string {
	if d := os.Getenv("IMGR_HOME"); d != "" {
		return d
	}
	if d, err := os.UserConfigDir(); err == nil {
		return filepath.Join(d, "intent-mgr")
	}
	return filepath.Join(os.TempDir(), "intent-mgr")
}

// HubInfo is what the running hub writes to hub.json for the owner's client.
type HubInfo struct {
	URL   string `json:"url"`
	Token string `json:"token"`
	PID   int    `json:"pid"`
}

type conn struct {
	url, token, worker string
}

func connect() (*conn, error) {
	if AsWorker() {
		return &conn{os.Getenv("IMGR_URL"), os.Getenv("IMGR_TOKEN"), os.Getenv("IMGR_WORKER")}, nil
	}
	data, err := os.ReadFile(filepath.Join(DataDir(), "hub.json"))
	if err != nil {
		return nil, errors.New("the hub isn't running (no hub.json in " + DataDir() + "); start it with 'imgr serve'")
	}
	var info HubInfo
	if err := json.Unmarshal(data, &info); err != nil || info.URL == "" || info.Token == "" {
		return nil, errors.New("hub.json in " + DataDir() + " is unreadable; restart the hub with 'imgr serve'")
	}
	return &conn{info.URL, info.Token, ""}, nil
}

func (c *conn) call(r Request) (string, error) {
	var rd io.Reader
	if r.Method == "POST" {
		data, _ := json.Marshal(r.Body)
		rd = bytes.NewReader(data)
	}
	req, err := http.NewRequest(r.Method, strings.TrimRight(c.url, "/")+r.Path, rd)
	if err != nil {
		return "", err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	if c.worker != "" {
		req.Header.Set("X-Imgr-Worker", c.worker)
	}
	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", errors.New("cannot reach the hub at " + c.url + ": " + err.Error())
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	var out struct {
		Result string `json:"result"`
		Error  string `json:"error"`
	}
	if json.Unmarshal(data, &out) != nil || (out.Result == "" && out.Error == "") {
		return "", fmt.Errorf("unexpected reply from the hub (HTTP %d): %s", resp.StatusCode, bytes.TrimSpace(data))
	}
	if resp.StatusCode != http.StatusOK {
		return "", errors.New("the hub refused: " + out.Error)
	}
	return out.Result, nil
}
