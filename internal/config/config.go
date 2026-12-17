// SPDX-FileCopyrightText: 2026 Luca Maroglio
// SPDX-License-Identifier: GPL-3.0-only

// Package config legge e valida il file di configurazione YAML.
package config

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"

	"gopkg.in/yaml.v3"
)

// DefaultPaths elenca i percorsi cercati, in ordine, quando --config non è
// indicato.
var DefaultPaths = []string{"config.yaml", "/etc/scribidea/config.yaml"}

type Config struct {
	Server   Server   `yaml:"server"`
	Database Database `yaml:"database"`
	Notes    Notes    `yaml:"notes"`
	Log      Log      `yaml:"log"`
}

type Server struct {
	Listen string `yaml:"listen"`
	// AllowedHosts elenca i nomi host accettati oltre a quelli locali, ad
	// esempio il dominio pubblico quando c'è un reverse proxy davanti.
	AllowedHosts []string `yaml:"allowed_hosts"`
}

type Database struct {
	Driver string `yaml:"driver"`
	DSN    string `yaml:"dsn"`
}

type Notes struct {
	MaxContentBytes int `yaml:"max_content_bytes"`
}

type Log struct {
	Level string `yaml:"level"`
}

func defaults() Config {
	return Config{
		Server:   Server{Listen: "127.0.0.1:8080"},
		Database: Database{Driver: "sqlite"},
		Notes:    Notes{MaxContentBytes: 100 * 1024},
		Log:      Log{Level: "info"},
	}
}

// Find restituisce il file da usare: quello indicato, oppure la variabile
// SCRIBIDEA_CONFIG, oppure il primo esistente fra DefaultPaths.
func Find(explicit string) (string, error) {
	if explicit != "" {
		return explicit, nil
	}
	if env := os.Getenv("SCRIBIDEA_CONFIG"); env != "" {
		return env, nil
	}
	for _, p := range DefaultPaths {
		if _, err := os.Stat(p); err == nil {
			return p, nil
		}
	}
	return "", fmt.Errorf("no configuration file found (looked for %s): copy config.example.yaml or use --config",
		strings.Join(DefaultPaths, ", "))
}

// Load legge il file. Un percorso SQLite relativo viene risolto rispetto alla
// cartella del file di configurazione, non a quella corrente.
func Load(path string) (*Config, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, err
	}
	cfg := defaults()
	dec := yaml.NewDecoder(bytes.NewReader(data))
	dec.KnownFields(true) // un nome scritto male è un errore, non un valore ignorato
	if err := dec.Decode(&cfg); err != nil && !errors.Is(err, io.EOF) {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if err := cfg.validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if cfg.Database.Driver == "sqlite" && !filepath.IsAbs(cfg.Database.DSN) {
		base, err := filepath.Abs(filepath.Dir(path))
		if err != nil {
			return nil, err
		}
		cfg.Database.DSN = filepath.Join(base, cfg.Database.DSN)
	}
	return &cfg, nil
}

func (c *Config) validate() error {
	if _, _, err := net.SplitHostPort(c.Server.Listen); err != nil {
		return fmt.Errorf("server.listen: %w", err)
	}
	switch c.Database.Driver {
	case "sqlite":
	case "postgres", "mariadb":
		return fmt.Errorf("database.driver: %q is not available yet, use sqlite", c.Database.Driver)
	default:
		return fmt.Errorf("database.driver: unknown driver %q", c.Database.Driver)
	}
	if c.Database.DSN == "" {
		return errors.New("database.dsn is required")
	}
	if c.Notes.MaxContentBytes <= 0 {
		return errors.New("notes.max_content_bytes must be positive")
	}
	switch c.Log.Level {
	case "debug", "info", "warn", "error":
	default:
		return fmt.Errorf("log.level: unknown level %q", c.Log.Level)
	}
	return nil
}
