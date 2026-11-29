package kit

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Secret detection, as the kit's record_secrets.py finds them. Its patterns are Python
// regular expressions; Go's engine has no lookaround, a repeat limit of 1000 and ASCII-only
// \b and \s, so the boundaries, Python's whitespace and the private key's long lazy middle
// are checked here by hand, to find what Python finds.

// pyIsSpace is Python's str.isspace, which its \s and str.strip() follow.
func pyIsSpace(r rune) bool {
	switch {
	case r == ' ' || (r >= '\t' && r <= '\r') || (r >= 0x1c && r <= 0x1f) || r == 0x85 || r == 0xa0:
		return true
	case r == 0x1680 || (r >= 0x2000 && r <= 0x200a) || r == 0x2028 || r == 0x2029 || r == 0x202f || r == 0x205f || r == 0x3000:
		return true
	}
	return false
}

// pyWord is a character Python's \w matches in a str pattern.
func pyWord(r rune) bool { return r == '_' || unicode.IsLetter(r) || unicode.IsNumber(r) }

func pyStrip(s string) string  { return strings.TrimFunc(s, pyIsSpace) }
func pyRStrip(s string) string { return strings.TrimRightFunc(s, pyIsSpace) }

// pyS is Python's \s as a Go character class body (without the brackets).
const pyS = `\t\n\v\f\r \x{1c}-\x{1f}\x{85}\x{a0}\x{1680}\x{2000}-\x{200a}\x{2028}\x{2029}\x{202f}\x{205f}\x{3000}`

// boundaryAt is Python's \b at byte offset i of s.
func boundaryAt(s string, i int) bool {
	before, after := false, false
	if i > 0 {
		r, _ := utf8.DecodeLastRuneInString(s[:i])
		before = pyWord(r)
	}
	if i < len(s) {
		r, _ := utf8.DecodeRuneInString(s[i:])
		after = pyWord(r)
	}
	return before != after
}

type detector struct {
	kind       string
	rx         *regexp.Regexp
	group      int
	random     bool
	leadingB   bool // the pattern starts with \b
	trailingB  bool // the pattern ends with \b
	privateKey bool
}

const quote = `(?:\\?["'])?` // an optional quote, maybe JSON-escaped

var detectors = []detector{
	{kind: "private key", privateKey: true},
	{kind: "AWS access key", rx: regexp.MustCompile(`(?:AKIA|ASIA)[0-9A-Z]{16}`), leadingB: true, trailingB: true},
	{kind: "GitHub token", rx: regexp.MustCompile(`(?:gh[pousr]_[A-Za-z0-9]{36,255}|github_pat_[A-Za-z0-9_]{40,255})`), leadingB: true},
	{kind: "GitLab token", rx: regexp.MustCompile(`glpat-[A-Za-z0-9_-]{20,255}`), leadingB: true},
	{kind: "Slack token", rx: regexp.MustCompile(`xox[abposr]-[A-Za-z0-9-]{10,255}`), leadingB: true},
	{kind: "Stripe key", rx: regexp.MustCompile(`[rs]k_live_[A-Za-z0-9]{20,255}`), leadingB: true},
	{kind: "Anthropic key", rx: regexp.MustCompile(`sk-ant-[A-Za-z0-9_-]{20,255}`), leadingB: true},
	// sk-(?!ant-): the lookahead is checked by hand
	{kind: "API key (sk-)", rx: regexp.MustCompile(`sk-(?:proj-)?[A-Za-z0-9_-]{32,255}`), leadingB: true},
	{kind: "Google API key", rx: regexp.MustCompile(`AIza[0-9A-Za-z_-]{35}`), leadingB: true},
	{kind: "JWT", rx: regexp.MustCompile(`eyJ[A-Za-z0-9_-]{8,}\.eyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}`), leadingB: true},
	{kind: "password in a URL", rx: regexp.MustCompile(`[a-z][a-z0-9+.-]{1,20}://[^` + pyS + `/:@"'\\]{1,64}:([^` + pyS + `/@"'\\]{6,128})@`),
		group: 1, random: true, leadingB: true},
	{kind: "assigned secret", rx: regexp.MustCompile(`(?i)(?:password|passwd|secret|api[_-]?key|access[_-]?key|auth[_-]?token|token)` + quote +
		`[` + pyS + `]*[:=][` + pyS + `]*` + quote + `([A-Za-z0-9_\-+/=!#$%^&*.~]{12,128})`), group: 1, random: true, leadingB: true},
}

var placeholders = []string{"example", "xxxx", "your", "placeholder", "changeme", "dummy", "redacted", "****"}

var (
	hasLetterRe = regexp.MustCompile(`[A-Za-z]`)
	// Python's \d is any decimal digit
	hasDigit = func(s string) bool { return strings.IndexFunc(s, unicode.IsDigit) >= 0 }
)

func randomLooking(s string) bool {
	low := strings.ToLower(s)
	for _, p := range placeholders {
		if strings.Contains(low, p) {
			return false
		}
	}
	if !hasLetterRe.MatchString(s) || !hasDigit(s) {
		return false
	}
	counts := map[rune]int{}
	n := 0
	for _, r := range s {
		counts[r]++
		n++
	}
	keys := make([]rune, 0, len(counts))
	for r := range counts {
		keys = append(keys, r)
	}
	sort.Slice(keys, func(i, j int) bool { return keys[i] < keys[j] })
	entropy := 0.0
	for _, r := range keys {
		p := float64(counts[r]) / float64(n)
		entropy -= p * math.Log2(p)
	}
	return entropy >= 3.0
}

