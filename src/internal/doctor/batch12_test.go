package doctor

import "testing"

// TestIsIgnoredPrefixSingleSource pins that the git-tracking forbidden
// prefixes come from hubinit.HubIgnoredDirs (audit P3 D-07).
func TestIsIgnoredPrefixSingleSource(t *testing.T) {
	for _, s := range []string{"etc/x", "var/y", "dist/bin/hub"} {
		if !isIgnoredPrefix(s) {
			t.Errorf("want ignored: %s", s)
		}
	}
	for _, s := range []string{"shared/x", "docs/y", "src/internal"} {
		if isIgnoredPrefix(s) {
			t.Errorf("want allowed: %s", s)
		}
	}
}
