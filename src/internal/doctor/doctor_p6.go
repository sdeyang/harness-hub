// P6 doctor checks: update lock residue, staging integrity, generation.lock
// vs current consistency, and backup availability. All read-only; absent
// state is a pass (zero-activation is the expected end state in P6).
package doctor

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"syscall"

	"hub/internal/root"
	"hub/internal/uplock"
)

func p6Checks(rep *report, r *root.Roots) {
	// 1. Update lock: stale lock (holder dead) is a warning; no lock is a pass.
	lockPath := uplock.Path(r.Sys)
	st := uplock.Probe(r.Sys)
	switch {
	case !st.Exists:
		rep.add("update-lock", "pass", "warn", "no update lock present")
	case st.Held:
		rep.add("update-lock", "pass", "warn", "update lock actively held (transaction in progress)")
	case st.Stale:
		who := "unknown holder"
		if st.Holder != nil {
			who = fmt.Sprintf("pid=%d op=%s", st.Holder.PID, st.Holder.Operation)
		}
		rep.add("update-lock", "warn", "warn", fmt.Sprintf("stale update lock: %s (holder dead, reclaimable: %s)", who, lockPath))
	default:
		rep.add("update-lock", "pass", "warn", "update lock state indeterminate")
	}

	// 2. Staging integrity: every staging generation dir must have a parseable
	// generation.lock.json. Absent staging is a pass. Handles both P2 schema
	// (components[] array) and P6 schema (component{} singular).
	stagingRoot := filepath.Join(r.Sys, "var", "integrations", "staging")
	entries, err := os.ReadDir(stagingRoot)
	if err != nil && errors.Is(err, os.ErrNotExist) {
		rep.add("staging-integrity", "pass", "warn", "no staging directory yet")
	} else if err != nil {
		rep.add("staging-integrity", "warn", "warn", fmt.Sprintf("staging directory unreadable: %v (cannot verify integrity)", err))
	} else {
		var problems []string
		count := 0
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			count++
			glPath := filepath.Join(stagingRoot, e.Name(), "generation.lock.json")
			raw, err := os.ReadFile(glPath)
			if err != nil {
				problems = append(problems, e.Name()+": missing generation.lock.json")
				continue
			}
			// Parse generically: accept both P2 (components[]) and P6 (component{}) schemas
			var gl struct {
				Generation string `json:"generation"`
				Component  *struct {
					ID string `json:"id"`
				} `json:"component"`
				Components *[]struct {
					ID string `json:"id"`
				} `json:"components"`
			}
			if err := json.Unmarshal(raw, &gl); err != nil {
				problems = append(problems, e.Name()+": unparsable generation.lock.json")
				continue
			}
			hasID := gl.Component != nil && gl.Component.ID != ""
			if !hasID && gl.Components != nil && len(*gl.Components) > 0 {
				hasID = (*gl.Components)[0].ID != ""
			}
			if gl.Generation == "" || !hasID {
				problems = append(problems, e.Name()+": generation.lock.json incomplete (no generation id or component id)")
			}
		}
		if len(problems) > 0 {
			rep.add("staging-integrity", "warn", "warn", fmt.Sprintf("%d generation(s), problems: %v", count, problems))
		} else {
			rep.add("staging-integrity", "pass", "warn", fmt.Sprintf("%d generation(s) all have valid generation.lock.json", count))
		}
	}

	// 3. Generation consistency: if current exists, its target must have a
	// valid generation.lock.json. If current is absent (expected in P6), pass.
	currentPath := filepath.Join(r.Sys, "var", "integrations", "current")
	target, err := os.Readlink(currentPath)
	if err != nil {
		// current absent = zero activation = expected pass
		rep.add("generation-consistency", "pass", "warn", "current pointer absent (zero activation maintained)")
	} else {
		glPath := filepath.Join(target, "generation.lock.json")
		if _, err := os.Stat(glPath); err != nil {
			rep.add("generation-consistency", "warn", "warn", fmt.Sprintf("current -> %s but no generation.lock.json at target", target))
		} else {
			rep.add("generation-consistency", "pass", "warn", fmt.Sprintf("current -> %s with valid generation.lock.json", target))
		}
	}

	// 4. Backup availability: hub/var/backup/ must exist or be creatable.
	backupDir := filepath.Join(r.Sys, "var", "backup")
	if _, err := os.Stat(backupDir); err != nil {
		// Not yet created: check if parent exists (creatable)
		parent := filepath.Dir(backupDir)
		if _, perr := os.Stat(parent); perr == nil {
			rep.add("backup-availability", "pass", "warn", "backup dir not yet created (parent exists, creatable)")
		} else {
			rep.add("backup-availability", "warn", "warn", "backup parent dir missing")
		}
	} else {
		// Check writability WITHOUT writing (audit 03 D5): this package is
		// documented "All read-only", runs under `hub status` and
		// `hub_doctor`, and the old probe file landed in the rollback
		// evidence dir (gc counted the residue; concurrent runs raced).
		if aerr := syscall.Access(backupDir, 0x2 /* W_OK */); aerr != nil {
			rep.add("backup-availability", "warn", "warn", fmt.Sprintf("backup dir not writable: %v", aerr))
		} else {
			rep.add("backup-availability", "pass", "warn", "backup dir exists and is writable")
		}
	}
}
