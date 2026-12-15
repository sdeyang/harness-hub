// Package config handles hub/etc config files and machine identity.
package config

import (
	"crypto/rand"
	"fmt"
	"os"
	"path/filepath"
	"regexp"

	"hub/internal/atomicio"
	"hub/internal/tomlmini"
)

// Schema is the config file schema version.
const Schema = "1"

// HubConfigPath returns hub/etc/config.toml.
func HubConfigPath(sysRoot string) string { return filepath.Join(sysRoot, "etc", "config.toml") }

// MachinePath returns hub/etc/machine.toml.
func MachinePath(sysRoot string) string { return filepath.Join(sysRoot, "etc", "machine.toml") }

// LoadTable parses a TOML file.
func LoadTable(path string) (*tomlmini.Table, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return tomlmini.Parse(f)
}

// WriteTable atomically writes a table.
func WriteTable(path string, t *tomlmini.Table) error {
	return atomicio.Write(path, []byte(t.Render()), atomicio.Options{})
}

// NewMachineID returns a random UUID v4.
func NewMachineID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16]), nil
}

var uuidRe = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// ValidMachineID reports whether s is a UUID.
func ValidMachineID(s string) bool { return uuidRe.MatchString(s) }

// MachineID reads and validates machine_id from hub/etc/machine.toml.
func MachineID(sysRoot string) (string, error) {
	t, err := LoadTable(MachinePath(sysRoot))
	if err != nil {
		return "", err
	}
	id, ok := t.Get("machine_id")
	if !ok || !ValidMachineID(id) {
		return "", fmt.Errorf("machine.toml missing or machine_id is not a valid UUID")
	}
	return id, nil
}
