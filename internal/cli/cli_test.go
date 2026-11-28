package cli

import (
	"bytes"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestBuildTextRoutes(t *testing.T) {
	ask := *Find("ask")
	dir := t.TempDir()
	file := filepath.Join(dir, "q.txt")
	os.WriteFile(file, []byte("\xEF\xBB\xBFLine one\r\nLine \"two\"\r\n"), 0o600)

	cases := []struct {
		name  string
		args  []string
		stdin string
		want  map[string]any
	}{
		{"argument", []string{"Which", "format?"}, "", map[string]any{"question": "Which format?"}},
		{"options after the text", []string{"Which format?", "--recommend", "JSON"}, "", map[string]any{"question": "Which format?", "recommendation": "JSON"}},
		{"file with BOM and CRLF", []string{"--file", file}, "", map[string]any{"question": "Line one\nLine \"two\""}},
		{"stdin dash", []string{"-"}, "From stdin\n", map[string]any{"question": "From stdin"}},
		{"stdin implied", nil, "From stdin", map[string]any{"question": "From stdin"}},
		{"option=value", []string{"--recommend=CSV", "Q"}, "", map[string]any{"question": "Q", "recommendation": "CSV"}},
	}
	for _, c := range cases {
		r, err := build(ask, c.args, strings.NewReader(c.stdin))
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if !reflect.DeepEqual(r.Body, c.want) || r.Method != "POST" || r.Path != "/v1/questions" {
			t.Errorf("%s: got %s %s %v", c.name, r.Method, r.Path, r.Body)
		}
	}
}

func TestBuildUsageErrors(t *testing.T) {
	for _, c := range []struct {
		cmd  string
		args []string
		want string
	}{
		{"report", []string{"all good"}, "missing --status"},
		{"ask", []string{"--nope", "x"}, "unknown option"},
		{"ask", []string{"--recommend"}, "needs a value"},
		{"ask", []string{"--file", "x", "text"}, "not both"},
		{"ask", nil, "standard input was empty"},
		{"answer", nil, "missing QUESTION"},
		{"reserve", nil, "missing PATH"},
		{"whoami", []string{"extra"}, "unexpected argument"},
		{"propose-item", []string{"--title", "t", "--checks", "a", "--checks-file", "b", "goal"}, "not both"},
	} {
		_, err := build(*Find(c.cmd), c.args, strings.NewReader(""))
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s %v: got %v, want %q", c.cmd, c.args, err, c.want)
		}
	}
}

func TestBuildIDAndLists(t *testing.T) {
	r, err := build(*Find("answer"), []string{"Q-3", "Use", "JSON"}, strings.NewReader(""))
	if err != nil || r.Path != "/v1/questions/Q-3/answer" || r.Body["answer"] != "Use JSON" {
		t.Fatalf("answer: %v %v", r, err)
	}
	r, err = build(*Find("reserve"), []string{"a.go", "b/c.go", "--reason", "export"}, strings.NewReader(""))
	if err != nil || !reflect.DeepEqual(r.Body["paths"], []string{"a.go", "b/c.go"}) || r.Body["reason"] != "export" {
		t.Fatalf("reserve: %v %v", r, err)
	}
	r, err = build(*Find("propose-item"), []string{"--title", "t", "--cites", "R-1, R-2", "the goal"}, strings.NewReader(""))
	if err != nil || !reflect.DeepEqual(r.Body["cites"], []string{"R-1", "R-2"}) || r.Body["goal"] != "the goal" {
		t.Fatalf("propose-item: %v %v", r, err)
	}
	r, err = build(*Find("archive"), []string{"--all-ended"}, strings.NewReader(""))
	if err != nil || r.Body["all_ended"] != true {
		t.Fatalf("archive --all-ended: %v %v", r, err)
	}
	if Find("add") != nil {
		t.Error("imgr add is still offered: only the steward proposes work items (R-5NJS)")
	}
	r, err = build(*Find("read-intent"), nil, strings.NewReader(""))
	if err != nil || !reflect.DeepEqual(r.Body["ids"], []string{}) {
		t.Fatalf("read-intent: %v %v", r, err)
	}
}

