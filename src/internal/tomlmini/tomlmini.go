// Package tomlmini implements just enough TOML for hub's flat config files:
// bare keys, string/int/bool values, comments, ignored section headers.
// It never rewrites unknown syntax it does not understand; callers keep
// unknown files untouched.
package tomlmini

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"sort"
	"strings"
)

// Table is a flat string-keyed table (values kept as normalized strings).
type Table struct {
	m map[string]string
}

// New returns an empty table.
func New() *Table { return &Table{m: map[string]string{}} }

// Get returns the value for key.
func (t *Table) Get(key string) (string, bool) {
	v, ok := t.m[key]
	return v, ok
}

// Set stores key=value.
func (t *Table) Set(key, value string) { t.m[key] = value }

// Keys returns sorted keys.
func (t *Table) Keys() []string {
	ks := make([]string, 0, len(t.m))
	for k := range t.m {
		ks = append(ks, k)
	}
	sort.Strings(ks)
	return ks
}

func isBareKey(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		ok := (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z') || (c >= '0' && c <= '9') || c == '_' || c == '-'
		if !ok {
			return false
		}
	}
	return true
}

// Unquote decodes a TOML basic string literal (quotes + \n \t \" \\ escapes).
func Unquote(s string) (string, error) {
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		inner := s[1 : len(s)-1]
		var b strings.Builder
		for i := 0; i < len(inner); i++ {
			c := inner[i]
			if c == '\\' && i+1 < len(inner) {
				i++
				switch inner[i] {
				case 'n':
					b.WriteByte('\n')
				case 't':
					b.WriteByte('\t')
				case '"':
					b.WriteByte('"')
				case '\\':
					b.WriteByte('\\')
				default:
					b.WriteByte('\\')
					b.WriteByte(inner[i])
				}
				continue
			}
			b.WriteByte(c)
		}
		return b.String(), nil
	}
	if strings.HasPrefix(s, `"`) {
		return "", fmt.Errorf("unterminated string: %s", s)
	}
	return s, nil
}

// Parse reads a flat TOML document.
func Parse(r io.Reader) (*Table, error) {
	t := New()
	sc := bufio.NewScanner(r)
	line := 0
	for sc.Scan() {
		line++
		s := strings.TrimSpace(sc.Text())
		if s == "" || strings.HasPrefix(s, "#") {
			continue
		}
		if strings.HasPrefix(s, "[") {
			// section headers are ignored (flat tables only)
			continue
		}
		eq := strings.Index(s, "=")
		if eq < 0 {
			return nil, fmt.Errorf("line %d: expected key = value, got %q", line, s)
		}
		key := strings.TrimSpace(s[:eq])
		if !isBareKey(key) {
			return nil, fmt.Errorf("line %d: invalid key %q", line, key)
		}
		val := strings.TrimSpace(s[eq+1:])
		if strings.HasPrefix(val, `"`) {
			end := -1
			for i := 1; i < len(val); i++ {
				if val[i] == '\\' {
					i++
					continue
				}
				if val[i] == '"' {
					end = i
					break
				}
			}
			if end < 0 {
				return nil, fmt.Errorf("line %d: unterminated string: %s", line, val)
			}
			rest := strings.TrimSpace(val[end+1:])
			if rest != "" && !strings.HasPrefix(rest, "#") {
				return nil, fmt.Errorf("line %d: trailing garbage after string: %q", line, rest)
			}
			val = val[:end+1]
		} else {
			if i := strings.Index(val, "#"); i >= 0 {
				val = strings.TrimSpace(val[:i])
			}
		}
		v, err := Unquote(val)
		if err != nil {
			return nil, fmt.Errorf("line %d: %v", line, err)
		}
		t.m[key] = v
	}
	return t, sc.Err()
}

func quote(s string) string {
	var b strings.Builder
	b.WriteByte('"')
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case '"':
			b.WriteString(`\"`)
		case '\\':
			b.WriteString(`\\`)
		case '\n':
			b.WriteString(`\n`)
		case '\t':
			b.WriteString(`\t`)
		default:
			b.WriteByte(s[i])
		}
	}
	b.WriteByte('"')
	return b.String()
}

// Render serializes the table (sorted keys, one per line).
func (t *Table) Render() string {
	var b strings.Builder
	for _, k := range t.Keys() {
		fmt.Fprintf(&b, "%s = %s\n", k, quote(t.m[k]))
	}
	return b.String()
}

// ReadFile parses a TOML file from disk.
func ReadFile(path string) (*Table, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return Parse(f)
}