// secretHit is one likely secret: its kind, its text, and its byte offsets.
type secretHit struct {
	kind, s    string
	start, end int
}

var (
	pkBeginRe = regexp.MustCompile(`-----BEGIN [A-Z0-9 ]{0,40}PRIVATE KEY-----`)
	pkEndRe   = regexp.MustCompile(`^-----END [A-Z0-9 ]{0,40}PRIVATE KEY-----`)
)

// privateKeys finds what -----BEGIN [A-Z0-9 ]{0,40}PRIVATE KEY-----[\s\S]{20,10000}?-----END
// [A-Z0-9 ]{0,40}PRIVATE KEY----- finds: the shortest key body of 20 to 10,000 characters.
func privateKeys(text string) []secretHit {
	var out []secretHit
	pos := 0
	for pos <= len(text) {
		loc := pkBeginRe.FindStringIndex(text[pos:])
		if loc == nil {
			break
		}
		start, bodyStart := pos+loc[0], pos+loc[1]
		found := false
		chars, i := 0, bodyStart
		for i <= len(text) && chars <= 10000 {
			if chars >= 20 {
				if m := pkEndRe.FindStringIndex(text[i:]); m != nil {
					out = append(out, secretHit{"private key", text[start : i+m[1]], start, i + m[1]})
					pos, found = i+m[1], true
					break
				}
			}
			if i == len(text) {
				break
			}
			_, w := utf8.DecodeRuneInString(text[i:])
			i += w
			chars++
		}
		if !found {
			_, w := utf8.DecodeRuneInString(text[start:])
			pos = start + w
		}
	}
	return out
}

// matches is a detector's re.finditer: non-overlapping, left to right, with its \b checked
// as Python checks it.
func (d detector) matches(text string) []secretHit {
	if d.privateKey {
		return privateKeys(text)
	}
	var out []secretHit
	pos := 0
	for pos <= len(text) {
		m := d.rx.FindStringSubmatchIndex(text[pos:])
		if m == nil {
			break
		}
		s, e := pos+m[0], pos+m[1]
		good := (!d.leadingB || boundaryAt(text, s)) && (!d.trailingB || boundaryAt(text, e))
		if good && d.kind == "API key (sk-)" && strings.HasPrefix(text[s+3:], "ant-") {
			good = false
		}
		// (a trailing \b needs no retry at a shorter length: that pattern's length is fixed)
		if !good {
			_, w := utf8.DecodeRuneInString(text[s:])
			if w == 0 {
				w = 1
			}
			pos = s + w
			continue
		}
		gs, ge := pos+m[2*d.group], pos+m[2*d.group+1]
		if m[2*d.group] >= 0 {
			out = append(out, secretHit{d.kind, text[gs:ge], gs, ge})
		}
		if e == s {
			e++
		}
		pos = e
	}
	return out
}

// findSecrets is record_secrets.find: each likely secret in text, without overlaps.
func findSecrets(text string) []secretHit {
	type hit struct {
		secretHit
		chars int
	}
	var hits []hit
	for _, d := range detectors {
		for _, h := range d.matches(text) {
			if h.s != "" && (!d.random || randomLooking(h.s)) {
				hits = append(hits, hit{h, utf8.RuneCountInString(h.s)})
			}
		}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].start != hits[j].start {
			return hits[i].start < hits[j].start
		}
		return hits[i].chars > hits[j].chars
	})
	var out []secretHit
	last := -1
	for _, h := range hits {
		if h.start >= last {
			out = append(out, h.secretHit)
			last = h.end
		}
	}
	return out
}

func sha(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

func firstRunes(s string, n int) string {
	i := 0
	for j := range s {
		if i == n {
			return s[:j]
		}
		i++
	}
	return s
}

func maskSecret(kind, s string) string {
	if kind == "private key" {
		parts := strings.Split(s, "-----")
		head := ""
		if len(parts) > 1 {
			head = parts[1]
		}
		return fmt.Sprintf("%s (%d chars)", firstRunes(head, 40), utf8.RuneCountInString(s))
	}
	return fmt.Sprintf("%s... (%d chars)", firstRunes(s, 4), utf8.RuneCountInString(s))
}

func redactTag(h string) string { return "[REDACTED:" + h[:12] + "]" }

// redactSecrets replaces every detected secret whose hash is in targets.
func redactSecrets(text string, targets map[string]bool) (string, int) {
	if len(targets) == 0 {
		return text, 0
	}
	found := findSecrets(text)
	n := 0
	for i := len(found) - 1; i >= 0; i-- {
		h := sha(found[i].s)
		if targets[h] {
			text = text[:found[i].start] + redactTag(h) + text[found[i].end:]
			n++
		}
	}
	return text, n
}

func hashesIn(path string) map[string]bool {
	out := map[string]bool{}
	data, err := os.ReadFile(path)
	if err != nil {
		return out
	}
	for _, ln := range strings.Split(universal(data), "\n") {
		if ln = pyStrip(ln); ln != "" {
			out[ln] = true
		}
	}
	return out
}

// secretsIn are the likely secrets in text that the owner hasn't said to ignore.
func (k *Kit) secretsIn(text string) []secretHit {
	ignored := hashesIn(filepath.Join(k.Main, filepath.FromSlash(k.kp("record")), "secrets-ignored.txt"))
	var out []secretHit
	for _, h := range findSecrets(text) {
		if !ignored[sha(h.s)] {
			out = append(out, h)
		}
	}
	return out
}

func foundList(found []secretHit) string {
	parts := make([]string, len(found))
	for i, f := range found {
		parts[i] = f.kind + " " + maskSecret(f.kind, f.s)
	}
	return strings.Join(parts, "; ")
}
