// SPDX-FileCopyrightText: 2026 Luca Maroglio
// SPDX-License-Identifier: GPL-3.0-only

// Package archive crea i backup e sposta i dati da un database all'altro.
package archive

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/LucaMaroglio/ScribIdea/internal/store"
)

const (
	backupPrefix = "scribidea-"
	fileSuffix   = ".db"
	exportSuffix = ".jsonl"

	format  = "scribidea-export"
	version = 1
)

// Backup salva i dati in dir e restituisce il percorso del file: una copia del
// database con SQLite, un'esportazione con gli altri.
func Backup(ctx context.Context, s store.Store, dir string) (string, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", err
	}
	path := filepath.Join(dir, backupPrefix+time.Now().Format("20060102-150405.000"))
	if b, ok := s.(store.FileBackup); ok {
		path += fileSuffix
		return path, b.Backup(ctx, path)
	}
	path += exportSuffix
	return path, ExportFile(ctx, s, path)
}

// ExportFile scrive un'esportazione in un file nuovo, leggibile solo dal
// proprietario, e non ne lascia uno incompleto.
func ExportFile(ctx context.Context, s store.Store, path string) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if err := errors.Join(Export(ctx, s, f), f.Close()); err != nil {
		os.Remove(path)
		return err
	}
	return nil
}

type File struct {
	Name string
	Size int64
	Time time.Time
}

// KB restituisce la dimensione arrotondata per eccesso.
func (f File) KB() int64 { return (f.Size + 1023) / 1024 }

// Backups elenca i backup presenti, dal più recente.
func Backups(dir string) ([]File, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var files []File
	for _, e := range entries {
		ext := filepath.Ext(e.Name())
		if !strings.HasPrefix(e.Name(), backupPrefix) || (ext != fileSuffix && ext != exportSuffix) {
			continue
		}
		if info, err := e.Info(); err == nil {
			files = append(files, File{e.Name(), info.Size(), info.ModTime()})
		}
	}
	slices.Reverse(files) // ReadDir ordina per nome, che contiene la data
	return files, nil
}

// Il file di esportazione contiene un oggetto JSON per riga: un'intestazione,
// i dati e una riga finale con il conteggio, che rivela un file troncato.
type line struct {
	Type string `json:"type"`
	Data any    `json:"data"`
}

type header struct {
	Format  string    `json:"format"`
	Version int       `json:"version"`
	Created time.Time `json:"created"`
}

type setting struct{ Name, Value string }

// Impostazioni modificabili dall'interfaccia, da portare nel nuovo database.
var settingNames = []string{"registration.mode"}

// Export scrive tutti i dati tranne le sessioni web. Password e token sono
// presenti solo come hash.
func Export(ctx context.Context, s store.Store, w io.Writer) error {
	out := bufio.NewWriter(w)
	enc := json.NewEncoder(out)
	count := 0
	put := func(kind string, v any) error {
		count++
		return enc.Encode(line{kind, v})
	}
	if err := enc.Encode(line{"header", header{format, version, store.Now()}}); err != nil {
		return err
	}
	// La transazione rende coerenti fra loro le letture.
	err := s.InTx(ctx, func(q store.Queries) error {
		for _, name := range settingNames {
			v, err := q.Setting(ctx, name)
			if errors.Is(err, store.ErrNotFound) {
				continue
			}
			if err != nil {
				return err
			}
			if err := put("setting", setting{name, v}); err != nil {
				return err
			}
		}
		users, err := q.ListUsers(ctx)
		if err != nil {
			return err
		}
		for _, u := range users {
			if err := put("user", u.User); err != nil {
				return err
			}
			tokens, err := q.ListTokens(ctx, u.ID)
			if err != nil {
				return err
			}
			for _, t := range tokens {
				if err := put("token", t); err != nil {
					return err
				}
			}
		}
		if err := q.EachNote(ctx, func(n store.Note) error { return put("note", n) }); err != nil {
			return err
		}
		if err := q.EachRevision(ctx, func(r store.Revision) error { return put("revision", r) }); err != nil {
			return err
		}
		return q.EachAudit(ctx, func(e store.AuditEntry) error { return put("audit", e) })
	})
	if err != nil {
		return err
	}
	if err := enc.Encode(line{"end", count}); err != nil {
		return err
	}
	return out.Flush()
}

// Import carica un'esportazione in un database senza utenti. In caso di errore
// non resta alcun dato.
func Import(ctx context.Context, s store.Store, r io.Reader) (int, error) {
	dec := json.NewDecoder(bufio.NewReader(r))
	count := 0
	err := s.InTx(ctx, func(q store.Queries) error {
		users, err := q.ListUsers(ctx)
		if err != nil {
			return err
		}
		if len(users) > 0 {
			return errors.New("the database already contains users: import into a new one")
		}
		for first := true; ; first = false {
			var l struct {
				Type string          `json:"type"`
				Data json.RawMessage `json:"data"`
			}
			if err := dec.Decode(&l); err != nil {
				if errors.Is(err, io.EOF) {
					return errors.New("the file is incomplete")
				}
				return fmt.Errorf("the file is not valid: %w", err)
			}
			if first {
				var h header
				if json.Unmarshal(l.Data, &h) != nil || l.Type != "header" || h.Format != format {
					return errors.New("the file is not a ScribIdea export")
				}
				if h.Version != version {
					return fmt.Errorf("unsupported export version %d", h.Version)
				}
				continue
			}
			if l.Type == "end" {
				var want int
				if err := json.Unmarshal(l.Data, &want); err != nil || want != count {
					return errors.New("the file is incomplete")
				}
				return nil
			}
			if err := load(ctx, q, l.Type, l.Data); err != nil {
				return fmt.Errorf("item %d (%s): %w", count+1, l.Type, err)
			}
			count++
		}
	})
	return count, err
}

func load(ctx context.Context, q store.Queries, kind string, data []byte) error {
	switch kind {
	case "setting":
		return decode(data, func(v setting) error { return q.SetSetting(ctx, v.Name, v.Value) })
	case "user":
		return decode(data, func(v store.User) error { return q.CreateUser(ctx, v) })
	case "token":
		return decode(data, func(v store.Token) error { return q.CreateToken(ctx, v) })
	case "note":
		return decode(data, func(v store.Note) error { return q.CreateNote(ctx, v) })
	case "revision":
		return decode(data, func(v store.Revision) error { return q.CreateRevision(ctx, v) })
	case "audit":
		return decode(data, func(v store.AuditEntry) error { return q.AppendAudit(ctx, v) })
	}
	return errors.New("unknown type")
}

func decode[T any](data []byte, save func(T) error) error {
	var v T
	if err := json.Unmarshal(data, &v); err != nil {
		return err
	}
	return save(v)
}
