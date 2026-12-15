// Package manifest reads and validates hub/integrations/manifest.lock.toml.
// The manifest is an array-of-tables TOML document: one [[component]] block
// per admitted upstream component, with the UPDATE-POLICY field checklist.
// Validation rejects placeholder values, malformed commits/dates/checksums.
package manifest

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"regexp"
	"strings"
)

// Component is one [[component]] record. Scalars live in Fields,
// inline string arrays in Lists (supported_harnesses, required_tests).
type Component struct {
	Fields map[string]string
	Lists  map[string][]string
}

// Get returns a scalar field value.
func (c *Component) Get(k string) string { return c.Fields[k] }

// List returns an array field value.
func (c *Component) List(k string) []string { return c.Lists[k] }

// RequiredScalars is the UPDATE-POLICY checklist (scalar fields).
var RequiredScalars = []string{
	"id", "repo", "source_type", "version", "commit", "license",
	"role", "status", "update_channel", "adapter", "component_type",
	"bootstrap_contract", "verified_at",
}

// RequiredLists is the checklist for array fields.
var RequiredLists = []string{"supported_harnesses", "required_tests"}

// AllowedStatuses constrains the status vocabulary.
var AllowedStatuses = map[string]bool{
	"admitted":     true, // accepted, managed by the hub
	"conditional":  true, // accepted with per-phase validation gates
	"deferred":     true, // optional, not installed
	"experimental": true, // not installed, evaluation only
}

var (
	sha40Re       = regexp.MustCompile(`^[0-9a-f]{40}$`)
	sha64Re       = regexp.MustCompile(`^[0-9a-f]{64}$`)
	dateRe        = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}$`)
	placeholderRe = regexp.MustCompile(`(?i)^(tbd|todo|t.b.d\.|placeholder|change[ _-]?me|unknown|n/a|none|null|<.*>|\{\{.*\}\})$`)
)

// NotApplicable is the only accepted sentinel for archive_sha256 when the
// release has no archive asset (git-pinned sources are verified by commit+tree).
const NotApplicable = "not_applicable"

func unquote(s string) (string, error) {
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		inner := s[1 : len(s)-1]
		var b strings.Builder
		for i := 0; i < len(inner); i++ {
			if inner[i] == '\\' && i+1 < len(inner) {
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
			b.WriteByte(inner[i])
		}
		return b.String(), nil
	}
	if strings.HasPrefix(s, `"`) {
		return "", fmt.Errorf("unterminated string: %s", s)
	}
	return s, nil
}

func parseInlineArray(s string) ([]string, error) {
	if !strings.HasPrefix(s, "[") || !strings.HasSuffix(s, "]") {
		return nil, fmt.Errorf("expected inline array, got %q", s)
	}
	inner := strings.TrimSpace(s[1 : len(s)-1])
	if inner == "" {
		return nil, nil
	}
	var out []string
	for _, part := range strings.Split(inner, ",") {
		v, err := unquote(strings.TrimSpace(part))
		if err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, nil
}

// Parse reads a manifest document.
func Parse(r io.Reader) (*[]Component, error) {
	var comps []Component
	cur := -1
	lineNo := 0
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		lineNo++
		s := strings.TrimSpace(sc.Text())
		if s == "" || strings.HasPrefix(s, "#") {
			continue
		}
		if s == "[[component]]" {
			comps = append(comps, Component{Fields: map[string]string{}, Lists: map[string][]string{}})
			cur = len(comps) - 1
			continue
		}
		if strings.HasPrefix(s, "[") {
			return nil, fmt.Errorf("line %d: unsupported section header %q", lineNo, s)
		}
		eq := strings.Index(s, "=")
		if eq < 0 {
			return nil, fmt.Errorf("line %d: expected key = value, got %q", lineNo, s)
		}
		if cur < 0 {
			return nil, fmt.Errorf("line %d: key outside [[component]] block: %q", lineNo, s)
		}
		key := strings.TrimSpace(s[:eq])
		val := strings.TrimSpace(s[eq+1:])
		if i := strings.Index(val, " #"); i >= 0 && !strings.HasPrefix(val, `"`) && !strings.HasPrefix(val, "[") {
			val = strings.TrimSpace(val[:i])
		}
		c := &comps[cur]
		if _, dupL := c.Lists[key]; dupL {
			return nil, fmt.Errorf("line %d: duplicate key %q", lineNo, key)
		}
		if _, dupF := c.Fields[key]; dupF {
			return nil, fmt.Errorf("line %d: duplicate key %q", lineNo, key)
		}
		if strings.HasPrefix(val, "[") {
			arr, err := parseInlineArray(val)
			if err != nil {
				return nil, fmt.Errorf("line %d: %w", lineNo, err)
			}
			c.Lists[key] = arr
			continue
		}
		v, err := unquote(val)
		if err != nil {
			return nil, fmt.Errorf("line %d: %w", lineNo, err)
		}
		c.Fields[key] = v
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return &comps, nil
}

func ReadFile(path string) (*[]Component, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return Parse(strings.NewReader(string(data)))
}

// Validate enforces the UPDATE-POLICY checklist.
func Validate(comps []Component) error {
	if len(comps) == 0 {
		return fmt.Errorf("manifest has no [[component]] blocks")
	}
	seen := map[string]bool{}
	for i := range comps {
		c := &comps[i]
		for _, f := range RequiredScalars {
			v, ok := c.Fields[f]
			if !ok || v == "" {
				return fmt.Errorf("component %d (%s): missing required field %q", i, c.Get("id"), f)
			}
			if placeholderRe.MatchString(v) {
				return fmt.Errorf("component %d (%s): placeholder value in %q: %q", i, c.Get("id"), f, v)
			}
		}
		for _, f := range RequiredLists {
			if _, ok := c.Lists[f]; !ok {
				return fmt.Errorf("component %d (%s): missing required list %q", i, c.Get("id"), f)
			}
		}
		if !sha40Re.MatchString(c.Get("commit")) {
			return fmt.Errorf("component %s: commit must be 40 hex chars, got %q", c.Get("id"), c.Get("commit"))
		}
		if tv, ok := c.Fields["tree"]; ok && !sha40Re.MatchString(tv) {
			return fmt.Errorf("component %s: tree must be 40 hex chars, got %q", c.Get("id"), tv)
		}
		if av, ok := c.Fields["archive_sha256"]; ok {
			if av != NotApplicable && !sha64Re.MatchString(av) {
				return fmt.Errorf("component %s: archive_sha256 must be 64 hex chars or %q, got %q", c.Get("id"), NotApplicable, av)
			}
		}
		if !dateRe.MatchString(c.Get("verified_at")) {
			return fmt.Errorf("component %s: verified_at must be YYYY-MM-DD, got %q", c.Get("id"), c.Get("verified_at"))
		}
		if !AllowedStatuses[c.Get("status")] {
			return fmt.Errorf("component %s: status %q not in {admitted conditional deferred experimental}", c.Get("id"), c.Get("status"))
		}
		if seen[c.Get("id")] {
			return fmt.Errorf("duplicate component id %q", c.Get("id"))
		}
		seen[c.Get("id")] = true
	}
	return nil
}
