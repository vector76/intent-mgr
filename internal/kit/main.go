package kit

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode/utf8"
)

// EntryHelp is imgr entry's help: entry.py's command line, as a local imgr command.
const EntryHelp = `imgr entry: add entries to the record of intent and the plan, and commit the
current-view documents, on the branch you're working on. It works locally: no hub is needed.

  imgr entry decision   --slug short-name --file draft.md [-m "subject"] [--no-commit]
  imgr entry lesson     --slug short-name --file draft.md [-m "subject"]
  imgr entry intent     --slug short-name --file draft.md [-m "subject"] [--no-commit]
  imgr entry research | concept | experiment ...   (when those layers are on)
  imgr entry docs -m "what changed" [--entry PATH ... | --entries-only | --no-entries]
  imgr entry id R       a new identifier, for a requirement written by hand
  imgr entry duplicates identifiers used more than once, in this checkout and on main

Options:
  --slug NAME        the entry's short name: lowercase letters, digits and hyphens
  --file PATH        draft with {ID} where the identifier goes
  -m, --message TEXT commit subject; {ID} is filled in
  --no-commit        intent, decision: write and check the entry, but leave it for docs to
                     commit with the documents
  --entry PATH       docs: commit only these waiting intent entries and decisions
                     (repeatable; default: every one waiting)
  --entries-only     docs: commit the waiting intent entries and decisions, not the documents
  --no-entries       docs: commit the documents only, leaving any waiting entries out
  --redact-secrets   the owner says: replace what looks like a secret with [REDACTED:<hash>]
  --keep-secrets     the owner says: what looks like a secret isn't one, or may be committed

It does what the kit's entry.py does, with the same files, commits and messages: the kit is
found from the current folder (intent-kit/ in it or above it, or the kit folder itself),
in either layout, the kit tracked by the project's repository or a repository of its own.
Exit code 0 means done, 1 that it refused (the reason is printed), 2 a wrong command line.
`

type usageErr struct{ msg string }

func (e usageErr) Error() string { return e.msg }

type entryArgs struct {
	kind, slug, file, message        string
	hasMessage                       bool
	noCommit, entriesOnly, noEntries bool
	entries                          []string
	hasEntry                         bool
	secrets                          Secrets
	secretsSet                       string
	positional                       []string
}

var longOpts = []string{"slug", "file", "message", "no-commit", "entry", "entries-only", "no-entries", "redact-secrets", "keep-secrets", "help"}

func takesValue(o string) bool { return o == "slug" || o == "file" || o == "message" || o == "entry" }

// parseEntryArgs reads entry.py's command line as argparse does (long options may be
// shortened to any unambiguous prefix, and given as --opt=value).
func parseEntryArgs(args []string) (entryArgs, error) {
	a := entryArgs{secrets: SecretsStop}
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			a.positional = append(a.positional, args[i+1:]...)
			break
		}
		name, val, hasVal := "", "", false
		switch {
		case arg == "-h":
			name = "help"
		case arg == "-m":
			name = "message"
		case strings.HasPrefix(arg, "-m") && !strings.HasPrefix(arg, "--"):
			name, val, hasVal = "message", arg[2:], true
		case strings.HasPrefix(arg, "--") && len(arg) > 2:
			n, v, ok := strings.Cut(arg[2:], "=")
			var hits []string
			for _, o := range longOpts {
				if o == n {
					hits = []string{o}
					break
				}
				if strings.HasPrefix(o, n) {
					hits = append(hits, o)
				}
			}
			if len(hits) == 0 {
				return a, usageErr{"unrecognized arguments: " + arg}
			}
			if len(hits) > 1 {
				return a, usageErr{fmt.Sprintf("ambiguous option: --%s could match %s", n, "--"+strings.Join(hits, ", --"))}
			}
			name, val, hasVal = hits[0], v, ok
		case strings.HasPrefix(arg, "-") && arg != "-":
			return a, usageErr{"unrecognized arguments: " + arg}
		default:
			a.positional = append(a.positional, arg)
			continue
		}
		if takesValue(name) {
			if !hasVal {
				if i+1 >= len(args) || (strings.HasPrefix(args[i+1], "-") && args[i+1] != "-") {
					return a, usageErr{"argument --" + name + ": expected one argument"}
				}
				i++
				val = args[i]
			}
		} else if hasVal {
			return a, usageErr{"argument --" + name + ": ignored explicit argument '" + val + "'"}
		}
		switch name {
		case "help":
			return a, errHelp
		case "slug":
			a.slug = val
		case "file":
			a.file = val
		case "message":
			a.message, a.hasMessage = val, true
		case "entry":
			a.entries, a.hasEntry = append(a.entries, val), true
		case "no-commit":
			a.noCommit = true
		case "entries-only":
			a.entriesOnly = true
		case "no-entries":
			a.noEntries = true
		case "redact-secrets", "keep-secrets":
			if a.secretsSet != "" && a.secretsSet != name {
				return a, usageErr{"argument --" + name + ": not allowed with argument --" + a.secretsSet}
			}
			a.secretsSet = name
			a.secrets = SecretsRedact
			if name == "keep-secrets" {
				a.secrets = SecretsKeep
			}
		}
	}
	return a, nil
}

var errHelp = errors.New("help")

var prefixRe = regexp.MustCompile(`^[A-Z]$`)

// Main is imgr entry, run from the current folder with the process's environment.
func Main(args []string) int {
	dir, err := os.Getwd()
	if err != nil {
		fmt.Fprintln(os.Stderr, "imgr entry: "+err.Error())
		return 1
	}
	return Run(dir, os.Environ(), args, os.Stdout, os.Stderr)
}

