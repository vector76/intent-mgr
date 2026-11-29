// Package kit is intent-kit's core in Go: the kit's layout and config, identifiers, and the
// entries and document commits that the kit's entry.py makes (R-PJP0, D-F3Z4). It works
// locally, with no hub, and writes what entry.py writes on the same input (I-GWQ9): the same
// files, the same commits and the same messages, refusals included.
package kit

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// Kit is one checkout's intent-kit, found as kitlib.py finds it.
type Kit struct {
	Home     string // the kit folder (KIT_HOME)
	Repo     string // the checkout whose repository holds the kit (REPO; may be a worktree)
	Separate bool   // the kit is a repository of its own inside the project folder
	Project  string // the project folder (CLAUDE.md, .claude/)
	KitDir   string // the kit folder relative to Repo: "intent-kit", or "." when separate
	KitName  string // the kit folder relative to the project folder
	Main     string // the main checkout of Repo's repository
	Cfg      Config
	env      []string
}

// Config is the kit's config.json, over kitlib's defaults. Only what the core uses is typed;
// Raw keeps the rest.
type Config struct {
	MainBranch string
	Layers     []string
	Raw        map[string]any
}

// failure is a refusal, printed as entry.py prints one ("entry: FAILED: ..."), unless
// whole is set, when the message is printed as it is (kitlib's own "kit: FAILED: ...").
type failure struct {
	msg   string
	whole bool
}

func (f *failure) Error() string { return f.msg }

func failf(format string, a ...any) error { return &failure{msg: fmt.Sprintf(format, a...)} }

// isKitFolder says whether dir looks like an intent-kit folder.
func isKitFolder(dir string) bool {
	for _, f := range []string{"METHOD-RULES.md", filepath.Join("tools", "entry.py"), filepath.Join("tools", "kitlib.py")} {
		if isFile(filepath.Join(dir, f)) {
			return true
		}
	}
	// a config.json alone could be anything's: the kit's names its kit_version
	data, err := os.ReadFile(filepath.Join(dir, "config.json"))
	return err == nil && strings.Contains(string(data), `"kit_version"`)
}

var importLineRe = regexp.MustCompile(`(?m)^@([^\s/\\]+)/METHOD-RULES\.md\s*$`)

// Find is the kit folder for a directory: the kit folder in it (intent-kit/, or the folder
// its CLAUDE.md imports METHOD-RULES.md from), or the directory itself if it is a kit
// folder, or the same for the nearest folder above it.
func Find(start string) (string, error) {
	dir, err := filepath.Abs(start)
	if err != nil {
		return "", err
	}
	for {
		if isKitFolder(filepath.Join(dir, "intent-kit")) {
			return filepath.Join(dir, "intent-kit"), nil
		}
		if data, err := os.ReadFile(filepath.Join(dir, "CLAUDE.md")); err == nil {
			if m := importLineRe.FindSubmatch(data); m != nil && isKitFolder(filepath.Join(dir, string(m[1]))) {
				return filepath.Join(dir, string(m[1])), nil
			}
		}
		if isKitFolder(dir) && (isDir(filepath.Join(dir, "intent")) || isDir(filepath.Join(dir, "plan"))) {
			return dir, nil
		}
		up := filepath.Dir(dir)
		if up == dir {
			return "", errors.New("no intent-kit here: run this in a project that has one")
		}
		dir = up
	}
}

func isDir(p string) bool {
	st, err := os.Stat(p)
	return err == nil && st.IsDir()
}

func isFile(p string) bool {
	st, err := os.Stat(p)
	return err == nil && !st.IsDir()
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// resolve makes a path absolute and clean, symbolic links followed where they can be.
func resolve(p string) string {
	p = filepath.Clean(filepath.FromSlash(p))
	if abs, err := filepath.Abs(p); err == nil {
		p = abs
	}
	if r, err := filepath.EvalSymlinks(p); err == nil {
		p = r
	}
	return p
}

func samePath(a, b string) bool { return strings.EqualFold(resolve(a), resolve(b)) }

// Open reads the kit in the folder home, with env as the environment its git commands
// run in (and where it finds the session for the Session line).
func Open(home string, env []string) (*Kit, error) {
	k := &Kit{Home: resolve(home), env: env}
	top := ""
	if r := k.git(k.Home, nil, "rev-parse", "--show-toplevel"); r.ok() {
		top = strings.TrimSpace(r.stdout)
	}
	if top != "" {
		k.Repo = resolve(top)
	} else {
		k.Repo = filepath.Dir(k.Home)
	}
	k.Separate = samePath(k.Repo, k.Home)
	if k.Separate {
		k.Project = filepath.Dir(k.Home)
		k.KitDir = "."
		k.KitName = filepath.Base(k.Home)
	} else {
		k.Project = k.Repo
		rel, err := filepath.Rel(k.Repo, k.Home)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			rel = "intent-kit"
		}
		k.KitDir = filepath.ToSlash(rel)
		k.KitName = k.KitDir
	}
	k.Main = k.Repo
	if r := k.git(k.Repo, nil, "rev-parse", "--path-format=absolute", "--git-common-dir"); r.ok() && strings.TrimSpace(r.stdout) != "" {
		k.Main = filepath.Dir(resolve(strings.TrimSpace(r.stdout)))
	}
	cfg, err := k.loadConfig()
	if err != nil {
		return nil, err
	}
	if err := checkVersion(k.shown(k.configName()), cfg.Raw); err != nil {
		return nil, err // R-NWN9: written by a newer imgr; change nothing
	}
	k.Cfg = cfg
	return k, nil
}

