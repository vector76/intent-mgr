// Package guard is the command guard: a re-implementation of Jeffrey Emanuel's
// Destructive Command Guard (DCG, MIT licence; see DCG-LICENSE) inside the hub's binary.
package guard

// Verdict is the guard's decision on one command.
type Verdict struct {
	Allow   bool
	Rule    string // the rule that fired, e.g. core.filesystem:rm-rf-root
	Reason  string
	Instead string // a safer alternative, when there is one
}

// Ready reports whether the guard has rules to judge by. Until it does, the hub doesn't
// install it: a guard with no rules would block every shell command (it fails closed).
func Ready() bool { return false }

// Check decides on one shell command. With no rules, it fails closed.
func Check(command, tool string) Verdict {
	return Verdict{Rule: "guard.not-ready", Reason: "the command guard has no rules yet"}
}
