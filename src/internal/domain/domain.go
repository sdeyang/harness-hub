// Package domain enforces the three-domain write policy: every write is
// classified by kind and must land in the domain that owns that asset class.
// Cross-domain writes (project source into hub, project data into shared,
// global memory into projects, ...) are rejected.
package domain

import (
	"fmt"
	"path/filepath"
	"sort"
	"strings"

	"hub/internal/pathsec"
	"hub/internal/root"
)

// Kind classifies what is being written.
type Kind string

// Supported write kinds.
const (
	KindProjectSrc        Kind = "project-src"
	KindProjectData       Kind = "project-data"
	KindProjectVar        Kind = "project-var"
	KindGlobalMemory      Kind = "global-memory"
	KindGlobalKnowledge   Kind = "global-knowledge"
	KindSkill             Kind = "skill"
	KindRule              Kind = "rule"
	KindPrompt            Kind = "prompt"
	KindCAS               Kind = "cas"
	KindArtifact          Kind = "artifact"
	KindSystemDoc         Kind = "system-doc"
	KindSystemSrc         Kind = "system-src"
	KindSystemConfig      Kind = "system-config"
	KindSystemVar         Kind = "system-var"
	KindSystemIntegration Kind = "system-integration"
)

// kindPatterns maps each kind to allowed path patterns relative to HUB_ROOT.
// "*" matches exactly one path segment (a project name).
var kindPatterns = map[Kind][]string{
	KindProjectSrc:        {"projects/*/repo"},
	KindProjectData:       {"projects/*/data"},
	KindProjectVar:        {"projects/*/var"},
	KindGlobalMemory:      {"shared/memory"},
	KindGlobalKnowledge:   {"shared/knowledge"},
	KindSkill:             {"shared/agents/*/*/*/skills", "shared/skills"},
	KindRule:              {"shared/rules"},
	KindPrompt:            {"shared/prompts"},
	KindCAS:               {"shared/data"},
	KindArtifact:          {"shared/artifacts"},
	KindSystemDoc:         {"hub/docs"},
	KindSystemSrc:         {"hub/src"},
	KindSystemConfig:      {"hub/etc"},
	KindSystemVar:         {"hub/var"},
	KindSystemIntegration: {"hub/integrations"},
}

// ParseKind validates a kind string.
func ParseKind(s string) (Kind, bool) {
	k := Kind(s)
	if _, ok := kindPatterns[k]; ok {
		return k, true
	}
	return "", false
}

// Kinds lists all supported kinds (sorted).
func Kinds() []string {
	out := make([]string, 0, len(kindPatterns))
	for k := range kindPatterns {
		out = append(out, string(k))
	}
	sort.Strings(out)
	return out
}

func matchPattern(rel, pat string) bool {
	rs := strings.Split(rel, "/")
	ps := strings.Split(pat, "/")
	if len(rs) < len(ps) {
		return false
	}
	for i, seg := range ps {
		if seg == "*" {
			if rs[i] == "" || rs[i] == "." || rs[i] == ".." {
				return false
			}
			continue
		}
		if rs[i] != seg {
			return false
		}
	}
	return true
}

func domainRootFor(r *root.Roots, pat, rel string) string {
	ps := strings.Split(pat, "/")
	rs := strings.Split(rel, "/")
	if len(ps) >= 2 && ps[0] == "projects" && ps[1] == "*" {
		return filepath.Join(r.Projects, rs[1])
	}
	switch ps[0] {
	case "hub":
		return r.Sys
	case "shared":
		return r.Shared
	case "projects":
		return r.Projects
	}
	return r.Root
}

// CheckWritePath validates target against the kind policy and path safety
// (containment, symlink escape, device boundary). It returns the normalized
// absolute target and the concrete domain root it belongs to.
func CheckWritePath(r *root.Roots, kind Kind, target string) (abs string, domainRoot string, err error) {
	p, err := filepath.Abs(target)
	if err != nil {
		return "", "", err
	}
	p = filepath.Clean(p)
	if !pathsec.Within(p, r.Root) {
		return "", "", fmt.Errorf("cross-domain: path %s is outside HUB_ROOT %s", p, r.Root)
	}
	rel, err := filepath.Rel(r.Root, p)
	if err != nil {
		return "", "", err
	}
	patterns, ok := kindPatterns[kind]
	if !ok {
		return "", "", fmt.Errorf("unknown kind %q", kind)
	}
	for _, pat := range patterns {
		if matchPattern(rel, pat) {
			dr := domainRootFor(r, pat, rel)
			if err := pathsec.CheckNoEscape(p, dr); err != nil {
				return "", "", err
			}
			if err := pathsec.CheckDevice(p, dr); err != nil {
				return "", "", err
			}
			return p, dr, nil
		}
	}
	return "", "", fmt.Errorf("cross-domain: kind %s must live under %v (relative to HUB_ROOT), got %s", kind, patterns, rel)
}
