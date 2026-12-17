package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"hub/internal/tomlmini"
)

func TestNewMachineIDIsValidUUIDv4(t *testing.T) {
	id, err := NewMachineID()
	if err != nil {
		t.Fatalf("NewMachineID: %v", err)
	}
	if !ValidMachineID(id) {
		t.Fatalf("NewMachineID produced invalid UUID: %q", id)
	}
	// UUID v4: version nibble (index 14) == '4', variant nibble (index 19) in {8,9,a,b}.
	if id[14] != '4' {
		t.Errorf("version nibble = %q, want '4'", id[14])
	}
	if v := id[19]; v != '8' && v != '9' && v != 'a' && v != 'b' {
		t.Errorf("variant nibble = %q, want one of 8/9/a/b", v)
	}
	other, err := NewMachineID()
	if err != nil {
		t.Fatalf("second NewMachineID: %v", err)
	}
	if other == id {
		t.Errorf("NewMachineID returned duplicate id %q", id)
	}
}

func TestValidMachineID(t *testing.T) {
	good := "7a3f9c2e-3114-49db-bc39-1e2d3c4b5a69"
	if !ValidMachineID(good) {
		t.Errorf("expected %q to be valid", good)
	}
	for _, bad := range []string{
		"",
		strings.ToUpper(good),
		"7a3f9c2e-3114-49db-bc39-ca6e9ec3610",   // too short
		"7a3f9c2e-3114-49db-bc39-1e2d3c4b5a690", // too long
		"7a3f9c2e_3114_49db_bc39_1e2d3c4b5a69",  // wrong separators
		"zz16911d-3114-49db-bc39-1e2d3c4b5a69",  // non-hex
	} {
		if ValidMachineID(bad) {
			t.Errorf("expected %q to be invalid", bad)
		}
	}
}

func TestMachineIDReadsAndValidates(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "etc"), 0o755); err != nil {
		t.Fatal(err)
	}
	id := "7a3f9c2e-3114-49db-bc39-1e2d3c4b5a69"

	// Missing file -> error.
	if _, err := MachineID(root); err == nil {
		t.Error("expected error for missing machine.toml")
	}

	tbl := tomlmini.New()
	tbl.Set("machine_id", id)
	tbl.Set("hostname", "primary")
	if err := WriteTable(MachinePath(root), tbl); err != nil {
		t.Fatal(err)
	}
	got, err := MachineID(root)
	if err != nil {
		t.Fatalf("MachineID: %v", err)
	}
	if got != id {
		t.Errorf("MachineID = %q, want %q", got, id)
	}

	// Invalid id -> error.
	bad := tomlmini.New()
	bad.Set("machine_id", "not-a-uuid")
	if err := WriteTable(MachinePath(root), bad); err != nil {
		t.Fatal(err)
	}
	if _, err := MachineID(root); err == nil {
		t.Error("expected error for invalid machine_id")
	}
}

func TestLoadWriteTableRoundTrip(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "config.toml")
	tbl := tomlmini.New()
	tbl.Set("root", "/home/user/harness-hub")
	tbl.Set("schema", Schema)
	if err := WriteTable(path, tbl); err != nil {
		t.Fatal(err)
	}
	got, err := LoadTable(path)
	if err != nil {
		t.Fatalf("LoadTable: %v", err)
	}
	for _, k := range []string{"root", "schema"} {
		_, ok := got.Get(k)
		if !ok {
			t.Errorf("key %q missing after round-trip", k)
		}
	}
	if v, _ := got.Get("root"); v != "/home/user/harness-hub" {
		t.Errorf("root = %q", v)
	}
	// Missing file -> error.
	if _, err := LoadTable(filepath.Join(root, "nope.toml")); err == nil {
		t.Error("expected error for missing file")
	}
}
