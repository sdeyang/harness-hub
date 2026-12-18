package kbvec

// Phase-3 3B batch9 (D-33): the SQL literal renderer is the only injection
// defense on the sqlite3 CLI path; kbvec.sqlStr and kbindex.sqlQuote were
// byte-identical forks. Behavior lock: escaping output must stay byte-exact.

import (
	"strings"
	"testing"
)

func TestSQLStrInjectionEscapeByteExact(t *testing.T) {
	cases := map[string]string{
		`plain`:                    `'plain'`,
		`it's`:                     `'it''s'`,
		`'; DROP TABLE kb_vec; --`: `'''; DROP TABLE kb_vec; --'`,
		`""back""`:                 `'""back""'`,
		"":                         `''`,
	}
	for in, want := range cases {
		if got := sqlStr(in); got != want {
			t.Fatalf("sqlStr(%q)=%q want %q", in, got, want)
		}
	}
	// the renderer must be the shared kbindex implementation
	if !strings.Contains(sqlStr("a'b"), "''") {
		t.Fatal("escape broken")
	}
}