func TestCleanText(t *testing.T) {
	utf16 := []byte{0xFF, 0xFE, 'h', 0, 'i', 0, '\r', 0, '\n', 0, 0xE9, 0}
	if s, err := cleanText(utf16); err != nil || s != "hi\né" {
		t.Errorf("utf16: %q %v", s, err)
	}
	if _, err := cleanText([]byte{0xC3, 0x28}); err == nil {
		t.Error("invalid UTF-8 accepted")
	}
	if _, err := cleanText([]byte("a\x00b")); err == nil {
		t.Error("NUL accepted")
	}
}

func TestWorkerHelpHidesOwnerCommands(t *testing.T) {
	help := AllHelp("worker")
	for _, c := range Commands {
		has := strings.Contains(help, "--- imgr "+c.Name+" ---")
		if Allows(c.Role, "worker") != has {
			t.Errorf("%s (%s): in worker help = %v", c.Name, c.Role, has)
		}
	}
	if !strings.Contains(help, "imgr ask --file PATH") {
		t.Error("the file route isn't the first one shown")
	}
}

func TestRunExitCodes(t *testing.T) {
	t.Setenv("IMGR_URL", "")
	t.Setenv("IMGR_TOKEN", "")
	t.Setenv("IMGR_OWNER_TOKEN", "")
	t.Setenv("IMGR_HOME", t.TempDir())
	var out, errb bytes.Buffer
	if code := run([]string{"nope"}, strings.NewReader(""), &out, &errb); code != exitUsage {
		t.Errorf("unknown command: exit %d", code)
	}
	// Without the owner's token, an owner's command is refused, saying where the token is (R-G1CD).
	errb.Reset()
	if code := run([]string{"inbox"}, strings.NewReader(""), &out, &errb); code != exitRefuse ||
		!strings.Contains(errb.String(), "--token") || !strings.Contains(errb.String(), "IMGR_OWNER_TOKEN") || !strings.Contains(errb.String(), "startup output") {
		t.Errorf("no token: exit %d, %s", code, errb.String())
	}
	for _, args := range [][]string{{"inbox", "--token", "abc"}, {"--token=abc", "inbox"}} {
		errb.Reset()
		if code := run(args, strings.NewReader(""), &out, &errb); code != exitRefuse || !strings.Contains(errb.String(), "isn't running") {
			t.Errorf("%v, no hub: exit %d, %s", args, code, errb.String())
		}
	}
	t.Setenv("IMGR_OWNER_TOKEN", "abc")
	errb.Reset()
	if code := run([]string{"inbox"}, strings.NewReader(""), &out, &errb); code != exitRefuse || !strings.Contains(errb.String(), "isn't running") {
		t.Errorf("token from the environment, no hub: exit %d, %s", code, errb.String())
	}
	if code := run([]string{"inbox", "--token"}, strings.NewReader(""), &out, &errb); code != exitUsage {
		t.Errorf("--token without a value: exit %d", code)
	}
	if code := run([]string{"help", "ask"}, strings.NewReader(""), &out, &errb); code != exitOK || !strings.Contains(out.String(), "blocking question") {
		t.Errorf("help ask: exit %d", code)
	}
}

func TestChatImages(t *testing.T) {
	chat := *Find("chat")
	dir := t.TempDir()
	pngFile := filepath.Join(dir, "shot.png")
	pngData := []byte("\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR\x00\x00\x00\x01\x00\x00\x00\x01\x08\x06\x00\x00\x00\x1f\x15\xc4\x89")
	os.WriteFile(pngFile, pngData, 0o600)
	txtFile := filepath.Join(dir, "notes.txt")
	os.WriteFile(txtFile, []byte("not an image"), 0o600)
	want := "data:image/png;base64,iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJ"

	r, err := build(chat, []string{"--project", "p", "--image", pngFile, "What is this?"}, strings.NewReader(""))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(r.Body, map[string]any{"project": "p", "text": "What is this?", "images": []string{want}}) {
		t.Errorf("text and image: %v", r.Body)
	}
	// an image alone: no text, and standard input isn't waited for
	r, err = build(chat, []string{"--project", "p", "--image", pngFile, "--image", pngFile}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(r.Body, map[string]any{"project": "p", "text": "", "images": []string{want, want}}) {
		t.Errorf("images alone: %v", r.Body)
	}
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"--project", "p", "--image", txtFile, "x"}, "not a PNG, JPEG, GIF or WebP image"},
		{[]string{"--project", "p", "--image", filepath.Join(dir, "missing.png"), "x"}, "missing.png"},
	} {
		if _, err := build(chat, c.args, strings.NewReader("")); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%v: got %v, want %q", c.args, err, c.want)
		}
	}
}

