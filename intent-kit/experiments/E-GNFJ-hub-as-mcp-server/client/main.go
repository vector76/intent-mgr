// imgr: a throwaway thin client for the fake hub of experiment E-GNFJ.
//
// It reads IMGR_URL, IMGR_TOKEN and IMGR_WORKER from the environment, turns one
// command into one REST call, and prints the plain result. Long text comes from
// an argument, --file, or standard input. Everything it knows about a command
// (help text included) is in the `commands` table below.
package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"
	"unicode/utf8"
)

type flagDef struct {
	name, arg, desc string // arg "" means a switch with no value
}

type command struct {
	name, summary string
	method, path  string
	positional    string // shown in the usage line
	textField     string // JSON field that takes long text ("" if none)
	listField     string // JSON field that takes all positionals as a list
	oneField      string // JSON field (or path id) that takes exactly one positional
	flags         []flagDef
	notes         string
	slow          bool // may wait a long time for the answer
}

var commands = []command{
	{name: "claim", summary: "Claim a work item before starting on it.",
		method: "POST", path: "/v1/claims", positional: "ITEM", oneField: "item"},
	{name: "reserve", summary: "Reserve files before editing them.",
		method: "POST", path: "/v1/reservations", positional: "PATH...", listField: "paths",
		notes: "Fails if another worker holds one of the paths; then none are reserved."},
	{name: "ask", summary: "Ask the owner a question and print the answer.",
		method: "POST", path: "/v1/questions", positional: "[QUESTION]", textField: "question", slow: true,
		flags: []flagDef{
			{"kind", "KIND", "blocking (default): wait for the answer; provisional: you decide, the owner confirms later; fyi: note only"},
			{"recommend", "TEXT", "what you would do if it were up to you"},
		},
		notes: "A blocking question does not return until the owner answers, which can take minutes."},
	{name: "report", summary: "Report the outcome of the work item.",
		method: "POST", path: "/v1/reports", positional: "[SUMMARY]", textField: "summary",
		flags: []flagDef{{"status", "STATUS", "done, blocked or failed (required)"}}},
	{name: "propose-followup", summary: "Propose a follow-up work item.",
		method: "POST", path: "/v1/followups", positional: "[BODY]", textField: "body",
		flags: []flagDef{{"title", "TITLE", "short title (required)"}}},
	{name: "read-intent", summary: "Print an intent entry.",
		method: "GET", path: "/v1/intent/{id}", positional: "ID", oneField: "{id}"},
	{name: "whoami", summary: "Show who the hub thinks you are.",
		method: "GET", path: "/v1/whoami"},
}

const textHelp = `The text can be given in one of three ways:
  as the argument          imgr %s %s"the text"
  from a file              imgr %s %s--file PATH
  on standard input        imgr %s %s< PATH     (also when the argument is -)
`

func usageLine(c command) string {
	s := "imgr " + c.name
	for _, f := range c.flags {
		if strings.Contains(f.desc, "(required)") {
			s += " --" + f.name + " " + f.arg
		} else {
			s += " [--" + f.name + " " + f.arg + "]"
		}
	}
	if c.textField != "" {
		s += " [--file PATH]"
	}
	if c.positional != "" {
		s += " " + c.positional
	}
	return s
}

func commandHelp(c command) string {
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n\nUsage: %s\n", c.summary, usageLine(c))
	if len(c.flags) > 0 || c.textField != "" {
		b.WriteString("\nOptions:\n")
		for _, f := range c.flags {
			fmt.Fprintf(&b, "  --%s %s\n      %s\n", f.name, f.arg, f.desc)
		}
		if c.textField != "" {
			b.WriteString("  --file PATH\n      read the text from this file (UTF-8)\n")
		}
	}
	if c.textField != "" {
		req := ""
		for _, f := range c.flags {
			if strings.Contains(f.desc, "(required)") {
				req += "--" + f.name + " " + f.arg + " "
			}
		}
		b.WriteString("\n" + fmt.Sprintf(textHelp, c.name, req, c.name, req, c.name, req))
	}
	if c.notes != "" {
		b.WriteString("\n" + c.notes + "\n")
	}
	return b.String()
}

