package kit

import (
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf16"
	"unicode/utf8"
)

// JSON read and written as Python's json module does (3.13), for the files kit.py rewrites
// (config.json, .claude/settings*.json): objects keep their keys in order, numbers keep
// Python's int and float apart, and what is rejected, and the message, are json.loads's.

// pyObj is a JSON object with its keys in order. A key given twice keeps its first place
// and its last value, as a Python dict built by json.loads does.
type pyObj struct {
	keys []string
	m    map[string]any
}

func newObj() *pyObj { return &pyObj{m: map[string]any{}} }

func (o *pyObj) get(key string) (any, bool) {
	if o == nil {
		return nil, false
	}
	v, ok := o.m[key]
	return v, ok
}

func (o *pyObj) set(key string, v any) {
	if _, ok := o.m[key]; !ok {
		o.keys = append(o.keys, key)
	}
	o.m[key] = v
}

func (o *pyObj) del(key string) {
	if _, ok := o.m[key]; !ok {
		return
	}
	delete(o.m, key)
	for i, k := range o.keys {
		if k == key {
			o.keys = append(o.keys[:i:i], o.keys[i+1:]...)
			break
		}
	}
}

func (o *pyObj) copy() *pyObj {
	c := newObj()
	for _, k := range o.keys {
		c.set(k, o.m[k])
	}
	return c
}

// pyInt is a Python int read from JSON, as its digits (it may be larger than an int64).
type pyInt string

// jsonErr is json.JSONDecodeError: "msg: line L column C (char N)".
type jsonErr struct {
	msg       string
	line, col int
	pos       int
}

func (e *jsonErr) Error() string {
	return fmt.Sprintf("%s: line %d column %d (char %d)", e.msg, e.line, e.col, e.pos)
}

type jsonParser struct{ s []rune }

func (p *jsonParser) fail(msg string, pos int) error {
	line, last := 1, -1
	for i := 0; i < pos && i < len(p.s); i++ {
		if p.s[i] == '\n' {
			line++
			last = i
		}
	}
	return &jsonErr{msg, line, pos - last, pos}
}

// stop is the scanner's StopIteration: no value starts at pos.
type stop struct{ pos int }

func (stop) Error() string { return "stop" }

func (p *jsonParser) ws(i int) int {
	for i < len(p.s) && (p.s[i] == ' ' || p.s[i] == '\t' || p.s[i] == '\n' || p.s[i] == '\r') {
		i++
	}
	return i
}

func (p *jsonParser) has(i int, word string) bool {
	w := []rune(word)
	if i+len(w) > len(p.s) {
		return false
	}
	for j, r := range w {
		if p.s[i+j] != r {
			return false
		}
	}
	return true
}

func digit(r rune) bool { return r >= '0' && r <= '9' }

func (p *jsonParser) value(i int) (any, int, error) {
	if i >= len(p.s) {
		return nil, i, stop{i}
	}
	switch c := p.s[i]; {
	case c == '"':
		return p.str(i + 1)
	case c == '{':
		return p.object(i + 1)
	case c == '[':
		return p.array(i + 1)
	case c == 'n' && p.has(i, "null"):
		return nil, i + 4, nil
	case c == 't' && p.has(i, "true"):
		return true, i + 4, nil
	case c == 'f' && p.has(i, "false"):
		return false, i + 5, nil
	case c == 'N' && p.has(i, "NaN"):
		return math.NaN(), i + 3, nil
	case c == 'I' && p.has(i, "Infinity"):
		return math.Inf(1), i + 8, nil
	case c == '-' && p.has(i, "-Infinity"):
		return math.Inf(-1), i + 9, nil
	}
	start, j := i, i
	if j < len(p.s) && p.s[j] == '-' {
		j++
	}
	switch {
	case j < len(p.s) && p.s[j] >= '1' && p.s[j] <= '9':
		for j < len(p.s) && digit(p.s[j]) {
			j++
		}
	case j < len(p.s) && p.s[j] == '0':
		j++
	default:
		return nil, start, stop{start}
	}
	isFloat := false
	if j+1 < len(p.s) && p.s[j] == '.' && digit(p.s[j+1]) {
		isFloat = true
		j += 2
		for j < len(p.s) && digit(p.s[j]) {
			j++
		}
	}
	if j < len(p.s) && (p.s[j] == 'e' || p.s[j] == 'E') {
		e := j + 1
		if e < len(p.s) && (p.s[e] == '+' || p.s[e] == '-') {
			e++
		}
		if e < len(p.s) && digit(p.s[e]) {
			for e < len(p.s) && digit(p.s[e]) {
				e++
			}
			isFloat, j = true, e
		}
	}
	lit := string(p.s[start:j])
	if isFloat {
		f, err := strconv.ParseFloat(lit, 64)
		if err != nil && !math.IsInf(f, 0) {
			return nil, start, stop{start}
		}
		return f, j, nil
	}
	if lit == "-0" {
		lit = "0"
	}
	return pyInt(lit), j, nil
}

