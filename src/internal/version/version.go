// Package version holds the hub binary version (single source).
package version

// Version is the hub version string.
// S3 moves the skills SSOT from the flat shared/skills root to the
// three-level tree shared/agents/<machine>/<harness>/<agent>/skills: one
// scope per agent, cross-scope same-name skills are report-only (never a
// collision), same-scope collisions still reject, and per-agent runtime
// state (.usage.json / .curator* / .locks / .hub / __pycache__ / *.pyc) is
// excluded from skill file sets. S4 adds cross-agent adopt (copy + provenance
// record .adopt.json + staleness check); the stamp becomes s4.
const Version = "0.9.2-s4"
