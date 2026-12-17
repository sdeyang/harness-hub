package mcp

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"

	"hub/internal/atomicio"
	"hub/internal/domain"
)

// sharedWrite is the hub_shared_write implementation. It reuses the exact
// sequence of `hub write`:
//
//	policy check (domain.CheckWritePath: kind pattern, containment,
//	              symlink escape, device boundary)
//	  -> shared-domain content guard (no machine identity in synced files)
//	  -> inline content staged to a temp file (the --from FILE equivalent)
//	  -> atomicio.Write (flock, backup of the previous version, same-dir
//	     temp, verify, fsync, rename, dir fsync)
//	  -> post-write hash verification
//
// It returns {sha256, bytes, path} where path is relative to HUB_ROOT.
func (s *Server) sharedWrite(kind, path, content string) Result {
	abs, rel, err := SharedTarget(s.Roots, kind, path)
	if err != nil {
		return reject("%v", err)
	}
	if err := domain.SharedContentGuard(s.Roots, []byte(content)); err != nil {
		return reject("%v", err)
	}
	tmp, err := s.stageTemp(content)
	if err != nil {
		return failResult(err)
	}
	defer os.Remove(tmp)
	data, err := os.ReadFile(tmp)
	if err != nil {
		return failResult(err)
	}
	sum := sha256.Sum256(data)
	sha := hex.EncodeToString(sum[:])

	if err := atomicio.Write(abs, data, atomicio.Options{
		BackupDir: filepath.Join(s.Roots.Sys, "var", "backup"),
		BackupRel: rel,
	}); err != nil {
		return failResult(err)
	}

	back, err := os.ReadFile(abs)
	if err != nil {
		return failResult(fmt.Errorf("post-write read-back failed: %w", err))
	}
	backSum := sha256.Sum256(back)
	if hex.EncodeToString(backSum[:]) != sha {
		return failResult(fmt.Errorf("post-write verification failed for %s", abs))
	}
	res := okJSON(map[string]any{"sha256": sha, "bytes": len(data), "path": rel})
	res.Audit = map[string]any{"path": rel, "sha256": sha, "bytes": len(data), "kind": kind}
	return res
}
