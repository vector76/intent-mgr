package cli

import (
	"bytes"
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
		{"add", []string{"--project", "p", "--title", "t", "--checks", "a", "--checks-file", "b", "goal"}, "not both"},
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
	r, err = build(*Find("add"), []string{"--project", "p", "--title", "t", "--cites", "R-1, R-2", "--approve", "the goal"}, strings.NewReader(""))
	if err != nil || !reflect.DeepEqual(r.Body["cites"], []string{"R-1", "R-2"}) || r.Body["approve"] != true || r.Body["goal"] != "the goal" {
		t.Fatalf("add: %v %v", r, err)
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
	t.Setenv("IMGR_HOME", t.TempDir())
	var out, errb bytes.Buffer
	if code := run([]string{"nope"}, strings.NewReader(""), &out, &errb); code != exitUsage {
		t.Errorf("unknown command: exit %d", code)
	}
	if code := run([]string{"inbox"}, strings.NewReader(""), &out, &errb); code != exitRefuse || !strings.Contains(errb.String(), "isn't running") {
		t.Errorf("no hub: exit %d, %s", code, errb.String())
	}
	if code := run([]string{"help", "ask"}, strings.NewReader(""), &out, &errb); code != exitOK || !strings.Contains(out.String(), "blocking question") {
		t.Errorf("help ask: exit %d", code)
	}
}
