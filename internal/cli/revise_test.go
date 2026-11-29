package cli

import (
	"strings"
	"testing"
)

// revise-item sends only what is given; the goal comes as propose-item takes it (R-YHG0).
func TestBuildReviseAndDrop(t *testing.T) {
	r, err := build(*Find("revise-item"), []string{"W-AB12", "--title", "New title"}, strings.NewReader("ignored"))
	if err != nil || r.Path != "/v1/items/W-AB12/revise" || r.Body["title"] != "New title" {
		t.Fatalf("title only: %v %v", r, err)
	}
	if _, ok := r.Body["checks"]; ok {
		t.Errorf("checks sent though not given: %v", r.Body)
	}
	if g, _ := r.Body["goal"].(string); g != "" {
		t.Errorf("goal read from standard input though not asked for: %q", g)
	}
	r, err = build(*Find("revise-item"), []string{"W-AB12", "-"}, strings.NewReader("The new goal."))
	if err != nil || r.Body["goal"] != "The new goal." {
		t.Fatalf("goal on standard input: %v %v", r, err)
	}
	r, err = build(*Find("drop-item"), []string{"W-AB12", "not", "wanted"}, strings.NewReader(""))
	if err != nil || r.Path != "/v1/items/W-AB12/drop" || r.Body["reason"] != "not wanted" {
		t.Fatalf("drop-item: %v %v", r, err)
	}
	for _, c := range []string{"revise-item", "drop-item"} {
		if !strings.Contains(AllHelp("steward"), "--- imgr "+c+" ---") {
			t.Errorf("the steward's help lacks %s", c)
		}
		if strings.Contains(AllHelp("worker"), "imgr "+c) {
			t.Errorf("the worker's help shows %s", c)
		}
	}
}

// Prerequisites (R-HFT2): propose-item and revise-item take --after; the owner's prereqs
// command adds and removes them.
func TestBuildPrereqs(t *testing.T) {
	r, err := build(*Find("propose-item"), []string{"--title", "T", "--after", "W-AAAA, W-BBBB", "goal"}, strings.NewReader(""))
	if err != nil {
		t.Fatal(err)
	}
	if l, _ := r.Body["after"].([]string); strings.Join(l, ",") != "W-AAAA,W-BBBB" {
		t.Errorf("propose-item --after: %v", r.Body)
	}
	r, err = build(*Find("revise-item"), []string{"W-AB12", "--after", "W-CCCC"}, strings.NewReader("ignored"))
	if err != nil || r.Path != "/v1/items/W-AB12/revise" {
		t.Fatalf("revise-item --after: %v %v", r, err)
	}
	if l, _ := r.Body["after"].([]string); strings.Join(l, ",") != "W-CCCC" {
		t.Errorf("revise-item --after: %v", r.Body)
	}
	if g, _ := r.Body["goal"].(string); g != "" {
		t.Errorf("goal read though only --after was given: %q", g)
	}
	r, err = build(*Find("prereqs"), []string{"W-AB12", "--add", "W-AAAA", "--remove", "W-BBBB"}, strings.NewReader(""))
	if err != nil || r.Path != "/v1/items/W-AB12/prereqs" {
		t.Fatalf("prereqs: %v %v", r, err)
	}
	if a, _ := r.Body["add"].([]string); strings.Join(a, ",") != "W-AAAA" {
		t.Errorf("prereqs --add: %v", r.Body)
	}
	if !strings.Contains(AllHelp("owner"), "--- imgr prereqs ---") || strings.Contains(AllHelp("worker"), "imgr prereqs") {
		t.Error("prereqs isn't the owner's alone")
	}
}
