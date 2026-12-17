// P5 doctor checks: machine identity vs session shards, append-only event
// discipline, CAS blob integrity, and the sync boundary contract. All are
// read-only; an absent exchange layer is a pass, not a warning, so a fresh
// machine stays at exit 0.
package doctor

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"hub/internal/cas"
	"hub/internal/config"
	"hub/internal/root"
	"hub/internal/session"
	"hub/internal/synclayer"
)

func p5Checks(rep *report, r *root.Roots) {
	// session shards: shard directories must be named by a machine-id, sealed
	// shards must carry a manifest, and no event_id may repeat locally.
	base := session.SessionsRoot(r)
	if _, err := os.Stat(base); err != nil && errors.Is(err, os.ErrNotExist) {
		rep.add("session-shards", "pass", "warn", "no session shards yet")
	} else if err != nil {
		rep.add("session-shards", "warn", "warn", fmt.Sprintf("sessions root unreadable: %v (cannot verify shards)", err))
	} else {
		var problems []string
		mid, midErr := config.MachineID(r.Sys)
		harnesses, herr := os.ReadDir(base)
		if herr != nil {
			problems = append(problems, fmt.Sprintf("sessions root unreadable: %v", herr))
		}
		for _, h := range harnesses {
			if !h.IsDir() {
				problems = append(problems, "stray file in sessions root: "+h.Name())
				continue
			}
			devs, derr := os.ReadDir(filepath.Join(base, h.Name()))
			if derr != nil {
				problems = append(problems, fmt.Sprintf("%s unreadable: %v", h.Name(), derr))
			}
			for _, d := range devs {
				if !d.IsDir() {
					problems = append(problems, h.Name()+"/"+d.Name()+" (expected <machine-id>/ dir)")
					continue
				}
				if !config.ValidMachineID(d.Name()) {
					problems = append(problems, h.Name()+"/"+d.Name()+" is not a machine-id (UUID)")
					continue
				}
				if midErr == nil && d.Name() == mid {
					ents, eerr := os.ReadDir(filepath.Join(base, h.Name(), d.Name()))
					if eerr != nil {
						problems = append(problems, fmt.Sprintf("%s/%s unreadable: %v", h.Name(), d.Name(), eerr))
					}
					for _, e := range ents {
						if strings.HasSuffix(e.Name(), session.SealedExt) {
							man := strings.TrimSuffix(e.Name(), session.SealedExt) + session.ManifestExt
							if _, err := os.Stat(filepath.Join(base, h.Name(), d.Name(), man)); err != nil {
								problems = append(problems, h.Name()+"/"+d.Name()+"/"+e.Name()+" has no manifest")
							}
						}
					}
				}
			}
		}
		if dups, err := session.DuplicateEventIDs(r); err == nil {
			for h, list := range dups {
				problems = append(problems, "duplicate event_id in harness "+h+": "+strings.Join(list, " "))
			}
		}
		if len(problems) == 0 {
			rep.add("session-shards", "pass", "warn", "one shard dir per machine-id; sealed shards have manifests; no duplicate event_id")
		} else {
			rep.add("session-shards", "warn", "warn", strings.Join(problems, "; "))
		}
	}

	// CAS blob integrity
	if _, err := os.Stat(cas.DataRoot(r)); err != nil {
		rep.add("cas-blobs", "pass", "warn", "no CAS store yet")
	} else {
		checked, corrupt, err := cas.Verify(r)
		if err != nil {
			rep.add("cas-blobs", "warn", "warn", err.Error())
		} else if len(corrupt) > 0 {
			rep.add("cas-blobs", "warn", "warn", strings.Join(corrupt, " "))
		} else {
			rep.add("cas-blobs", "pass", "warn", fmt.Sprintf("%d blob(s) match their content hash", checked))
		}
	}

	// sync boundary contract: the suggestion template must exist and exclude .git
	tp := synclayer.TemplatePathFor(r)
	b, err := os.ReadFile(tp)
	switch {
	case err != nil:
		rep.add("sync-boundary", "warn", "warn", tp+" missing (hub sync template)")
	case !strings.Contains(string(b), ".git/"):
		rep.add("sync-boundary", "warn", "warn", tp+" does not exclude .git/")
	default:
		rep.add("sync-boundary", "pass", "warn", tp+" excludes .git/ (suggestion only; .stignore is user-owned)")
	}
}
