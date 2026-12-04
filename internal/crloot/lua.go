package crloot

import (
	"bytes"
	"fmt"
	"math"
	"strconv"
	"strings"
	"unicode/utf8"
)

// maxLuaDepth bounds table nesting so a damaged file cannot exhaust the stack.
const maxLuaDepth = 200

// Table is a decoded Lua table. Keys are strings, float64 numbers or booleans;
// values are nil-free: bool, float64, string or *Table.
type Table struct {
	keys []any
	vals map[any]any
}

func newTable() *Table { return &Table{vals: map[any]any{}} }

// normalizeKey makes integer keys of any Go type equal to Lua's numbers.
func normalizeKey(key any) any {
	switch k := key.(type) {
	case int:
		return float64(k)
	case int64:
		return float64(k)
	case float64:
		if k == 0 {
			return float64(0) // -0 and 0 are the same key
		}
		return k
	}
	return key
}

// Get returns the value at key, or nil.
func (t *Table) Get(key any) any {
	if t == nil {
		return nil
	}
	return t.vals[normalizeKey(key)]
}

// Len is the length of the array part: the largest n with 1..n all present.
func (t *Table) Len() int {
	if t == nil {
		return 0
	}
	n := 0
	for t.vals[float64(n+1)] != nil {
		n++
	}
	return n
}

// Keys returns the present keys in the order the file assigned them.
func (t *Table) Keys() []any {
	if t == nil {
		return nil
	}
	out := make([]any, 0, len(t.vals))
	for _, k := range t.keys {
		if _, ok := t.vals[k]; ok {
			out = append(out, k)
		}
	}
	return out
}

// Values returns the array part in order, then every other value in the order
// the file assigned it.
func (t *Table) Values() []any {
	if t == nil {
		return nil
	}
	n := t.Len()
	out := make([]any, 0, len(t.vals))
	for i := 1; i <= n; i++ {
		out = append(out, t.vals[float64(i)])
	}
	for _, k := range t.Keys() {
		if f, ok := k.(float64); ok && f >= 1 && f <= float64(n) && f == math.Trunc(f) {
			continue
		}
		out = append(out, t.vals[k])
	}
	return out
}

func (t *Table) set(key, value any) {
	if value == nil {
		if _, ok := t.vals[key]; ok {
			delete(t.vals, key)
			for i, k := range t.keys {
				if k == key {
					t.keys = append(t.keys[:i], t.keys[i+1:]...)
					break
				}
			}
		}
		return
	}
	if _, ok := t.vals[key]; !ok {
		t.keys = append(t.keys, key)
	}
	t.vals[key] = value
}

// DecodeSavedVariables decodes a WoW SavedVariables file without executing it:
// a sequence of `Name = value` assignments whose values are Lua data (nil,
// booleans, numbers, strings and table constructors). It returns the globals.
func DecodeSavedVariables(src []byte) (map[string]any, error) {
	p := &luaParser{src: src}
	if bytes.HasPrefix(src, []byte("\xef\xbb\xbf")) {
		p.pos = 3
	}
	globals := map[string]any{}
	for {
		if err := p.skip(); err != nil {
			return nil, err
		}
		if p.eof() {
			return globals, nil
		}
		name, ok := p.identifier()
		if !ok || luaKeywords[name] {
			return nil, p.errorf("expected a global name")
		}
		if err := p.skip(); err != nil {
			return nil, err
		}
		if !p.take('=') || p.peek('=') {
			return nil, p.errorf("expected '=' after %s", name)
		}
		v, err := p.value()
		if err != nil {
			return nil, err
		}
		if v == nil {
			delete(globals, name)
		} else {
			globals[name] = v
		}
		if err := p.skip(); err != nil {
			return nil, err
		}
		p.take(';')
	}
}

var luaKeywords = map[string]bool{
	"and": true, "break": true, "do": true, "else": true, "elseif": true, "end": true, "false": true,
	"for": true, "function": true, "goto": true, "if": true, "in": true, "local": true, "nil": true,
	"not": true, "or": true, "repeat": true, "return": true, "then": true, "true": true, "until": true, "while": true,
}

type luaParser struct {
	src   []byte
	pos   int
	depth int
}

func (p *luaParser) eof() bool { return p.pos >= len(p.src) }

func (p *luaParser) peek(c byte) bool { return p.pos < len(p.src) && p.src[p.pos] == c }

func (p *luaParser) take(c byte) bool {
	if p.peek(c) {
		p.pos++
		return true
	}
	return false
}

