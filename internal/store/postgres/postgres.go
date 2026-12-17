// SPDX-FileCopyrightText: 2026 Luca Maroglio
// SPDX-License-Identifier: GPL-3.0-only

// Package postgres implementa store.Store su PostgreSQL.
package postgres

import (
	"errors"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/pressly/goose/v3"

	"github.com/LucaMaroglio/ScribIdea/internal/store"
	"github.com/LucaMaroglio/ScribIdea/internal/store/sqlstore"
)

const uniqueViolation = "23505"

var dialect = sqlstore.Dialect{
	Goose:      goose.DialectPostgres,
	Migrations: "postgres",
	Numbered:   true,
	Upsert:     `ON CONFLICT (name) DO UPDATE SET value = excluded.value`,
	BeginTx:    `SELECT id FROM tx_lock FOR UPDATE`,
	Lock:       `SELECT pg_advisory_lock(7363726962)`,
	Unlock:     `SELECT pg_advisory_unlock(7363726962)`,
	Index:      vector,
	IndexCast:  `::tsvector`,
	Search:     search,
	IsConflict: func(err error) bool {
		var e *pgconn.PgError
		return errors.As(err, &e) && e.Code == uniqueViolation
	},
}

// Open prepara la connessione; dsn è un indirizzo postgres:// o un elenco di
// parametri chiave=valore.
func Open(dsn string) (*sqlstore.Store, error) {
	cfg, err := pgx.ParseConfig(dsn)
	if err != nil {
		return nil, fmt.Errorf("database.dsn: %w", err) // pgx nasconde la password
	}
	db := stdlib.OpenDB(*cfg)
	db.SetMaxOpenConns(10)
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("connect to PostgreSQL: %w", err)
	}
	return sqlstore.New(db, &dialect), nil
}

// PostgreSQL conserva al massimo 256 posizioni per parola, fino a 16383.
const (
	maxPositions = 64
	maxPosition  = 16383
)

// vector scrive un tsvector già pronto. Le parole contengono solo lettere e
// cifre, quindi non serve proteggerle. A è il peso del titolo, D quello del testo.
func vector(title, content string) string {
	positions := map[string][]string{}
	pos := 0
	add := func(text, weight string) {
		for _, w := range sqlstore.Words(text) {
			pos = min(pos+1, maxPosition)
			if len(positions[w]) < maxPositions {
				positions[w] = append(positions[w], strconv.Itoa(pos)+weight)
			}
		}
	}
	add(title, "A")
	add(content, "")
	words := make([]string, 0, len(positions))
	for w := range positions {
		words = append(words, w)
	}
	slices.Sort(words)
	var b strings.Builder
	for _, w := range words {
		b.WriteString("'" + w + "':" + strings.Join(positions[w], ",") + " ")
	}
	return b.String()
}

func search(userID string, sq store.SearchQuery) (string, []any) {
	expr := queryExpr(sq)
	// Pesi nell'ordine D, C, B, A: il titolo vale cinque volte il testo.
	return `SELECT id, title, content, created_at, updated_at, deleted_at FROM notes
		WHERE search @@ ?::tsquery AND user_id = ? AND deleted_at IS NULL
		ORDER BY ts_rank('{0.2,0.2,0.2,1}', search, ?::tsquery) DESC, updated_at DESC, id DESC LIMIT ?`,
		[]any{expr, userID, expr, sq.Limit}
}

// queryExpr costruisce il tsquery. Un termine che contiene più parole, come
// "e-mail", le richiede tutte.
func queryExpr(sq store.SearchQuery) string {
	var terms []string
	for _, t := range sq.Terms {
		words := sqlstore.Words(t)
		if len(words) == 0 {
			continue
		}
		for i, w := range words {
			words[i] = "'" + w + "'"
			if i == len(words)-1 && utf8.RuneCountInString(t) >= sqlstore.PrefixChars {
				words[i] += ":*"
			}
		}
		terms = append(terms, "("+strings.Join(words, " & ")+")")
	}
	if sq.Any {
		return strings.Join(terms, " | ")
	}
	return strings.Join(terms, " & ")
}