// imgr archive, unarchive and items --archived (R-QQZ1): a GET's option goes in the query.
func TestBuildArchiveCommands(t *testing.T) {
	for _, c := range []struct {
		args   []string
		method string
		path   string
		body   map[string]any
	}{
		{[]string{"items"}, "GET", "/v1/items", map[string]any{}},
		{[]string{"items", "--archived"}, "GET", "/v1/items?archived=true", map[string]any{}},
		{[]string{"archive", "W-AAAA", "W-BBBB"}, "POST", "/v1/archive", map[string]any{"items": []string{"W-AAAA", "W-BBBB"}}},
		{[]string{"archive", "--all-ended"}, "POST", "/v1/archive", map[string]any{"all_ended": true, "items": []string{}}},
		{[]string{"unarchive", "W-AAAA"}, "POST", "/v1/items/W-AAAA/unarchive", map[string]any{}},
	} {
		r, err := build(*Find(c.args[0]), c.args[1:], strings.NewReader(""))
		if err != nil {
			t.Fatalf("%v: %v", c.args, err)
		}
		if r.Method != c.method || r.Path != c.path || !reflect.DeepEqual(r.Body, c.body) {
			t.Errorf("%v: got %s %s %#v", c.args, r.Method, r.Path, r.Body)
		}
	}
}

// imgr chat --new and --resume (R-CT5X): the text may be left out, and standard input isn't
// waited for; with a text, it is sent to the chat that is then current.
func TestChatNewAndResume(t *testing.T) {
	chat := *Find("chat")
	for _, c := range []struct {
		args []string
		want map[string]any
	}{
		{[]string{"--project", "p", "--new"}, map[string]any{"project": "p", "new": true, "text": ""}},
		{[]string{"--project", "p", "--resume", "chat-2"}, map[string]any{"project": "p", "resume": "chat-2", "text": ""}},
		{[]string{"--project", "p", "--new", "Fresh start."}, map[string]any{"project": "p", "new": true, "text": "Fresh start."}},
	} {
		r, err := build(chat, c.args, nil)
		if err != nil {
			t.Fatalf("%v: %v", c.args, err)
		}
		if r.Path != "/v1/chat" || !reflect.DeepEqual(r.Body, c.want) {
			t.Errorf("%v: %s %v", c.args, r.Path, r.Body)
		}
	}
	if _, err := build(chat, []string{"--project", "p", "--resume"}, nil); err == nil {
		t.Error("--resume without a chat")
	}
	r, err := build(*Find("chat-show"), []string{"chat-3"}, nil)
	if err != nil || r.Path != "/v1/chats/chat-3" {
		t.Errorf("chat-show: %v %v", r, err)
	}
	r, err = build(*Find("chats"), []string{"notes"}, nil)
	if err != nil || r.Path != "/v1/projects/notes/chats" {
		t.Errorf("chats: %v %v", r, err)
	}
	// the steward leaves the project out (R-89EY)
	r, err = build(*Find("chats"), nil, nil)
	if err != nil || r.Path != "/v1/chats" {
		t.Errorf("chats without a project: %v %v", r, err)
	}
	r, err = build(*Find("chat-search"), []string{"--project", "notes", "export", "csv format"}, nil)
	if err != nil {
		t.Fatalf("chat-search: %v", err)
	}
	if u, perr := url.Parse(r.Path); perr != nil || u.Path != "/v1/chat-search" ||
		!reflect.DeepEqual(u.Query()["words"], []string{"export", "csv format"}) || u.Query().Get("project") != "notes" {
		t.Errorf("chat-search: %v", r.Path)
	}
	if _, err := build(*Find("chat-search"), nil, nil); err == nil {
		t.Error("chat-search with no words")
	}
	// nothing sent, nothing to wait for
	var out, errOut bytes.Buffer
	if code := waitReply(nil, "chat-4 started with the steward of p, in a new session.", &out, &errOut); code != exitOK {
		t.Errorf("waited with nothing sent: %d %s", code, errOut.String())
	}
}