func topHelp() string {
	var b strings.Builder
	b.WriteString("imgr: talk to the Intent Manager hub from a shell.\n\nUsage: imgr <command> [options]\n\nCommands:\n")
	for _, c := range commands {
		fmt.Fprintf(&b, "  %-17s %s\n", c.name, c.summary)
	}
	b.WriteString("\nRun 'imgr <command> --help' for one command, or 'imgr help --all' for all of them.\n")
	b.WriteString("Results are printed as plain text. Exit code 0 means the hub accepted the call;\n1 means it refused (the reason is printed); 2 means the command line was wrong.\n")
	b.WriteString("The hub address, token and your identity come from the environment\n(IMGR_URL, IMGR_TOKEN, IMGR_WORKER); they are already set for you.\n")
	return b.String()
}

func allHelp() string {
	var b strings.Builder
	b.WriteString(topHelp())
	for _, c := range commands {
		b.WriteString("\n--- imgr " + c.name + " ---\n" + commandHelp(c))
	}
	return b.String()
}

func usageErr(c *command, msg string) {
	fmt.Fprintln(os.Stderr, "imgr: "+msg)
	if c != nil {
		fmt.Fprintln(os.Stderr, "Usage: "+usageLine(*c)+"\nRun 'imgr "+c.name+" --help' for details.")
	} else {
		fmt.Fprintln(os.Stderr, "Run 'imgr --help' for the list of commands.")
	}
	os.Exit(2)
}