func (p *luaParser) errorf(format string, args ...any) error {
	line := 1 + bytes.Count(p.src[:min(p.pos, len(p.src))], []byte("\n"))
	return fmt.Errorf("lua line %d (byte %d): %s", line, p.pos, fmt.Sprintf(format, args...))
}

// value parses one data value; a nil literal returns (nil, nil).
func (p *luaParser) value() (any, error) {
	if err := p.skip(); err != nil {
		return nil, err
	}
	if p.eof() {
		return nil, p.errorf("expected a value")
	}
	c := p.src[p.pos]
	switch {
	case c == '{':
		return p.table()
	case c == '"' || c == '\'':
		return p.quoted()
	case c == '[':
		if level, ok := p.longBracket(); ok {
			return p.longString(level)
		}
		return nil, p.errorf("unexpected '['")
	case c == '-':
		p.pos++
		for p.pos < len(p.src) && isLuaSpace(p.src[p.pos]) {
			p.pos++
		}
		n, err := p.numeric()
		if err != nil {
			return nil, err
		}
		return -n, nil
	case isLuaDigit(c) || c == '.' && p.pos+1 < len(p.src) && isLuaDigit(p.src[p.pos+1]):
		return p.number()
	case isLuaIdentStart(c):
		start := p.pos
		name, _ := p.identifier()
		switch name {
		case "nil":
			return nil, nil
		case "true":
			return true, nil
		case "false":
			return false, nil
		}
		p.pos = start
		return p.numeric()
	}
	return nil, p.errorf("unexpected %q", c)
}

// numeric parses a number or one of the spellings of infinity and NaN a
// serializer may leave behind (math.huge, inf, nan).
func (p *luaParser) numeric() (float64, error) {
	if p.pos < len(p.src) && (isLuaDigit(p.src[p.pos]) || p.src[p.pos] == '.') {
		return p.number()
	}
	start := p.pos
	name, ok := p.identifier()
	switch {
	case !ok:
		return 0, p.errorf("expected a number")
	case name == "math" && p.take('.'):
		if field, _ := p.identifier(); field == "huge" {
			return math.Inf(1), nil
		}
	case name == "inf":
		return math.Inf(1), nil
	case name == "nan":
		return math.NaN(), nil
	}
	p.pos = start
	return 0, p.errorf("identifier %q is not a data value", name)
}

func (p *luaParser) number() (float64, error) {
	start := p.pos
	var text string
	if p.pos+1 < len(p.src) && p.src[p.pos] == '0' && (p.src[p.pos+1] == 'x' || p.src[p.pos+1] == 'X') {
		p.pos += 2
		digits := 0
		for p.pos < len(p.src) && isLuaHex(p.src[p.pos]) {
			p.pos++
			digits++
		}
		if p.take('.') {
			for p.pos < len(p.src) && isLuaHex(p.src[p.pos]) {
				p.pos++
				digits++
			}
		}
		if digits == 0 {
			return 0, p.errorf("malformed hexadecimal number")
		}
		exponent := false
		if p.pos < len(p.src) && (p.src[p.pos] == 'p' || p.src[p.pos] == 'P') {
			p.pos++
			if err := p.exponentDigits(); err != nil {
				return 0, err
			}
			exponent = true
		}
		text = string(p.src[start:p.pos])
		if !exponent {
			text += "p0" // Go requires the binary exponent of a hex float
		}
	} else {
		digits := 0
		for p.pos < len(p.src) && isLuaDigit(p.src[p.pos]) {
			p.pos++
			digits++
		}
		if p.take('.') {
			for p.pos < len(p.src) && isLuaDigit(p.src[p.pos]) {
				p.pos++
				digits++
			}
		}
		if digits == 0 {
			return 0, p.errorf("malformed number")
		}
		if p.pos < len(p.src) && (p.src[p.pos] == 'e' || p.src[p.pos] == 'E') {
			p.pos++
			if err := p.exponentDigits(); err != nil {
				return 0, err
			}
		}
		text = string(p.src[start:p.pos])
	}
	if p.pos < len(p.src) && (isLuaIdentStart(p.src[p.pos]) || isLuaDigit(p.src[p.pos])) {
		return 0, p.errorf("malformed number near %q", p.src[start:p.pos+1])
	}
	f, err := strconv.ParseFloat(text, 64)
	if err != nil && !math.IsInf(f, 0) { // out of range still reads as ±inf, as in Lua
		return 0, p.errorf("malformed number %q", text)
	}
	return f, nil
}

