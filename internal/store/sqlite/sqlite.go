// SPDX-FileCopyrightText: 2026 Luca Maroglio
// SPDX-License-Identifier: GPL-3.0-only

// Package sqlite implementa store.Store su SQLite.
package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/pressly/goose/v3"
	driver "modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/LucaMaroglio/ScribIdea/internal/store"
	"github.com/LucaMaroglio/ScribIdea/internal/store/sqlstore"
)

// Date in UTC a lunghezza fissa: l'ordine alfabetico è quello cronologico.
const timeFormat = "2006-01-02T15:04:05.000Z"

// Store aggiunge la copia del file alle operazioni comuni.
type Store struct{ *sqlstore.Store }

// Open apre il database, creando file e cartella se mancano. Il file è
// leggibile solo dal proprietario.
func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	f.Close()

	params := url.Values{
		"_pragma": {"busy_timeout(5000)", "journal_mode(WAL)", "foreign_keys(1)", "synchronous(NORMAL)"},
		// Le transazioni prendono subito il blocco in scrittura: evita errori
		// SQLITE_BUSY quando il servizio e la CLI scrivono insieme.
		"_txlock": {"immediate"},
	}
	dsn := url.URL{Scheme: "file", Path: path, RawQuery: params.Encode()}
	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return nil, err
	}
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	return &Store{sqlstore.New(db, &dialect)}, nil
}

var dialect = sqlstore.Dialect{
	Goose:      goose.DialectSQLite3,
	Migrations: "sqlite",
	Time:       func(t time.Time) any { return t.Format(timeFormat) },
	Upsert:     `ON CONFLICT (name) DO UPDATE SET value = excluded.value`,
	Search:     search,
	IsConflict: func(err error) bool {
		var e *driver.Error
		return errors.As(err, &e) && (e.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE || e.Code() == sqlite3.SQLITE_CONSTRAINT_PRIMARYKEY)
	},
}

// Backup scrive una copia coerente del database, anche con il servizio in
// funzione. Il file non deve esistere.
func (s *Store) Backup(ctx context.Context, path string) error {
	// Creato prima e vuoto, così nasce già leggibile solo dal proprietario.
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	f.Close()
	if _, err := s.DB().ExecContext(ctx, `VACUUM INTO ?`, path); err != nil {
		os.Remove(path)
		return fmt.Errorf("backup: %w", err)
	}
	return nil
}

// L'indice FTS5 è tenuto aggiornato dai trigger. Una parola nel titolo pesa
// cinque volte una parola nel testo.
func search(userID string, sq store.SearchQuery) (string, []any) {
	return `SELECT n.id, n.title, snippet(notes_fts, 1, '', '', '…', 32), n.created_at, n.updated_at, n.deleted_at
		 FROM notes_fts JOIN notes n ON n.seq = notes_fts.rowid
		 WHERE notes_fts MATCH ? AND n.user_id = ? AND n.deleted_at IS NULL
		 ORDER BY bm25(notes_fts, 5.0, 1.0), n.updated_at DESC, n.id DESC LIMIT ?`, []any{matchExpr(sq), userID, sq.Limit}
}

// matchExpr costruisce l'espressione FTS5. Ogni parola è tra virgolette, così
// gli operatori scritti dall'utente (AND, NEAR, *, ...) restano testo.
func matchExpr(sq store.SearchQuery) string {
	var parts []string
	for _, t := range sq.Terms {
		p := `"` + strings.ReplaceAll(t, `"`, `""`) + `"`
		if utf8.RuneCountInString(t) >= 3 {
			p += `*`
		}
		parts = append(parts, p)
	}
	if sq.Any {
		return strings.Join(parts, " OR ")
	}
	return strings.Join(parts, " AND ")
}
