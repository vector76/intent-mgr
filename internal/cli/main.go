package cli

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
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

// Role is who the client runs as: "owner" at a terminal, or "worker", "steward" or "auditor" inside a
// run the hub started (the hub sets IMGR_ROLE).
func Role() string {
	if os.Getenv("IMGR_TOKEN") == "" || os.Getenv("IMGR_URL") == "" {
		return "owner"
	}
	if r := os.Getenv("IMGR_ROLE"); r != "" {
		return r
	}
	return "worker"
}

// AsWorker reports whether the client runs inside a run the hub started.
func AsWorker() bool { return Role() != "owner" }

// Allows reports whether a comma-separated list of roles includes role.
func Allows(list, role string) bool {
	for _, r := range strings.Split(list, ",") {
		if strings.TrimSpace(r) == role {
			return true
		}
	}
	return false
}

// visible: the owner can read every command's help; a worker or the steward sees only its own.
func visible(c Command, role string) bool { return role == "owner" || Allows(c.Role, role) }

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
func TopHelp(role string) string {
	var b strings.Builder
	b.WriteString("imgr: talk to the Intent Manager hub from a shell.\n\nUsage: imgr <command> [options]\n\nCommands:\n")
	for _, c := range Commands {
		if visible(c, role) {
			fmt.Fprintf(&b, "  %-17s %s\n", c.Name, c.Summary)
		}
	}
	if role == "owner" {
		fmt.Fprintf(&b, "  %-17s %s\n", "serve", "Run the hub (imgr serve --help for its options).")
		fmt.Fprintf(&b, "  %-17s %s\n", "tray", "Run the hub in the Windows notification area, with no console (imgr tray --help).")
		fmt.Fprintf(&b, "  %-17s %s\n", "entry", "Add entries to the project's intent-kit and commit its documents, locally: no hub needed (imgr entry --help).")
		fmt.Fprintf(&b, "  %-17s %s\n", "kit", "Check, render and tend the project's intent-kit setup, locally: no hub needed (imgr kit --help).")
		fmt.Fprintf(&b, "  %-17s %s\n", "capture-session", "Copy session transcripts into the private record, locally: no hub needed (imgr capture-session --help).")
		fmt.Fprintf(&b, "  %-17s %s\n", "record-secrets", "List, ignore or scrub likely secrets in the private record, locally (imgr record-secrets --help).")
		fmt.Fprintf(&b, "  %-17s %s\n", "land", "Land a branch on main by the project's landing policy, locally (imgr land --help).")
		fmt.Fprintf(&b, "  %-17s %s\n", "sync", "Bring this branch up to date with main, locally (imgr sync --help).")
	}
	b.WriteString("\nRun 'imgr <command> --help' for one command, or 'imgr help --all' for all of them.\n")
	b.WriteString("Results are printed as plain text. Exit code 0 means the hub accepted the call;\n" +
		"1 means it refused or couldn't be reached (the reason is printed); 2 means the command line was wrong.\n")
	if role != "owner" {
		b.WriteString("The hub address, token and your identity come from the environment\n" +
			"(IMGR_URL, IMGR_TOKEN, IMGR_WORKER); they are already set for you. imgr works from any directory.\n")
	} else {
		b.WriteString("The hub's address is read from hub.json in the hub's data folder\n" +
			"(" + DataDir() + "; IMGR_HOME overrides it). The owner's token is written to no file:\n" +
			"give it with --token TOKEN (before or after the command) or set IMGR_OWNER_TOKEN;\n" +
			"'imgr serve' prints it when it starts, and it changes each time the hub starts.\n")
	}
	return b.String()
}

// EntryRefusedInRun is what imgr entry says inside a run the hub started, for anything that
// would write or commit the record: there the record is written through the hub (R-PJP0).
const EntryRefusedInRun = "imgr entry: refused inside a run the hub started: the record is written through the hub. " +
	"The steward uses imgr capture, imgr decide and imgr commit-docs; a worker proposes changes " +
	"(imgr propose-decision, imgr note, imgr propose-followup)."

// ExtractRefusedInRun is what imgr extract says inside a run the hub started, when asked to
// write an entry: there intent is captured through the hub. Listing a session's messages is allowed.
const ExtractRefusedInRun = "imgr extract: refused inside a run the hub started: intent is captured through the hub " +
	"(the steward uses imgr capture). Listing a session's messages (imgr extract SESSION --list) writes nothing and is allowed."

// KitRefusedInRun is what imgr kit, imgr land and imgr sync say inside a run the hub started,
// for anything that would change the project or its branches: there the owner lands the work
// and changes the kit's setup (R-PJP0). Checks and dry runs change nothing and are allowed.
const KitRefusedInRun = "refused inside a run the hub started: only the owner changes the kit's setup, lands or syncs branches. " +
	"imgr kit check, imgr kit retention and imgr kit whoami without --set, imgr kit attribute, imgr kit uninstall and imgr kit convert without --apply, " +
	"and imgr land --dry-run change nothing and are allowed."

