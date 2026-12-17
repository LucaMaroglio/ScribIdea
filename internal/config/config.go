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
	Server       Server       `yaml:"server"`
	Web          Web          `yaml:"web"`
	Registration Registration `yaml:"registration"`
	Database     Database     `yaml:"database"`
	Notes        Notes        `yaml:"notes"`
	Backup       Backup       `yaml:"backup"`
	Log          Log          `yaml:"log"`
}

type Server struct {
	Listen string `yaml:"listen"`
	// AllowedHosts elenca i nomi host accettati oltre a quelli locali, ad
	// esempio il dominio pubblico quando c'è un reverse proxy davanti.
	AllowedHosts []string `yaml:"allowed_hosts"`
	// BehindProxy indica che le richieste arrivano da un reverse proxy HTTPS.
	BehindProxy       bool `yaml:"behind_proxy"`
	RequestsPerMinute int  `yaml:"requests_per_minute"`
}

// Web è l'interfaccia di gestione, su un indirizzo separato da MCP.
type Web struct {
	Enabled bool   `yaml:"enabled"`
	Listen  string `yaml:"listen"`
}

type Registration struct {
	Mode string `yaml:"mode"`
}

type Backup struct {
	Dir string `yaml:"dir"`
}

type Database struct {
	Driver string `yaml:"driver"`
	DSN    string `yaml:"dsn"`
}

type Notes struct {
	MaxContentBytes int `yaml:"max_content_bytes"`
	MaxPerUser      int `yaml:"max_per_user"`
}

type Log struct {
	Level string `yaml:"level"`
}

func defaults() Config {
	return Config{
		Server:       Server{Listen: "127.0.0.1:8080", RequestsPerMinute: 120},
		Web:          Web{Enabled: true, Listen: "127.0.0.1:8081"},
		Registration: Registration{Mode: "approval"},
		Database:     Database{Driver: "sqlite"},
		Notes:        Notes{MaxContentBytes: 100 * 1024, MaxPerUser: 10_000},
		Backup:       Backup{Dir: "backups"},
		Log:          Log{Level: "info"},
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

// Load legge il file. I percorsi relativi partono dalla cartella del file di
// configurazione, non da quella corrente.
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
	// Le variabili d'ambiente permettono di tenere la password fuori dal file.
	if v := os.Getenv("SCRIBIDEA_DATABASE_DRIVER"); v != "" {
		cfg.Database.Driver = v
	}
	if v := os.Getenv("SCRIBIDEA_DATABASE_DSN"); v != "" {
		cfg.Database.DSN = v
	}
	if err := cfg.validate(); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	base, err := filepath.Abs(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	paths := []*string{&cfg.Backup.Dir}
	if cfg.Database.Driver == "sqlite" {
		paths = append(paths, &cfg.Database.DSN)
	}
	for _, p := range paths {
		if !filepath.IsAbs(*p) {
			*p = filepath.Join(base, *p)
		}
	}
	return &cfg, nil
}

func (c *Config) validate() error {
	if _, _, err := net.SplitHostPort(c.Server.Listen); err != nil {
		return fmt.Errorf("server.listen: %w", err)
	}
	if _, _, err := net.SplitHostPort(c.Web.Listen); err != nil && c.Web.Enabled {
		return fmt.Errorf("web.listen: %w", err)
	}
	if c.Registration.Mode != "open" && c.Registration.Mode != "approval" {
		return fmt.Errorf("registration.mode: unknown mode %q", c.Registration.Mode)
	}
	if c.Server.RequestsPerMinute < 0 || c.Notes.MaxPerUser < 0 {
		return errors.New("limits cannot be negative (0 means no limit)")
	}
	if c.Backup.Dir == "" {
		return errors.New("backup.dir is required")
	}
	switch c.Database.Driver {
	case "sqlite", "postgres", "mariadb":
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