// Run is imgr entry (entry.py's command line) for the kit found from dir, with env as the
// environment: what it prints goes to stdout, a refusal to stderr. It returns the exit code.
func Run(dir string, env []string, args []string, stdout, stderr io.Writer) int {
	code, err := run(dir, env, args, stdout)
	var f *failure
	var u usageErr
	switch {
	case err == nil:
		return code
	case errors.Is(err, errHelp):
		fmt.Fprint(stdout, EntryHelp)
		return 0
	case errors.As(err, &u):
		fmt.Fprintln(stderr, "imgr entry: error: "+u.msg)
		fmt.Fprintln(stderr, "Run 'imgr entry --help' for the command line.")
		return 2
	case errors.As(err, &f) && f.whole:
		fmt.Fprintln(stderr, f.msg)
	case errors.As(err, &f):
		fmt.Fprintf(stderr, "%s: FAILED: %s\n", tool, f.msg)
	default:
		fmt.Fprintf(stderr, "%s: FAILED: %s\n", tool, err.Error())
	}
	return 1
}

func run(dir string, env []string, args []string, out io.Writer) (int, error) {
	if len(args) == 0 {
		return 2, usageErr{"the following arguments are required: kind"}
	}
	if args[0] == "--help" || args[0] == "-h" || args[0] == "help" {
		return 0, errHelp
	}
	home, err := Find(dir)
	if err != nil {
		return 1, &failure{msg: "imgr entry: " + err.Error(), whole: true}
	}
	k, err := Open(home, env)
	if err != nil {
		return 1, err
	}
	switch args[0] {
	case "id":
		if len(args) == 2 && (args[1] == "-h" || args[1] == "--help") {
			return 0, errHelp
		}
		if len(args) != 2 {
			return 2, usageErr{"imgr entry id takes one prefix: R for a requirement, or any entry kind's prefix"}
		}
		prefix := strings.ToUpper(args[1])
		if !prefixRe.MatchString(prefix) {
			return 1, failf("a prefix is one letter (R, I, D, L, ...)")
		}
		id, err := k.NewID(prefix)
		if err != nil {
			return 1, err
		}
		fmt.Fprintln(out, id)
		return 0, nil
	case "duplicates":
		if len(args) > 1 {
			return 2, usageErr{"imgr entry duplicates takes no arguments"}
		}
		problems := k.DuplicateProblems()
		if len(problems) == 0 {
			fmt.Fprintf(out, "%s: no identifier is used more than once\n", tool)
			return 0, nil
		}
		for _, p := range problems {
			fmt.Fprintf(out, "%s: PROBLEM: %s\n", tool, p)
		}
		return 1, nil
	}
	a, err := parseEntryArgs(args)
	if err != nil {
		return 2, err
	}
	if len(a.positional) != 1 {
		if len(a.positional) == 0 {
			return 2, usageErr{"the following arguments are required: kind"}
		}
		return 2, usageErr{"unrecognized arguments: " + strings.Join(a.positional[1:], " ")}
	}
	a.kind = a.positional[0]
	var names []string
	for _, s := range k.kinds() {
		names = append(names, s.name)
	}
	if _, ok := k.kind(a.kind); !ok && a.kind != "docs" {
		return 2, usageErr{fmt.Sprintf("argument kind: invalid choice: '%s' (choose from docs, %s)", a.kind, strings.Join(names, ", "))}
	}
	if a.kind == "docs" {
		if a.secrets == SecretsRedact {
			return 1, failf("--redact-secrets is for entries; edit a secret out of a document yourself")
		}
		if a.noCommit {
			return 1, failf("--no-commit is for intent entries and decisions")
		}
		if a.noEntries && (a.hasEntry || a.entriesOnly) {
			return 1, failf("--no-entries leaves the entries out; --entry and --entries-only put them in")
		}
		o := DocsOptions{Subject: a.message, Secrets: a.secrets, Entries: a.entries, AllEntries: !a.hasEntry && !a.noEntries, EntriesOnly: a.entriesOnly}
		if a.noEntries {
			o.Entries = nil
		}
		return 0, k.Docs(out, o)
	}
	if a.hasEntry || a.entriesOnly || a.noEntries {
		return 1, failf("--entry, --entries-only and --no-entries are for docs")
	}
	if a.noCommit && !contains(waitingKinds, a.kind) {
		return 1, failf("--no-commit is for intent entries and decisions")
	}
	if a.slug == "" || a.file == "" {
		return 1, failf("an entry needs --slug and --file")
	}
	file := a.file
	if !filepath.IsAbs(file) {
		file = filepath.Join(dir, file)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return 1, failf("can't read the draft %s: %v", a.file, err)
	}
	draft := universal(data)
	if !utf8.ValidString(draft) {
		return 1, failf("the draft %s isn't UTF-8", a.file)
	}
	if !strings.Contains(draft, "{ID}") {
		return 1, failf("the draft has no {ID} placeholder")
	}
	if draft, err = k.withAttribution(a.kind, draft); err != nil {
		return 1, err
	}
	subject := a.message
	if subject == "" {
		subject = "Add {ID}: " + a.slug
	}
	_, err = k.AddEntry(out, a.kind, a.slug, func(eid string) string { return strings.ReplaceAll(draft, "{ID}", eid) },
		subject, a.secrets, !a.noCommit)
	return 0, err
}
