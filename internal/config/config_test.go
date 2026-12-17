// SPDX-FileCopyrightText: 2026 Luca Maroglio
// SPDX-License-Identifier: GPL-3.0-only

package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func load(t *testing.T, text string) (*Config, string, error) {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	c, err := Load(path)
	return c, dir, err
}

func TestDefaultsAndRelativePath(t *testing.T) {
	c, dir, err := load(t, "database:\n  dsn: data/x.db\n")
	if err != nil {
		t.Fatal(err)
	}
	if c.Server.Listen != "127.0.0.1:8080" || c.Database.Driver != "sqlite" || c.Notes.MaxContentBytes != 102400 {
		t.Fatalf("valori predefiniti errati: %+v", c)
	}
	if c.Database.DSN != filepath.Join(dir, "data/x.db") {
		t.Fatalf("percorso %q", c.Database.DSN)
	}
}

func TestExampleIsValid(t *testing.T) {
	for _, p := range []string{"../../config.example.yaml", "../../packaging/config.yaml"} {
		if c, err := Load(p); err != nil || c.Database.Driver != "sqlite" {
			t.Errorf("%s: %v %v", p, c, err)
		}
	}
}

func TestInvalid(t *testing.T) {
	cases := map[string]string{
		"":                                  "dsn is required",
		"database: {dsn: x, drivr: sqlite}": "drivr",
		"database: {dsn: x}\nregistration: {mode: closed}":   "registration.mode",
		"database: {dsn: x}\nweb: {listen: a}":               "web.listen",
		"database: {dsn: x}\nnotes: {max_per_user: -1}":      "negative",
		"database: {dsn: x, driver: oracle}":                 "unknown driver",
		"database: {dsn: x}\nserver: {listen: a}":            "server.listen",
		"database: {dsn: x}\nlog: {level: all}":              "log.level",
		"database: {dsn: x}\nnotes: {max_content_bytes: -1}": "max_content_bytes",
	}
	for text, want := range cases {
		if _, _, err := load(t, text); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q: errore %v, atteso %q", text, err, want)
		}
	}
}

// La variabile d'ambiente prevale sul file e, con i database esterni, il DSN
// non è un percorso.
func TestDatabaseDSN(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte("database: {driver: postgres, dsn: \"postgres://a/b\"}"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"postgres://a/b", "postgres://c/d"} {
		c, err := Load(path)
		if err != nil || c.Database.DSN != want {
			t.Fatalf("%v %v", c, err)
		}
		t.Setenv("SCRIBIDEA_DATABASE_DSN", "postgres://c/d")
	}
}
