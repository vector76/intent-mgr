package kit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// W-G740's acceptance checks that need no Python: what imgr kit, land and sync do on their
// own, with no hub (the fixture's environment has no IMGR_URL or IMGR_TOKEN).

// A config that isn't valid JSON is reported by check (kit.py itself stops with a traceback
// there, since its library reads the config first).
func TestCheckReportsInvalidConfig(t *testing.T) {
	for _, separate := range []bool{false, true} {
		root, _, env := kitFixture(t, separate)
		wfile(root, "intent-kit/config.json", "{\"kit_version\": \"1\",\n \"layers\": [}\n")
		code, out := runGoTool(root, env, "kit", []string{"check"})
		want := "kit: PROBLEM: intent-kit/config.json is not valid JSON: Expecting value: line 2 column 13 (char 33)\n|"
		if code != 1 || out != want {
			t.Errorf("separate=%v: %d %q, want 1 %q", separate, code, out, want)
		}
	}
}

// retention reads and sets the user's own settings only: a project's settings are never
// changed, only reported.
func TestRetentionIsUserLevelOnly(t *testing.T) {
	for _, separate := range []bool{false, true} {
		root, home, env := kitFixture(t, separate)
		project := map[string]string{
			".claude/settings.json":       "{\"cleanupPeriodDays\": 5}\n",
			".claude/settings.local.json": "{\"other\": 1}\n",
		}
		for rel, text := range project {
			wfile(root, rel, text)
		}
		code, out := runGoTool(root, env, "kit", []string{"retention", "--set", "9999"})
		if code != 0 {
			t.Fatalf("retention --set: %d %s", code, out)
		}
		user, err := os.ReadFile(filepath.Join(home, ".claude", "settings.json"))
		if err != nil || string(user) != "{\n  \"cleanupPeriodDays\": 9999\n}\n" {
			t.Errorf("the user's settings: %q, %v", user, err)
		}
		for rel, text := range project {
			if got := readStr(root, rel); got != text {
				t.Errorf("%s was changed: %q", rel, got)
			}
		}
		code, out = runGoTool(root, env, "kit", []string{"retention"})
		if code != 0 || !strings.Contains(out, "9999 days (cleanupPeriodDays in "+filepath.Join(home, ".claude", "settings.json")+")") ||
			!strings.Contains(out, ".claude/settings.json sets cleanupPeriodDays too. Take it out") {
			t.Errorf("retention: %d %q", code, out)
		}
		if strings.Contains(out, "settings.local.json") {
			t.Errorf("a project file that doesn't set it is named: %q", out)
		}
	}
}

func refOf(t *testing.T, repo, ref string) string {
	return strings.TrimSpace(sh(t, repo, nil, "rev-parse", ref))
}

// branchFixture is a fixture with a worktree of the kit's repository on branch b, holding one
// commit of its own, with main moved on by one commit.
func branchFixture(t *testing.T, separate bool, branchFile, branchText, mainFile, mainText string) (root, wt string, env []string) {
	root, _, env = kitFixture(t, separate)
	repo := kitRepo(root, separate)
	wfile(repo, ".git/info/exclude", "/.wt/\n")
	wt = filepath.Join(repo, ".wt", "b")
	sh(t, repo, gitEnv(root), "worktree", "add", "-q", "-b", "b", wt)
	wfile(wt, kitRel(separate, branchFile), branchText)
	sh(t, wt, gitEnv(root), "add", "-A")
	sh(t, wt, gitEnv(root), "commit", "-q", "-m", "on b")
	wfile(repo, kitRel(separate, mainFile), mainText)
	sh(t, repo, gitEnv(root), "add", "-A")
	sh(t, repo, gitEnv(root), "commit", "-q", "-m", "on main")
	return root, wt, env
}

// Landing rebases the branch onto main and fast-forwards main: no merge commit.
func TestLandIsLinear(t *testing.T) {
	for _, separate := range []bool{false, true} {
		root, wt, env := branchFixture(t, separate, "research/b.md", "b\n", "research/m.md", "m\n")
		repo := kitRepo(root, separate)
		oldMain := refOf(t, repo, "main")
		code, out := runGoTool(root, env, "land", []string{"b"})
		if code != 0 {
			t.Fatalf("separate=%v: land: %d %s", separate, code, out)
		}
		if refOf(t, repo, "main") != refOf(t, repo, "b") {
			t.Errorf("main isn't the branch's tip")
		}
		if n := strings.TrimSpace(sh(t, repo, nil, "rev-list", "--count", "--merges", "main")); n != "0" {
			t.Errorf("main has %s merge commit(s)", n)
		}
		if p := strings.TrimSpace(sh(t, repo, nil, "rev-parse", "main~1")); p != oldMain {
			t.Errorf("the branch's commit isn't on top of the old main")
		}
		if st := strings.TrimSpace(sh(t, wt, nil, "status", "--porcelain")); st != "" {
			t.Errorf("the worktree isn't clean: %s", st)
		}
	}
}