func main() {
	args := os.Args[1:]
	if len(args) == 0 || args[0] == "--help" || args[0] == "-h" || args[0] == "help" {
		if len(args) > 1 && args[1] == "--all" {
			fmt.Print(allHelp())
			return
		}
		if len(args) > 1 && args[1] == "--routes" { // for the build check against OpenAPI
			for _, c := range commands {
				fmt.Printf("%s %s %s %s\n", c.name, c.method, c.path, strings.Join(bodyFields(c), ","))
			}
			return
		}
		if len(args) > 1 && args[0] == "help" {
			args = []string{args[1], "--help"}
		} else {
			fmt.Print(topHelp())
			return
		}
	}
	var c *command
	for i := range commands {
		if commands[i].name == args[0] {
			c = &commands[i]
		}
	}
	if c == nil {
		usageErr(nil, "unknown command: "+args[0])
	}

	// Options may come before or after the positional arguments.
	vals := map[string]string{}
	var pos []string
	file, haveFile := "", false
	rest := args[1:]
	for i := 0; i < len(rest); i++ {
		a := rest[i]
		if a == "--" {
			pos = append(pos, rest[i+1:]...)
			break
		}
		if a == "--help" || a == "-h" {
			fmt.Print(commandHelp(*c))
			return
		}
		if !strings.HasPrefix(a, "--") {
			pos = append(pos, a)
			continue
		}
		name, val, hasVal := strings.Cut(a[2:], "=")
		known := name == "file" && c.textField != ""
		for _, f := range c.flags {
			known = known || f.name == name
		}
		if !known {
			usageErr(c, "unknown option: --"+name)
		}
		if !hasVal {
			if i+1 >= len(rest) {
				usageErr(c, "option --"+name+" needs a value")
			}
			i++
			val = rest[i]
		}
		if name == "file" {
			file, haveFile = val, true
		} else {
			vals[name] = val
		}
	}

	body := map[string]any{}
	path := c.path
	route := "" // how the long text arrived: arg, file or stdin
	for _, f := range c.flags {
		if v, ok := vals[f.name]; ok {
			key := f.name
			if key == "recommend" {
				key = "recommendation"
			}
			body[key] = v
		} else if strings.Contains(f.desc, "(required)") {
			usageErr(c, "missing --"+f.name)
		}
	}
	switch {
	case c.textField != "":
		var text string
		switch {
		case haveFile:
			if len(pos) > 0 {
				usageErr(c, "give the text as an argument or with --file, not both")
			}
			data, err := os.ReadFile(file)
			if err != nil {
				usageErr(c, "cannot read --file: "+err.Error())
			}
			text, route = cleanBytes(data), "file"
		case len(pos) == 0 || (len(pos) == 1 && pos[0] == "-"):
			st, _ := os.Stdin.Stat()
			if st != nil && st.Mode()&os.ModeCharDevice != 0 {
				usageErr(c, "no text given: pass it as an argument, with --file PATH, or on standard input")
			}
			data, _ := io.ReadAll(os.Stdin)
			text, route = cleanBytes(data), "stdin"
			if text == "" {
				usageErr(c, "no text given: standard input was empty; pass the text as an argument, with --file PATH, or on standard input")
			}
		default:
			text, route = strings.Join(pos, " "), "arg"
		}
		body[c.textField] = text
	case c.listField != "":
		if len(pos) == 0 {
			usageErr(c, "missing "+c.positional)
		}
		body[c.listField] = pos
	case c.oneField != "":
		if len(pos) != 1 {
			usageErr(c, "expected exactly one "+c.positional)
		}
		if strings.HasPrefix(c.oneField, "{") {
			path = strings.Replace(path, c.oneField, pos[0], 1)
		} else {
			body[c.oneField] = pos[0]
		}
	default:
		if len(pos) > 0 {
			usageErr(c, "unexpected argument: "+pos[0])
		}
	}

	url, token, worker := os.Getenv("IMGR_URL"), os.Getenv("IMGR_TOKEN"), os.Getenv("IMGR_WORKER")
	if url == "" || token == "" || worker == "" {
		fmt.Fprintln(os.Stderr, "imgr: IMGR_URL, IMGR_TOKEN and IMGR_WORKER must be set in the environment (the hub sets them when it starts a worker)")
		os.Exit(2)
	}
	var rd io.Reader
	if c.method == "POST" {
		data, _ := json.Marshal(body)
		rd = bytes.NewReader(data)
	}
	req, err := http.NewRequest(c.method, strings.TrimRight(url, "/")+path, rd)
	if err != nil {
		fmt.Fprintln(os.Stderr, "imgr: "+err.Error())
		os.Exit(1)
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Imgr-Worker", worker)
	// For the experiment only: tell the hub how the text reached the client.
	if route != "" {
		req.Header.Set("X-Imgr-Input", route)
		req.Header.Set("X-Imgr-Argc", fmt.Sprint(len(pos)))
		req.Header.Set("X-Imgr-Notes", strings.Join(inputNotes, ","))
	}
	client := &http.Client{Timeout: 30 * time.Second}
	if c.slow {
		client.Timeout = 0 // a blocking question waits as long as it takes
	}
	resp, err := client.Do(req)
	if err != nil {
		fmt.Fprintln(os.Stderr, "imgr: cannot reach the hub: "+err.Error())
		os.Exit(1)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(resp.Body)
	var out struct {
		Result string `json:"result"`
		Error  string `json:"error"`
	}
	if json.Unmarshal(data, &out) != nil || (out.Result == "" && out.Error == "") {
		fmt.Fprintf(os.Stderr, "imgr: unexpected reply from the hub (HTTP %d): %s\n", resp.StatusCode, data)
		os.Exit(1)
	}
	if resp.StatusCode != 200 {
		fmt.Fprintln(os.Stderr, "imgr: the hub refused: "+out.Error)
		os.Exit(1)
	}
	fmt.Println(out.Result)
}

// bodyFields lists the JSON fields a command can send.
func bodyFields(c command) []string {
	var out []string
	for _, f := range c.flags {
		if f.name == "recommend" {
			out = append(out, "recommendation")
		} else {
			out = append(out, f.name)
		}
	}
	for _, f := range []string{c.textField, c.listField, c.oneField} {
		if f != "" && !strings.HasPrefix(f, "{") {
			out = append(out, f)
		}
	}
	return out
}

var inputNotes []string

// cleanBytes turns file or stdin bytes into text: drops a byte-order mark and
// the trailing line break a shell adds, and notes anything odd for the hub's log.
func cleanBytes(data []byte) string {
	switch {
	case bytes.HasPrefix(data, []byte{0xEF, 0xBB, 0xBF}):
		data = data[3:]
		inputNotes = append(inputNotes, "utf8-bom")
	case bytes.HasPrefix(data, []byte{0xFF, 0xFE}):
		inputNotes = append(inputNotes, "utf16le-bom")
	}
	if !utf8.Valid(data) {
		inputNotes = append(inputNotes, "invalid-utf8")
	}
	if bytes.Contains(data, []byte("\r\n")) {
		inputNotes = append(inputNotes, "crlf")
	}
	return strings.TrimRight(string(data), "\r\n")
}