// SecretsRefusedInRun is what imgr record-secrets says inside a run the hub started, when
// asked to ignore or scrub a finding: whether a possible secret is real, and rewriting the
// record's history, are the owner's to decide. Listing and scanning are allowed.
const SecretsRefusedInRun = "imgr record-secrets: refused inside a run the hub started: only the owner decides to ignore " +
	"or scrub a possible secret (scrubbing rewrites the record's history). imgr record-secrets and imgr record-secrets scan " +
	"list them, masked, and are allowed."

// EntryAllowedInRun says whether imgr entry with these arguments may run inside a run the
// hub started: only its help, a new identifier (id) and the duplicate check, which write nothing.
func EntryAllowedInRun(args []string) bool {
	if len(args) == 0 {
		return false
	}
	switch args[0] {
	case "--help", "-h", "help", "id", "duplicates":
		return true
	}
	return false
}

// AllHelp is the list of commands followed by every command's help, for one role. For a
// worker or the steward, it is the tool section of what the hub sends them.
func AllHelp(role string) string {
	var b strings.Builder
	b.WriteString(TopHelp(role))
	for _, c := range Commands {
		if visible(c, role) {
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
	role := Role()
	ownerTok := ""
	if role == "owner" {
		var err error
		if args, ownerTok, err = takeToken(args); err != nil {
			fmt.Fprintln(stderr, "imgr: "+err.Error())
			return exitUsage
		}
	}
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" || args[0] == "help" {
		if len(args) > 1 && args[1] == "--all" {
			fmt.Fprint(stdout, AllHelp(role))
			return exitOK
		}
		if len(args) > 1 && args[0] == "help" {
			args = []string{args[1], "--help"}
		} else {
			fmt.Fprint(stdout, TopHelp(role))
			return exitOK
		}
	}
	c := Find(args[0])
	if c == nil || !visible(*c, role) {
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
	conn, err := connect(ownerTok)
	if err != nil {
		fmt.Fprintln(stderr, "imgr: "+err.Error())
		return exitRefuse
	}
	out, _, err := conn.call(req)
	if err != nil {
		fmt.Fprintln(stderr, "imgr: "+err.Error())
		return exitRefuse
	}
	fmt.Fprintln(stdout, out)
	if c.Name == "chat" {
		return waitReply(conn, out, stdout, stderr)
	}
	return exitOK
}

// chatWait is how long `imgr chat` waits for the steward's reply.
var chatWait = 20 * time.Minute

// waitReply polls for the steward's reply to the message the hub just took ("M-5 sent ...").
// When nothing was sent (a chat started or resumed without a message), there is nothing to wait for.
func waitReply(c *conn, sent string, stdout, stderr io.Writer) int {
	id := ""
	for _, line := range strings.Split(sent, "\n") {
		if f := strings.Fields(line); len(f) > 1 && strings.HasPrefix(f[0], "M-") && f[1] == "sent" {
			id = f[0]
			break
		}
	}
	if id == "" {
		return exitOK
	}
	deadline := time.Now().Add(chatWait)
	for time.Now().Before(deadline) {
		out, code, err := c.call(Request{Method: "GET", Path: "/v1/chat/" + id + "/reply"})
		if err != nil {
			fmt.Fprintln(stderr, "imgr: "+err.Error())
			return exitRefuse
		}
		if code == http.StatusOK {
			fmt.Fprintln(stdout, "\n"+out)
			return exitOK
		}
		time.Sleep(3 * time.Second)
	}
	fmt.Fprintln(stderr, "imgr: no reply yet; it will show in 'imgr chat-log' and the UI")
	return exitRefuse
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
	reps := map[string][]string{}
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
		if f.Repeat {
			reps[name] = append(reps[name], val)
			continue
		}
		vals[name] = val
	}

	body := map[string]any{}
	path := c.Path
	if c.IDParam {
		switch {
		case len(pos) == 0 && c.NoIDPath != "":
			path = c.NoIDPath
		case len(pos) == 0:
			first, _, _ := strings.Cut(c.Positional, " ")
			return Request{}, usage(&c, "missing "+first)
		default:
			path = strings.Replace(path, "{id}", pos[0], 1)
			pos = pos[1:]
		}
	}
	images := false // images are attached (or a NoText flag given), so the text may be left out
	for _, f := range c.Flags {
		key := f.JSONKey()
		switch {
		case f.Bool:
			if bools[f.Name] {
				body[key] = true
				images = images || f.NoText
			}
		case f.Image:
			var list []string
			for _, p := range reps[f.Name] {
				img, err := imageDataURL(p)
				if err != nil {
					return Request{}, usage(&c, "--"+f.Name+" "+p+": "+err.Error())
				}
				list = append(list, img)
			}
			if len(list) > 0 {
				body[key] = list
				images = true
			}
		case f.Repeat:
			if len(reps[f.Name]) > 0 {
				body[key] = reps[f.Name]
			} else if f.Required {
				return Request{}, usage(&c, "missing --"+f.Name)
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
			images = images || f.NoText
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
		case len(pos) == 0 && images:
			// images alone: no text, and standard input isn't read (give "-" to read it)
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
	if c.Method == "GET" && len(body) > 0 {
		// A GET sends its options as query parameters.
		q := url.Values{}
		for k, v := range body {
			if l, ok := v.([]string); ok {
				for _, x := range l {
					q.Add(k, x)
				}
				continue
			}
			q.Set(k, fmt.Sprint(v))
		}
		path += "?" + q.Encode()
		body = map[string]any{}
	}
	return Request{Method: c.Method, Path: path, Body: body}, nil
}

func hasKey(m map[string]string, k string) bool { _, ok := m[k]; return ok }

// maxImageBytes is the largest image file the client sends; the hub checks it again, with
// the types it takes.
const maxImageBytes = 10 << 20

// imageDataURL reads an image file and gives it as a data URL, the form the hub's "images"
// field takes. The type is read from the file's first bytes, not its name.
func imageDataURL(path string) (string, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return "", err
	}
	if len(data) > maxImageBytes {
		return "", fmt.Errorf("the file is %.1f MB, over the limit of %d MB", float64(len(data))/(1<<20), maxImageBytes>>20)
	}
	t := http.DetectContentType(data)
	switch t {
	case "image/png", "image/jpeg", "image/gif", "image/webp":
	default:
		return "", fmt.Errorf("not a PNG, JPEG, GIF or WebP image (it looks like %s)", t)
	}
	return "data:" + t + ";base64," + base64.StdEncoding.EncodeToString(data), nil
}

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

// HubInfo is what the running hub writes to hub.json for the owner's client: where it is,
// never the owner's token (R-G1CD).
type HubInfo struct {
	URL string `json:"url"`
	PID int    `json:"pid"`
}

// noOwnerToken is what an owner's command is told without a token.
const noOwnerToken = "this command needs the owner's token: give it with --token TOKEN or set IMGR_OWNER_TOKEN. " +
	"It is in the hub's startup output (what 'imgr serve' printed when it started; it changes each time the hub starts)"

// takeToken takes the owner's --token TOKEN (or --token=TOKEN) out of the command line,
// wherever it is before a "--".
func takeToken(args []string) ([]string, string, error) {
	var out []string
	tok := ""
	for i := 0; i < len(args); i++ {
		a := args[i]
		switch {
		case a == "--":
			return append(out, args[i:]...), tok, nil
		case a == "--token":
			if i+1 >= len(args) {
				return nil, "", errors.New("option --token needs a value")
			}
			i++
			tok = args[i]
		case strings.HasPrefix(a, "--token="):
			tok = strings.TrimPrefix(a, "--token=")
		default:
			out = append(out, a)
		}
	}
	return out, tok, nil
}

type conn struct {
	url, token, worker string
}

// connect finds the hub. A worker or the steward has everything in its environment; the
// owner's token comes from --token or IMGR_OWNER_TOKEN, never from a file.
func connect(ownerTok string) (*conn, error) {
	if AsWorker() {
		return &conn{os.Getenv("IMGR_URL"), os.Getenv("IMGR_TOKEN"), os.Getenv("IMGR_WORKER")}, nil
	}
	if ownerTok == "" {
		ownerTok = os.Getenv("IMGR_OWNER_TOKEN")
	}
	if ownerTok = strings.TrimSpace(ownerTok); ownerTok == "" {
		return nil, errors.New(noOwnerToken)
	}
	data, err := os.ReadFile(filepath.Join(DataDir(), "hub.json"))
	if err != nil {
		return nil, errors.New("the hub isn't running (no hub.json in " + DataDir() + "); start it with 'imgr serve'")
	}
	var info HubInfo
	if err := json.Unmarshal(data, &info); err != nil || info.URL == "" {
		return nil, errors.New("hub.json in " + DataDir() + " is unreadable; restart the hub with 'imgr serve'")
	}
	return &conn{info.URL, ownerTok, ""}, nil
}

// call makes one REST call. 202 means accepted but not ready (a reply still pending).
func (c *conn) call(r Request) (string, int, error) {
	var rd io.Reader
	if r.Method == "POST" {
		data, _ := json.Marshal(r.Body)
		rd = bytes.NewReader(data)
	}
	req, err := http.NewRequest(r.Method, strings.TrimRight(c.url, "/")+r.Path, rd)
	if err != nil {
		return "", 0, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	req.Header.Set("Content-Type", "application/json")
	if c.worker != "" {
		req.Header.Set("X-Imgr-Worker", c.worker)
	}
	client := &http.Client{Timeout: 60 * time.Second}
	resp, err := client.Do(req)
	if err != nil {
		return "", 0, errors.New("cannot reach the hub at " + c.url + ": " + err.Error())
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	var out struct {
		Result string `json:"result"`
		Error  string `json:"error"`
	}
	if json.Unmarshal(data, &out) != nil || (out.Result == "" && out.Error == "") {
		return "", resp.StatusCode, fmt.Errorf("unexpected reply from the hub (HTTP %d): %s", resp.StatusCode, bytes.TrimSpace(data))
	}
	if resp.StatusCode != http.StatusOK && resp.StatusCode != http.StatusAccepted {
		return "", resp.StatusCode, errors.New("the hub refused: " + out.Error)
	}
	return out.Result, resp.StatusCode, nil
}