// kp is a repo-relative path inside the kit folder.
func (k *Kit) kp(rel string) string {
	if k.Separate {
		return rel
	}
	return k.KitDir + "/" + rel
}

// pp is a path inside the kit folder relative to the project folder.
func (k *Kit) pp(rel string) string { return k.KitName + "/" + rel }

// shown is a repo-relative path inside the kit folder as it reads from the project folder.
func (k *Kit) shown(rel string) string {
	if k.Separate {
		return k.pp(rel)
	}
	return rel
}

// repoRel takes a path given on the command line as repo-relative; one relative to the
// project folder is taken as such too, when the kit is its own repository.
func (k *Kit) repoRel(p string) string {
	if k.Separate && strings.HasPrefix(p, k.KitName+"/") {
		return p[len(k.KitName)+1:]
	}
	return p
}

func (k *Kit) configName() string { return k.kp("config.json") }
func (k *Kit) toolsRel() string   { return k.pp("tools") }

// abs is a repo-relative path in this checkout.
func (k *Kit) abs(rel string) string { return filepath.Join(k.Repo, filepath.FromSlash(rel)) }

func (k *Kit) loadConfig() (Config, error) {
	c := Config{MainBranch: "main", Raw: map[string]any{}}
	for _, base := range []string{k.Repo, k.Main} {
		p := filepath.Join(base, filepath.FromSlash(k.configName()))
		if !isFile(p) {
			continue
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return c, err
		}
		if err := json.Unmarshal(data, &c.Raw); err != nil {
			return c, fmt.Errorf("%s: %v", k.shown(k.configName()), err)
		}
		break
	}
	if v, ok := c.Raw["main_branch"].(string); ok {
		c.MainBranch = v
	}
	if l, ok := c.Raw["layers"].([]any); ok {
		for _, x := range l {
			if s, ok := x.(string); ok {
				c.Layers = append(c.Layers, s)
			}
		}
	}
	return c, nil
}

// kindSpec is one kind of entry: its repo-relative folder, its identifier's prefix, and
// whether an entry is a folder (an experiment's README.md) rather than a file.
type kindSpec struct {
	name, folder, prefix string
	isDir                bool
}

var baseKinds = []kindSpec{{"intent", "intent/log", "I", false}, {"decision", "plan/decisions", "D", false}, {"lesson", "plan/lessons", "L", false}}

var layerKinds = map[string]kindSpec{
	"research":    {"research", "research", "N", false},
	"concepts":    {"concept", "concepts", "C", false},
	"experiments": {"experiment", "experiments", "E", true},
}

// kinds are the kinds of entry this kit has, in kitlib's order.
func (k *Kit) kinds() []kindSpec {
	out := append([]kindSpec(nil), baseKinds...)
	for _, layer := range k.Cfg.Layers {
		if s, ok := layerKinds[layer]; ok {
			replaced := false
			for i := range out {
				if out[i].name == s.name {
					out[i], replaced = s, true
				}
			}
			if !replaced {
				out = append(out, s)
			}
		}
	}
	for i := range out {
		out[i].folder = k.kp(out[i].folder)
	}
	return out
}

func (k *Kit) kind(name string) (kindSpec, bool) {
	for _, s := range k.kinds() {
		if s.name == name {
			return s, true
		}
	}
	return kindSpec{}, false
}

// docs are the current-view documents, repo-relative.
func (k *Kit) docs() []string {
	rules := "CLAUDE.md"
	if k.Separate {
		rules = k.kp("PROJECT-RULES.md")
	}
	return []string{k.kp("intent/vision.md"), k.kp("plan"), k.configName(), rules, k.kp("METHOD-RULES.md")}
}

func (k *Kit) currentBranch(dir string) string {
	return strings.TrimSpace(k.git(dir, nil, "symbolic-ref", "--short", "-q", "HEAD").stdout)
}

func envGet(env []string, key string) string {
	v := ""
	for _, kv := range env {
		if name, val, ok := strings.Cut(kv, "="); ok && strings.EqualFold(name, key) {
			v = val
		}
	}
	return v
}

// sessionID is this session's id: Claude Code's own variable, else the checkout's session file.
func (k *Kit) sessionID() string {
	if sid := strings.TrimSpace(envGet(k.env, "CLAUDE_CODE_SESSION_ID")); sid != "" {
		return sid
	}
	data, err := os.ReadFile(filepath.Join(k.Repo, filepath.FromSlash(k.kp(".state/current-session"))))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(universal(data))
}

// withTrailer adds this session's Session line to a commit message.
func (k *Kit) withTrailer(msg string) string {
	sid := k.sessionID()
	if sid != "" && !strings.Contains(msg, "Session: "+sid) {
		msg = pyRStrip(msg) + "\n\nSession: " + sid + "\n"
	}
	return msg
}

// myName is the name of the person working in this clone, or "".
func (k *Kit) myName() string {
	return strings.TrimSpace(k.git(k.Main, nil, "config", "--get", "intent-kit.name").stdout)
}
