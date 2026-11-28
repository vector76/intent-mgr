package guard

import (
	"sync"
	"time"
)

var packEngines sync.Map // pack id -> *Engine

// PackCheck runs the whole pipeline with one pack on its own and reports the first rule of
// it that matches, at any severity: what DCG's pack-level tests check (Pack::check, which
// there includes the pack's own argument parsers). Windows packs are applied as on Windows.
func (e *Engine) PackCheck(packID, cmd string) (Result, bool) {
	v, ok := packEngines.Load(packID)
	if !ok {
		pe, err := NewEngine([]string{packID}, true)
		if err != nil {
			return allow, false
		}
		v, _ = packEngines.LoadOrStore(packID, pe)
	}
	pe := v.(*Engine)
	c := &evalCtx{e: pe, deadline: time.Now().Add(pe.Timeout), anySeverity: true}
	r := c.eval(cmd, Posix, 0)
	if r.Decision == Denied && r.Pack == packID {
		return r, true
	}
	if c.unverified != "" {
		return Result{Decision: Unverified, Rule: "guard.unverifiable", Reason: c.unverified}, true
	}
	return allow, false
}

// SafeMatches reports whether any of a pack's safe patterns matches the command.
func (e *Engine) SafeMatches(packID, cmd string) bool {
	pk := e.byID[packID]
	if pk == nil {
		return false
	}
	c := &evalCtx{e: e}
	for _, r := range pk.safe {
		if c.match(r, cmd) {
			return true
		}
	}
	return false
}

// AnyMatches reports whether any safe or destructive regex of the pack matches.
func (e *Engine) AnyMatches(packID, cmd string) bool {
	pk := e.byID[packID]
	if pk == nil {
		return false
	}
	c := &evalCtx{e: e}
	for _, r := range append(append([]*crule{}, pk.safe...), pk.destr...) {
		if !r.Semantic && c.match(r, cmd) {
			return true
		}
	}
	return false
}
