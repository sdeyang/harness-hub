package gen

// R-12 (audit 3A, D-08): generation.lock.json had three independent parsers
// (update, integration/plan, doctor/p6). The document type and its IO live
// here, in the host package every consumer already imports; update keeps
// thin aliases so its public surface is unchanged.

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"

	"hub/internal/atomicio"
)

// LockComponent is one component row. The P2 multi schema used
// components[]; the P6 single schema uses component{} — both parse here.
type LockComponent struct {
	ID          string `json:"id"`
	Repo        string `json:"repo"`
	Version     string `json:"version"`
	Commit      string `json:"commit"`
	GitTree     string `json:"git_tree,omitempty"`
	License     string `json:"license,omitempty"`
	Adapter     string `json:"adapter,omitempty"`
	CachePath   string `json:"cache_path,omitempty"`
	StagingPath string `json:"staging_path,omitempty"`
	Files       int    `json:"files"`
}

// LockTest is one recorded test run.
type LockTest struct {
	Name   string `json:"name"`
	Result string `json:"result"`
	Detail string `json:"detail,omitempty"`
}

// GenerationLock is the generation.lock.json document written by stage/apply.
type GenerationLock struct {
	Generation string        `json:"generation"`
	CreatedUTC string        `json:"created_utc"`
	Activation string        `json:"activation"` // none|staged|active|rolled-back
	Component  LockComponent `json:"component"`
	Tests      []LockTest    `json:"tests"`
	Notes      []string      `json:"notes,omitempty"`

	// Components is the legacy P2 multi-component schema; the writer never
	// emits it, readers accept it (doctor/plan tolerance).
	Components []LockComponent `json:"components,omitempty"`
}

// AllComponents merges the single (P6) and multi (P2) schemas.
func (gl *GenerationLock) AllComponents() []LockComponent {
	out := append([]LockComponent{}, gl.Components...)
	if gl.Component.ID != "" {
		out = append(out, gl.Component)
	}
	return out
}

// Complete reports the doctor tolerance: a generation id and at least one
// component id.
func (gl *GenerationLock) Complete() bool {
	if gl.Generation == "" {
		return false
	}
	for _, c := range gl.AllComponents() {
		if c.ID != "" {
			return true
		}
	}
	return false
}

// WriteGenerationLock writes generation.lock.json into a staging dir.
func WriteGenerationLock(dir string, gl *GenerationLock) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(gl, "", "  ")
	if err != nil {
		return err
	}
	// atomicio: unique temp name + fsync (3A D-15; the old fixed-name temp
	// collided under concurrent writers and left recoverable garbage).
	return atomicio.Write(filepath.Join(dir, "generation.lock.json"), append(raw, '\n'), atomicio.Options{Mode: 0o644})
}

// ReadGenerationLock reads generation.lock.json from a dir.
func ReadGenerationLock(dir string) (*GenerationLock, error) {
	raw, err := os.ReadFile(filepath.Join(dir, "generation.lock.json"))
	if err != nil {
		return nil, err
	}
	var gl GenerationLock
	if err := json.Unmarshal(raw, &gl); err != nil {
		return nil, fmt.Errorf("parse generation.lock.json: %w", err)
	}
	return &gl, nil
}