func (p *luaParser) exponentDigits() error {
	if p.pos < len(p.src) && (p.src[p.pos] == '+' || p.src[p.pos] == '-') {
		p.pos++
	}
	digits := p.pos
	for p.pos < len(p.src) && isLuaDigit(p.src[p.pos]) {
		p.pos++
	}
	if p.pos == digits {
		return p.errorf("malformed number exponent")
	}
	return nil
}

func (p *luaParser) table() (*Table, error) {
	p.depth++
	defer func() { p.depth-- }()
	if p.depth > maxLuaDepth {
		return nil, p.errorf("tables nested deeper than %d", maxLuaDepth)
	}
	p.pos++ // '{'
	t := newTable()
	next := 1
	for {
		if err := p.skip(); err != nil {
			return nil, err
		}
		if p.take('}') {
			return t, nil
		}
		if p.eof() {
			return nil, p.errorf("unterminated table")
		}
		switch c := p.src[p.pos]; {
		case c == '[' && !p.isLongBracketAt(p.pos):
			p.pos++
			key, err := p.value()
			if err != nil {
				return nil, err
			}
			if err := p.skip(); err != nil {
				return nil, err
			}
			if !p.take(']') {
				return nil, p.errorf("expected ']'")
			}
			if err := p.skip(); err != nil {
				return nil, err
			}
			if !p.take('=') {
				return nil, p.errorf("expected '=' after table key")
			}
			val, err := p.value()
			if err != nil {
				return nil, err
			}
			switch k := key.(type) {
			case nil:
				return nil, p.errorf("table key is nil")
			case *Table:
				return nil, p.errorf("table keys must be strings, numbers or booleans")
			case float64:
				if math.IsNaN(k) {
					return nil, p.errorf("table key is NaN")
				}
			}
			t.set(normalizeKey(key), val)
		case isLuaIdentStart(c):
			start := p.pos
			name, _ := p.identifier()
			if err := p.skip(); err != nil {
				return nil, err
			}
			if p.peek('=') && !(p.pos+1 < len(p.src) && p.src[p.pos+1] == '=') {
				p.pos++
				val, err := p.value()
				if err != nil {
					return nil, err
				}
				t.set(name, val)
				break
			}
			p.pos = start
			fallthrough
		default:
			val, err := p.value()
			if err != nil {
				return nil, err
			}
			t.set(float64(next), val)
			next++
		}
		if err := p.skip(); err != nil {
			return nil, err
		}
		if p.take(',') || p.take(';') {
			continue
		}
		if p.take('}') {
			return t, nil
		}
		return nil, p.errorf("expected ',' or '}' in table")
	}
}

func (p *luaParser) quoted() (string, error) {
	quote := p.src[p.pos]
	p.pos++
	var b []byte
	for {
		if p.eof() {
			return "", p.errorf("unterminated string")
		}
		c := p.src[p.pos]
		p.pos++
		switch c {
		case quote:
			return string(b), nil
		case '\n', '\r':
			return "", p.errorf("unfinished string")
		case '\\':
			var err error
			if b, err = p.escape(b); err != nil {
				return "", err
			}
		default:
			b = append(b, c)
		}
	}
}

