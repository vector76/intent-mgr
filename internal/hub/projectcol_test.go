package hub

import (
	"net/http/httptest"
	"strings"
	"testing"
)

// R-X38C: the home page's table of work items shows the Project column only when the hub
// has two or more projects, decided from the project list each time the page renders.
func TestProjectColumnOnlyWithSeveralProjects(t *testing.T) {
	h := waitHub(t, "W-AAAA")
	home := func() string {
		rec := httptest.NewRecorder()
		h.uiPage("home")(rec, httptest.NewRequest("GET", "/", nil))
		return rec.Body.String()
	}
	const header = "<th>Title</th><th>Worker</th>"
	const cell = "<td>p</td>"

	one := home()
	mustHave(t, "home, one project", one, header, "W-AAAA")
	if strings.Contains(one, "<th>Project</th>") || strings.Contains(one, cell) {
		t.Errorf("one project, but the table has a Project column:\n%s", one)
	}

	if _, err := h.AddProject(t.TempDir(), "second"); err != nil {
		t.Fatal(err)
	}
	two := home()
	mustHave(t, "home, two projects", two, "<th>Title</th><th>Project</th><th>Worker</th>", cell)

	h.mu.Lock()
	h.st.Projects = h.st.Projects[:1]
	h.mu.Unlock()
	again := home()
	if strings.Contains(again, "<th>Project</th>") || strings.Contains(again, cell) {
		t.Errorf("back to one project, but the table still has a Project column")
	}
}
