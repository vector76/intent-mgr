package hub

import (
	"net/http/httptest"
	"strings"
	"testing"
)

// Shortened text that expands to the full text (expand.go, R-8T7F): the acceptance checks of W-3F1V.

// longReport is a worker's final message far over any cut, with Markdown in it, and a last
// sentence that a cut copy would lose.
func longReport() string {
	return "**Built the parser.** Details follow.\n\n" +
		strings.Repeat("- a point about the work that takes some room to say\n", 20) +
		"\nRun `go test ./...` to check.\n\nTHE-LAST-WORDS of the report."
}

func homePage(t *testing.T, h *Hub, path string) string {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", path, nil)
	req.Host, req.RemoteAddr = "127.0.0.1:7420", "127.0.0.1:5000"
	h.Handler().ServeHTTP(rec, req)
	if rec.Code != 200 {
		t.Fatalf("%s: %d %s", path, rec.Code, rec.Body.String())
	}
	return rec.Body.String()
}

// checks 1-3 and 6: a hold for "no report" and one for "blocked" keep the worker's whole text,
// and the inbox and the item page show it, rendered, behind "Show all".
func TestLongHoldReasonFullTextReachesThePage(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		set        func(h *Hub, r *Run)
	}{
		{"no report", "the run ended without a report", func(h *Hub, r *Run) { r.Result = longReport() }},
		{"blocked", "the worker reported it is blocked", func(h *Hub, r *Run) {
			it := h.st.item("W-AAAA")
			it.ReportStatus, it.Report = "blocked", longReport()
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			h := waitHub(t, "W-AAAA")
			h.settleRun(t, "W-AAAA", "2000-01-01T00:00:00Z", true, func(r *Run) { tc.set(h, r) })
			it := h.st.item("W-AAAA")
			if it.Status != StHeld || !strings.Contains(it.HoldReason, tc.want) {
				t.Fatalf("%s: %s", it.Status, it.HoldReason)
			}
			if strings.Contains(it.HoldReason, "THE-LAST-WORDS") || !strings.HasSuffix(it.HoldReason, "...") {
				t.Fatalf("the reason isn't shortened: %s", it.HoldReason)
			}
			if !strings.Contains(it.HoldFull, longReport()) || it.HoldOf != it.HoldReason {
				t.Fatalf("full text not kept: %q", it.HoldFull)
			}
			for _, path := range []string{"/", "/items/W-AAAA"} {
				p := homePage(t, h, path)
				mustHave(t, path, p, `data-expand="hold-W-AAAA"`, ">Show all</button>", "THE-LAST-WORDS of the report.",
					"<b>Built the parser.</b>", "<li>a point about the work", "<code>go test ./...</code>")
				// The whole list is there; the item page also shows a blocked item's report.
				if n := strings.Count(p, "<li>a point about the work"); n != 20 && !(path != "/" && tc.name == "blocked" && n == 40) {
					t.Errorf("%s: %d of the 20 points", path, n)
				}
			}
		})
	}
}

// check 5: a reason that wasn't cut off has no control; nor has a short question.
func TestShortTextHasNoShowAll(t *testing.T) {
	h := waitHub(t, "W-AAAA")
	h.settleRun(t, "W-AAAA", "2000-01-01T00:00:00Z", true, func(r *Run) { r.Result = "turn over" })
	if it := h.st.item("W-AAAA"); it.Status != StHeld || it.HoldFull != "" {
		t.Fatalf("%s: full %q", it.Status, it.HoldFull)
	}
	h.st.Questions = append(h.st.Questions, &Question{ID: "Q-1", Item: "W-AAAA", Worker: "w-aaaa", Text: "Which **one**?\n\n- A\n- B"})
	p := homePage(t, h, "/")
	if strings.Contains(p, `class="small expand-toggle"`) || strings.Contains(p, `class="expand"`) {
		t.Fatalf("a short text has the control:\n%s", p)
	}
	mustHave(t, "home", p, "the run ended without a report: turn over", "<b>one</b>", "<li>A</li>")
}

// A long question is shortened in the inbox, with its full text behind "Show all".
func TestLongQuestionExpands(t *testing.T) {
	h := waitHub(t, "W-AAAA")
	h.st.Questions = append(h.st.Questions, &Question{ID: "Q-1", Item: "W-AAAA", Worker: "w-aaaa", Text: longReport(), Restated: "Short restatement."})
	h.st.item("W-AAAA").Status = StParked
	p := homePage(t, h, "/")
	mustHave(t, "home", p, `data-expand="q-Q-1"`, ">Show all</button>", "THE-LAST-WORDS of the report.", "Short restatement.")
	if strings.Contains(p, `data-expand="restated-Q-1"`) {
		t.Error("a short restatement has the control")
	}
}

// A full text kept for an earlier hold isn't shown for a later reason.
func TestStaleHoldFullIsNotShown(t *testing.T) {
	it := Item{ID: "W-AAAA", HoldReason: "a new reason", HoldFull: "OLD FULL TEXT", HoldOf: "an old reason"}
	if s := string(holdText(it)); strings.Contains(s, "OLD FULL TEXT") || !strings.Contains(s, "a new reason") {
		t.Fatalf("%s", s)
	}
}

// The full text of a hold built from a command shows the command as code, whole.
func TestCutFull(t *testing.T) {
	if got := tidyFull("blocked: " + cutFull("rm -rf /*", 10, true) + ". The hub doesn't retry"); got != "blocked: `rm -rf /*`. The hub doesn't retry" {
		t.Errorf("one line: %q", got)
	}
	got := tidyFull("reported: " + cutFull("line one\n- two", 5, false) + ". The hub doesn't retry")
	if got != "reported:\n\nline one\n- two\n\nThe hub doesn't retry" {
		t.Errorf("block: %q", got)
	}
	// The worker's own text is kept as it is: blank lines, and a paragraph starting ". ".
	own := "```\na\n\n\nb\n```\n\n. dots \n\nend"
	if got := tidyFull("reported: " + cutFull(own, 5, false) + ". Then"); got != "reported:\n\n"+own+"\n\nThen" {
		t.Errorf("own text changed: %q", got)
	}
}