func (p *jsonParser) str(end int) (any, int, error) {
	begin := end - 1
	var b strings.Builder
	for {
		next := end
		for next < len(p.s) && p.s[next] != '"' && p.s[next] != '\\' {
			if p.s[next] < 0x20 {
				return nil, 0, p.fail("Invalid control character at", next)
			}
			next++
		}
		if next >= len(p.s) {
			return nil, 0, p.fail("Unterminated string starting at", begin)
		}
		b.WriteString(string(p.s[end:next]))
		if p.s[next] == '"' {
			return b.String(), next + 1, nil
		}
		next++
		if next == len(p.s) {
			return nil, 0, p.fail("Unterminated string starting at", begin)
		}
		c := p.s[next]
		if c != 'u' {
			end = next + 1
			m := map[rune]string{'"': `"`, '\\': `\`, '/': "/", 'b': "\b", 'f': "\f", 'n': "\n", 'r': "\r", 't': "\t"}
			out, ok := m[c]
			if !ok {
				return nil, 0, p.fail("Invalid \\escape", end-2)
			}
			b.WriteString(out)
			continue
		}
		next++
		end = next + 4
		if end >= len(p.s) {
			return nil, 0, p.fail("Invalid \\uXXXX escape", next-1)
		}
		hex := func(from, to int) (rune, bool) {
			v, err := strconv.ParseUint(string(p.s[from:to]), 16, 32)
			return rune(v), err == nil && !strings.ContainsAny(string(p.s[from:to]), "+-xX_")
		}
		r, ok := hex(next, end)
		if !ok {
			return nil, 0, p.fail("Invalid \\uXXXX escape", end-4-1)
		}
		if utf16.IsSurrogate(r) && r < 0xdc00 && end+6 < len(p.s) && p.s[end] == '\\' && p.s[end+1] == 'u' {
			r2, ok := hex(end+2, end+6)
			if !ok {
				return nil, 0, p.fail("Invalid \\uXXXX escape", end+6-5)
			}
			if r2 >= 0xdc00 && r2 <= 0xdfff {
				r = utf16.DecodeRune(r, r2)
				end += 6
			}
		}
		// a lone surrogate can't be held in a Go string: it reads as U+FFFD
		b.WriteRune(r)
	}
}

func (p *jsonParser) object(i int) (any, int, error) {
	o := newObj()
	i = p.ws(i)
	if i >= len(p.s) || p.s[i] != '}' {
		for {
			if i >= len(p.s) || p.s[i] != '"' {
				return nil, 0, p.fail("Expecting property name enclosed in double quotes", i)
			}
			key, n, err := p.str(i + 1)
			if err != nil {
				return nil, 0, err
			}
			i = p.ws(n)
			if i >= len(p.s) || p.s[i] != ':' {
				return nil, 0, p.fail("Expecting ':' delimiter", i)
			}
			i = p.ws(i + 1)
			v, n, err := p.value(i)
			if err != nil {
				return nil, 0, err
			}
			o.set(key.(string), v)
			i = p.ws(n)
			if i < len(p.s) && p.s[i] == '}' {
				break
			}
			if i >= len(p.s) || p.s[i] != ',' {
				return nil, 0, p.fail("Expecting ',' delimiter", i)
			}
			comma := i
			i = p.ws(i + 1)
			if i < len(p.s) && p.s[i] == '}' {
				return nil, 0, p.fail("Illegal trailing comma before end of object", comma)
			}
		}
	}
	return o, i + 1, nil
}

func (p *jsonParser) array(i int) (any, int, error) {
	out := []any{}
	i = p.ws(i)
	if i >= len(p.s) || p.s[i] != ']' {
		for {
			v, n, err := p.value(i)
			if err != nil {
				return nil, 0, err
			}
			out = append(out, v)
			i = p.ws(n)
			if i < len(p.s) && p.s[i] == ']' {
				break
			}
			if i >= len(p.s) || p.s[i] != ',' {
				return nil, 0, p.fail("Expecting ',' delimiter", i)
			}
			comma := i
			i = p.ws(i + 1)
			if i < len(p.s) && p.s[i] == ']' {
				return nil, 0, p.fail("Illegal trailing comma before end of array", comma)
			}
		}
	}
	return out, i + 1, nil
}

// pyLoads is json.loads of a file's text, read as Python's read_text reads it (UTF-8,
// universal newlines). A file that isn't UTF-8 is an error too.
func pyLoads(data []byte) (any, error) {
	if !utf8.Valid(data) {
		return nil, fmt.Errorf("'utf-8' codec can't decode the file")
	}
	p := &jsonParser{s: []rune(universal(data))}
	if len(p.s) > 0 && p.s[0] == 0xfeff {
		return nil, p.fail("Unexpected UTF-8 BOM (decode using utf-8-sig)", 0)
	}
	v, end, err := p.value(p.ws(0))
	if err != nil {
		if s, ok := err.(stop); ok {
			return nil, p.fail("Expecting value", s.pos)
		}
		return nil, err
	}
	if end = p.ws(end); end != len(p.s) {
		return nil, p.fail("Extra data", end)
	}
	return v, nil
}

// pyFloat is Python's repr of a float.
func pyFloat(f float64) string {
	switch {
	case math.IsNaN(f):
		return "NaN"
	case math.IsInf(f, 1):
		return "Infinity"
	case math.IsInf(f, -1):
		return "-Infinity"
	}
	e := strconv.FormatFloat(f, 'e', -1, 64) // -d.ddde±XX
	sign := ""
	if strings.HasPrefix(e, "-") {
		sign, e = "-", e[1:]
	}
	mant, expS, _ := strings.Cut(e, "e")
	exp, _ := strconv.Atoi(expS)
	digits := strings.Replace(mant, ".", "", 1)
	if exp < -4 || exp >= 16 {
		m := digits[:1]
		if len(digits) > 1 {
			m += "." + digits[1:]
		}
		es := fmt.Sprintf("%+03d", exp)
		return sign + m + "e" + es
	}
	if exp < 0 {
		return sign + "0." + strings.Repeat("0", -exp-1) + digits
	}
	if len(digits) <= exp+1 {
		return sign + digits + strings.Repeat("0", exp+1-len(digits)) + ".0"
	}
	return sign + digits[:exp+1] + "." + digits[exp+1:]
}

// pyJSONStr is json.dumps of a string, with or without ensure_ascii.
func pyJSONStr(s string, ascii bool) string {
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range s {
		switch r {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\r':
			b.WriteString(`\r`)
		case '\t':
			b.WriteString(`\t`)
		case '\b':
			b.WriteString(`\b`)
		case '\f':
			b.WriteString(`\f`)
		default:
			switch {
			case r < 0x20 || (ascii && r >= 0x7f && r < 0x10000):
				fmt.Fprintf(&b, `\u%04x`, r)
			case ascii && r >= 0x10000:
				r1, r2 := utf16.EncodeRune(r)
				fmt.Fprintf(&b, `\u%04x\u%04x`, r1, r2)
			default:
				b.WriteRune(r)
			}
		}
	}
	b.WriteByte('"')
	return b.String()
}

// pyDumps is json.dumps(v, indent=2, ensure_ascii=ascii).
func pyDumps(v any, ascii bool) string { return pyDumpsIndent(v, ascii, 2) }

// pyDumpsIndent is json.dumps(v, indent=indent, ensure_ascii=ascii).
func pyDumpsIndent(v any, ascii bool, indent int) string {
	var b strings.Builder
	var walk func(v any, depth int)
	pad := func(d int) string { return strings.Repeat(" ", indent*d) }
	walk = func(v any, depth int) {
		switch x := v.(type) {
		case nil:
			b.WriteString("null")
		case bool:
			if x {
				b.WriteString("true")
			} else {
				b.WriteString("false")
			}
		case pyInt:
			b.WriteString(string(x))
		case int:
			b.WriteString(strconv.Itoa(x))
		case float64:
			b.WriteString(pyFloat(x))
		case string:
			b.WriteString(pyJSONStr(x, ascii))
		case []any:
			if len(x) == 0 {
				b.WriteString("[]")
				return
			}
			b.WriteString("[\n")
			for i, e := range x {
				if i > 0 {
					b.WriteString(",\n")
				}
				b.WriteString(pad(depth + 1))
				walk(e, depth+1)
			}
			b.WriteString("\n" + pad(depth) + "]")
		case *pyObj:
			if len(x.keys) == 0 {
				b.WriteString("{}")
				return
			}
			b.WriteString("{\n")
			for i, k := range x.keys {
				if i > 0 {
					b.WriteString(",\n")
				}
				b.WriteString(pad(depth+1) + pyJSONStr(k, ascii) + ": ")
				walk(x.m[k], depth+1)
			}
			b.WriteString("\n" + pad(depth) + "}")
		}
	}
	walk(v, 0)
	return b.String()
}

// pyTruthy is Python's truth of a value read from JSON.
func pyTruthy(v any) bool {
	switch x := v.(type) {
	case nil:
		return false
	case bool:
		return x
	case pyInt:
		return x != "0"
	case int:
		return x != 0
	case float64:
		return x != 0
	case string:
		return x != ""
	case []any:
		return len(x) > 0
	case *pyObj:
		return len(x.keys) > 0
	}
	return true
}

// pyStr is Python's str() of a value read from JSON, as an f-string shows it.
func pyStr(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case nil:
		return "None"
	case bool:
		if x {
			return "True"
		}
		return "False"
	case pyInt:
		return string(x)
	case int:
		return strconv.Itoa(x)
	case float64:
		if math.IsNaN(x) {
			return "nan"
		}
		if math.IsInf(x, 0) {
			if x > 0 {
				return "inf"
			}
			return "-inf"
		}
		return pyFloat(x)
	case []any:
		parts := make([]string, len(x))
		for i, e := range x {
			parts[i] = pyReprValue(e)
		}
		return "[" + strings.Join(parts, ", ") + "]"
	case *pyObj:
		parts := make([]string, len(x.keys))
		for i, k := range x.keys {
			parts[i] = pyRepr(k) + ": " + pyReprValue(x.m[k])
		}
		return "{" + strings.Join(parts, ", ") + "}"
	}
	return fmt.Sprint(v)
}

func pyReprValue(v any) string {
	if s, ok := v.(string); ok {
		return pyRepr(s)
	}
	return pyStr(v)
}

// pyNumber is a JSON number as a float, and whether it is one (bool isn't, as in Python's
// isinstance(v, (int, float)) and not isinstance(v, bool)).
func pyNumber(v any) (float64, bool) {
	switch x := v.(type) {
	case pyInt:
		f, err := strconv.ParseFloat(string(x), 64)
		return f, err == nil || math.IsInf(f, 0)
	case int:
		return float64(x), true
	case float64:
		return x, true
	}
	return 0, false
}

// pyEqual is Python's == between two values read from JSON.
func pyEqual(a, b any) bool {
	if fa, ok := pyNumber(a); ok {
		if fb, ok := pyNumber(b); ok {
			if ia, ok := a.(pyInt); ok {
				if ib, ok := b.(pyInt); ok {
					return ia == ib
				}
			}
			return fa == fb
		}
	}
	if ba, ok := a.(bool); ok {
		if bb, ok := b.(bool); ok {
			return ba == bb
		}
		if fb, ok := pyNumber(b); ok {
			return (ba && fb == 1) || (!ba && fb == 0)
		}
		return false
	}
	if _, ok := b.(bool); ok {
		return pyEqual(b, a)
	}
	switch x := a.(type) {
	case nil:
		return b == nil
	case string:
		y, ok := b.(string)
		return ok && x == y
	case []any:
		y, ok := b.([]any)
		if !ok || len(x) != len(y) {
			return false
		}
		for i := range x {
			if !pyEqual(x[i], y[i]) {
				return false
			}
		}
		return true
	case *pyObj:
		y, ok := b.(*pyObj)
		if !ok || len(x.keys) != len(y.keys) {
			return false
		}
		for _, k := range x.keys {
			yv, ok := y.m[k]
			if !ok || !pyEqual(x.m[k], yv) {
				return false
			}
		}
		return true
	}
	return false
}
