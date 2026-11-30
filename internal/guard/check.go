// Package guard is the command guard: a re-implementation inside the hub's binary of Jeffrey
// Emanuel's Destructive Command Guard (DCG). Its rules are DCG's (package dcg); this package
// re-implements DCG's evaluation of them. Both are under DCG's license, rider included
// (dcg/LICENSE, dcg/NOTICE.md).
package guard

import "strings"

// Verdict is the guard's decision on one command.
type Verdict struct {
	Allow   bool
	Rule    string // the rule that fired, e.g. core.git:reset-hard
	Reason  string
	Instead string // a safer alternative, when there is one
}

// Ready reports whether the guard has rules to judge by. The hub installs the guard only
// when it does: a guard with no rules would block every shell command (it fails closed).
func Ready() bool {
	e, err := defaultEngine()
	return err == nil && len(e.packs) > 0
}

// Check decides on one shell command from the named tool (Bash or PowerShell). A command
// the guard can't finish analyzing is denied.
func Check(command, tool string) Verdict {
	return CheckIn(command, tool, "")
}

// CheckIn is Check for a command run in the folder dir, the session's working folder (the
// hook's cwd): a recursive delete of something inside it is allowed (projectScope).
func CheckIn(command, tool, dir string) Verdict {
	e, err := defaultEngine()
	if err != nil {
		return Verdict{Rule: "guard.no-rules", Reason: "the command guard's rules failed to load (" + err.Error() + ")"}
	}
	d := Posix
	if strings.EqualFold(tool, "PowerShell") {
		d = PowerShell
	}
	r := e.EvaluateIn(command, d, dir)
	if r.Decision == Allowed {
		return Verdict{Allow: true}
	}
	v := Verdict{Rule: r.RuleID(), Reason: r.Reason}
	if len(r.Instead) > 0 {
		v.Instead = r.Instead[0]
	}
	return v
}