func (p *luaParser) escape(b []byte) ([]byte, error) {
	if p.eof() {
		return nil, p.errorf("unfinished string escape")
	}
	c := p.src[p.pos]
	p.pos++
	switch c {
	case 'a':
		return append(b, '\a'), nil
	case 'b':
		return append(b, '\b'), nil
	case 'f':
		return append(b, '\f'), nil
	case 'n':
		return append(b, '\n'), nil
	case 'r':
		return append(b, '\r'), nil
	case 't':
		return append(b, '\t'), nil
	case 'v':
		return append(b, '\v'), nil
	case '\\', '"', '\'':
		return append(b, c), nil
	case '\n', '\r':
		// An escaped line break is a newline; \r\n and \n\r count as one.
		if p.pos < len(p.src) && (p.src[p.pos] == '\n' || p.src[p.pos] == '\r') && p.src[p.pos] != c {
			p.pos++
		}
		return append(b, '\n'), nil
	case 'x':
		if p.pos+2 > len(p.src) || !isLuaHex(p.src[p.pos]) || !isLuaHex(p.src[p.pos+1]) {
			return nil, p.errorf("hexadecimal digit expected in \\x escape")
		}
		v, _ := strconv.ParseUint(string(p.src[p.pos:p.pos+2]), 16, 8)
		p.pos += 2
		return append(b, byte(v)), nil
	case 'z':
		for p.pos < len(p.src) && isLuaSpace(p.src[p.pos]) {
			p.pos++
		}
		return b, nil
	case 'u':
		if !p.take('{') {
			return nil, p.errorf("missing '{' in \\u{xxxx}")
		}
		start := p.pos
		for p.pos < len(p.src) && isLuaHex(p.src[p.pos]) {
			p.pos++
		}
		v, err := strconv.ParseUint(string(p.src[start:p.pos]), 16, 32)
		if p.pos == start || err != nil || v > utf8.MaxRune || !p.take('}') {
			return nil, p.errorf("malformed \\u{xxxx} escape")
		}
		return utf8.AppendRune(b, rune(v)), nil
	}
	if !isLuaDigit(c) {
		return nil, p.errorf("invalid escape sequence \\%c", c)
	}
	v := int(c - '0')
	for i := 1; i < 3 && p.pos < len(p.src) && isLuaDigit(p.src[p.pos]); i++ {
		v = v*10 + int(p.src[p.pos]-'0')
		p.pos++
	}
	if v > 255 {
		return nil, p.errorf("decimal escape too large")
	}
	return append(b, byte(v)), nil
}

// isLongBracketAt reports whether a long bracket ([[ or [=*[) opens at i.
func (p *luaParser) isLongBracketAt(i int) bool {
	if i >= len(p.src) || p.src[i] != '[' {
		return false
	}
	i++
	for i < len(p.src) && p.src[i] == '=' {
		i++
	}
	return i < len(p.src) && p.src[i] == '['
}

// longBracket consumes an opening long bracket and returns its level.
func (p *luaParser) longBracket() (int, bool) {
	if !p.isLongBracketAt(p.pos) {
		return 0, false
	}
	p.pos++
	level := 0
	for p.src[p.pos] == '=' {
		level++
		p.pos++
	}
	p.pos++
	return level, true
}

// longString reads the body of a long string whose opening bracket was consumed.
func (p *luaParser) longString(level int) (string, error) {
	// A line break right after the opening bracket is not part of the string.
	if p.pos < len(p.src) && (p.src[p.pos] == '\n' || p.src[p.pos] == '\r') {
		first := p.src[p.pos]
		p.pos++
		if p.pos < len(p.src) && (p.src[p.pos] == '\n' || p.src[p.pos] == '\r') && p.src[p.pos] != first {
			p.pos++
		}
	}
	closing := "]" + strings.Repeat("=", level) + "]"
	end := bytes.Index(p.src[p.pos:], []byte(closing))
	if end < 0 {
		return "", p.errorf("unfinished long string")
	}
	body := string(p.src[p.pos : p.pos+end])
	p.pos += end + len(closing)
	// Lua reads every line break sequence in a long string as "\n".
	body = strings.NewReplacer("\r\n", "\n", "\n\r", "\n", "\r", "\n").Replace(body)
	return body, nil
}

// skip passes whitespace and comments.
func (p *luaParser) skip() error {
	for {
		for p.pos < len(p.src) && isLuaSpace(p.src[p.pos]) {
			p.pos++
		}
		if p.pos+1 >= len(p.src) || p.src[p.pos] != '-' || p.src[p.pos+1] != '-' {
			return nil
		}
		p.pos += 2
		if level, ok := p.longBracket(); ok {
			if _, err := p.longString(level); err != nil {
				return p.errorf("unfinished long comment")
			}
			continue
		}
		for p.pos < len(p.src) && p.src[p.pos] != '\n' && p.src[p.pos] != '\r' {
			p.pos++
		}
	}
}

func (p *luaParser) identifier() (string, bool) {
	if p.pos >= len(p.src) || !isLuaIdentStart(p.src[p.pos]) {
		return "", false
	}
	start := p.pos
	for p.pos < len(p.src) && (isLuaIdentStart(p.src[p.pos]) || isLuaDigit(p.src[p.pos])) {
		p.pos++
	}
	return string(p.src[start:p.pos]), true
}

func isLuaIdentStart(c byte) bool { return c == '_' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }
func isLuaDigit(c byte) bool      { return c >= '0' && c <= '9' }
func isLuaHex(c byte) bool        { return isLuaDigit(c) || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F' }
func isLuaSpace(c byte) bool {
	return c == ' ' || c == '\t' || c == '\n' || c == '\r' || c == '\v' || c == '\f'
}
