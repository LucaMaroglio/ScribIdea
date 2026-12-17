// SPDX-FileCopyrightText: 2026 Luca Maroglio
// SPDX-License-Identifier: GPL-3.0-only

// Package sqlstore contiene le operazioni di store.Store comuni ai database
// SQL. Ciò che cambia da uno all'altro è descritto da Dialect.
package sqlstore

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"strconv"
	"strings"
	"time"

	"github.com/pressly/goose/v3"

	"github.com/LucaMaroglio/ScribIdea/internal/store"
	"github.com/LucaMaroglio/ScribIdea/migrations"
)

// Dialect descrive le particolarità di un database.
type Dialect struct {
	Goose      goose.Dialect
	Migrations string // cartella degli script
	// Numbered indica i segnaposto $1, $2 al posto di ?.
	Numbered bool
	// Time converte una data UTC nel valore da scrivere; nil: nessuna conversione.
	Time func(time.Time) any
	// Upsert completa un INSERT in settings quando il nome esiste già.
	Upsert string
	// BeginTx, se presente, mette in fila le transazioni.
	BeginTx string
	// Lock e Unlock evitano due aggiornamenti contemporanei dello schema.
	Lock, Unlock string
	IsConflict   func(error) bool

	// Index prepara il valore della colonna search; nil se l'indice è tenuto
	// aggiornato dal database. IndexCast è l'eventuale conversione di tipo.
	Index     func(title, content string) string
	IndexCast string
	// Search costruisce la ricerca. Il terzo campo letto è l'estratto oppure,
	// se Index è presente, il testo completo.
	Search func(userID string, sq store.SearchQuery) (query string, args []any)
}

func (d *Dialect) indexMark() string { return "?" + d.IndexCast }

func (d *Dialect) time(t time.Time) any {
	if d.Time == nil {
		return t.UTC()
	}
	return d.Time(t.UTC())
}

func (d *Dialect) timePtr(t *time.Time) any {
	if t == nil {
		return nil
	}
	return d.time(*t)
}

func (d *Dialect) translate(err error) error {
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return store.ErrNotFound
	case err != nil && d.IsConflict(err):
		return store.ErrConflict
	}
	return err
}

// Store implementa store.Store.
type Store struct {
	queries
	db *sql.DB
}

var _ store.Store = (*Store)(nil)

func New(db *sql.DB, d *Dialect) *Store {
	return &Store{queries: queries{d.conn(db), d}, db: db}
}

// DB dà accesso alla connessione per le operazioni di un solo database.
func (s *Store) DB() *sql.DB { return s.db }

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) Migrate(ctx context.Context) error {
	files, err := fs.Sub(migrations.FS, s.d.Migrations)
	if err != nil {
		return err
	}
	if s.d.Lock != "" {
		// Il blocco appartiene alla connessione, che va quindi trattenuta.
		c, err := s.db.Conn(ctx)
		if err != nil {
			return err
		}
		defer c.Close()
		if _, err := c.ExecContext(ctx, s.d.Lock); err != nil {
			return err
		}
		defer c.ExecContext(context.WithoutCancel(ctx), s.d.Unlock)
	}
	p, err := goose.NewProvider(s.d.Goose, s.db, files)
	if err != nil {
		return err
	}
	_, err = p.Up(ctx)
	return err
}

func (s *Store) InTx(ctx context.Context, fn func(store.Queries) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if s.d.BeginTx != "" {
		if _, err := tx.ExecContext(ctx, s.d.BeginTx); err != nil {
			return err
		}
	}
	if err := fn(queries{s.d.conn(tx), s.d}); err != nil {
		return err
	}
	return tx.Commit()
}

// conn è la parte comune a *sql.DB e *sql.Tx.
type conn interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func (d *Dialect) conn(c conn) conn {
	if d.Numbered {
		return numbered{c}
	}
	return c
}

// numbered riscrive i segnaposto. Le query non contengono altri punti
// interrogativi.
type numbered struct{ c conn }

func (n numbered) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return n.c.ExecContext(ctx, number(query), args...)
}

func (n numbered) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	return n.c.QueryContext(ctx, number(query), args...)
}

func (n numbered) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	return n.c.QueryRowContext(ctx, number(query), args...)
}

func number(query string) string {
	var b strings.Builder
	for i := 1; ; i++ {
		before, after, found := strings.Cut(query, "?")
		b.WriteString(before)
		if !found {
			return b.String()
		}
		b.WriteString("$" + strconv.Itoa(i))
		query = after
	}
}

// Date: SQLite le conserva come testo, gli altri database con un tipo proprio.

type timeVal struct{ t *time.Time }

func (v timeVal) Scan(src any) error {
	switch x := src.(type) {
	case time.Time:
		*v.t = x.UTC()
		return nil
	case string:
		t, err := time.Parse(time.RFC3339, x)
		*v.t = t
		return err
	}
	return fmt.Errorf("unexpected time value %T", src)
}

type timePtr struct{ t **time.Time }

func (v timePtr) Scan(src any) error {
	if src == nil {
		*v.t = nil
		return nil
	}
	var t time.Time
	if err := (timeVal{&t}).Scan(src); err != nil {
		return err
	}
	*v.t = &t
	return nil
}

// words legge un elenco salvato come parole separate da spazi.
type words struct{ list *[]string }

func (v words) Scan(src any) error {
	var s sql.NullString
	if err := s.Scan(src); err != nil {
		return err
	}
	*v.list = nil
	if s.String != "" {
		*v.list = strings.Fields(s.String)
	}
	return nil
}