// Landing refuses, changing nothing, when the combined result would use an identifier twice.
func TestLandRefusesDuplicateID(t *testing.T) {
	for _, separate := range []bool{false, true} {
		root, wt, env := branchFixture(t, separate, "plan/decisions/D-CCCC-one.md", "---\nid: D-CCCC\n---\n",
			"plan/decisions/D-CCCC-two.md", "---\nid: D-CCCC\n---\n")
		repo := kitRepo(root, separate)
		main, b := refOf(t, repo, "main"), refOf(t, repo, "b")
		code, out := runGoTool(root, env, "land", []string{"b"})
		if code != 1 || !strings.Contains(out, "land: FAILED: landing would use an identifier twice; nothing was changed.") ||
			!strings.Contains(out, "D-CCCC is used more than once in main with b") {
			t.Errorf("separate=%v: land: %d %s", separate, code, out)
		}
		if refOf(t, repo, "main") != main || refOf(t, repo, "b") != b {
			t.Errorf("a branch moved")
		}
		if st := strings.TrimSpace(sh(t, wt, nil, "status", "--porcelain")) + strings.TrimSpace(sh(t, repo, nil, "status", "--porcelain")); st != "" {
			t.Errorf("a checkout changed: %s", st)
		}
	}
}

// Syncing changes nothing on a conflict, and says so.
func TestSyncChangesNothingOnConflict(t *testing.T) {
	for _, separate := range []bool{false, true} {
		root, wt, env := branchFixture(t, separate, "intent/vision.md", "# Vision\n\nB's.\n", "intent/vision.md", "# Vision\n\nMain's.\n")
		repo := kitRepo(root, separate)
		wfile(wt, kitRel(separate, "research/wip.md"), "uncommitted\n")
		b := refOf(t, repo, "b")
		code, out := runGoTool(wt, env, "sync", nil)
		if code != 1 || !strings.Contains(out, "sync: FAILED: b conflicts with main in:\n  "+kitRel(separate, "intent/vision.md")+
			"\nNothing was changed. Resolve by hand, or ask the owner.") {
			t.Errorf("separate=%v: sync: %d %s", separate, code, out)
		}
		if refOf(t, repo, "b") != b {
			t.Errorf("the branch moved")
		}
		if readStr(wt, kitRel(separate, "intent/vision.md")) != "# Vision\n\nB's.\n" || readStr(wt, kitRel(separate, "research/wip.md")) != "uncommitted\n" {
			t.Errorf("the worktree's files changed")
		}
		gitDir := strings.TrimSpace(sh(t, wt, nil, "rev-parse", "--git-dir"))
		if !filepath.IsAbs(gitDir) {
			gitDir = filepath.Join(wt, gitDir)
		}
		if exists(filepath.Join(gitDir, "rebase-merge")) || exists(filepath.Join(gitDir, "rebase-apply")) {
			t.Errorf("a rebase was left in progress")
		}
	}
}

// Inside a run the hub started, only what changes nothing may run.
func TestWritesInRun(t *testing.T) {
	kitCases := map[string]bool{
		"": false, "check": false, "help": false, "--help": false, "retention": false, "retention --set 9999": true,
		"retention --s=5": true, "attribute X": false, "attribute X --apply": true, "attribute X --ap": true, "render --help": false, "cite -h": false,
		"uninstall": false, "uninstall --apply": true, "render": true, "cite s --msg 1 --keys layers": true,
	}
	for line, want := range kitCases {
		if got := KitWrites(strings.Fields(line)); got != want {
			t.Errorf("imgr kit %s: writes %v, want %v", line, got, want)
		}
	}
	for line, want := range map[string]bool{"": true, "b": true, "b --dry-run": false, "--dry": false, "--help": false, "b --no-push": true} {
		if got := LandWrites(strings.Fields(line)); got != want {
			t.Errorf("imgr land %s: writes %v, want %v", line, got, want)
		}
	}
	for line, want := range map[string]bool{"": true, "--quiet": true, "--help": false} {
		if got := SyncWrites(strings.Fields(line)); got != want {
			t.Errorf("imgr sync %s: writes %v, want %v", line, got, want)
		}
	}
}
