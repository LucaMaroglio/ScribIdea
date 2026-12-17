// SPDX-FileCopyrightText: 2026 Luca Maroglio
// SPDX-License-Identifier: GPL-3.0-only

// Package mariadb implementa store.Store su MariaDB.
package mariadb

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/go-sql-driver/mysql"
	"github.com/pressly/goose/v3"

	"github.com/LucaMaroglio/ScribIdea/internal/store"
	"github.com/LucaMaroglio/ScribIdea/internal/store/sqlstore"
)

const duplicateEntry = 1062

var dialect = sqlstore.Dialect{
	Goose:      goose.DialectMySQL,
	Migrations: "mariadb",
	Upsert:     `ON DUPLICATE KEY UPDATE value = VALUES(value)`,
	BeginTx:    `SELECT id FROM tx_lock FOR UPDATE`,
	Lock:       `SELECT GET_LOCK('scribidea_migrate', 60)`,
	Unlock:     `SELECT RELEASE_LOCK('scribidea_migrate')`,
	Index:      index,
	Search:     search,
	IsConflict: func(err error) bool {
		var e *mysql.MySQLError
		return errors.As(err, &e) && e.Number == duplicateEntry
	},
}

// Open prepara la connessione; dsn ha la forma utente:password@tcp(host:3306)/database.
func Open(dsn string) (*sqlstore.Store, error) {
	cfg, err := mysql.ParseDSN(dsn)
	if err != nil {
		return nil, fmt.Errorf("database.dsn: %w", err)
	}
	if cfg.DBName == "" {
		return nil, errors.New("database.dsn: the database name is missing")
	}
	cfg.ParseTime = true
	cfg.Loc = time.UTC
	cfg.ClientFoundRows = true // conta le righe trovate, anche se non cambiano
	if cfg.Params == nil {
		cfg.Params = map[string]string{}
	}
	cfg.Params["sql_mode"] = "'STRICT_ALL_TABLES,NO_ENGINE_SUBSTITUTION'"
	cfg.Params["time_zone"] = "'+00:00'"
	cfg.Collation = "utf8mb4_bin"
	connector, err := mysql.NewConnector(cfg)
	if err != nil {
		return nil, fmt.Errorf("database.dsn: %w", err)
	}
	db := sql.OpenDB(connector)
	db.SetMaxOpenConns(10)
	// Il server chiude le connessioni inattive: si rinnovano prima.
	db.SetConnMaxLifetime(3 * time.Minute)

	var v string
	if err := db.QueryRowContext(context.Background(), `SELECT VERSION()`).Scan(&v); err != nil {
		db.Close()
		return nil, fmt.Errorf("connect to MariaDB: %w", err)
	}
	if !strings.Contains(v, "MariaDB") {
		db.Close()
		return nil, fmt.Errorf("the server is not MariaDB (version %s)", v)
	}
	return sqlstore.New(db, &dialect), nil
}

const (
	// L'indice FULLTEXT ignora le parole di una o due lettere e un elenco di
	// parole comuni. Un prefisso fisso davanti a ogni parola evita entrambe le
	// esclusioni senza cambiare la configurazione del server.
	wordPrefix = "zzz"
	// Il titolo è ripetuto per dargli più peso nell'ordine dei risultati.
	titleWeight = 5
)

func index(title, content string) string {
	var b strings.Builder
	add := func(words []string) {
		for _, w := range words {
			b.WriteString(wordPrefix + w + " ")
		}
	}
	words := sqlstore.Words(title)
	for range titleWeight {
		add(words)
	}
	add(sqlstore.Words(content))
	return b.String()
}

func search(userID string, sq store.SearchQuery) (string, []any) {
	expr := queryExpr(sq)
	return `SELECT id, title, content, created_at, updated_at, deleted_at FROM notes
		WHERE MATCH (search) AGAINST (? IN BOOLEAN MODE) AND user_id = ? AND deleted_at IS NULL
		ORDER BY MATCH (search) AGAINST (? IN BOOLEAN MODE) DESC, updated_at DESC, id DESC LIMIT ?`,
		[]any{expr, userID, expr, sq.Limit}
}

// queryExpr costruisce l'espressione booleana. Di un termine che contiene più
// parole, come "e-mail", servono tutte.
func queryExpr(sq store.SearchQuery) string {
	var terms []string
	for _, t := range sq.Terms {
		words := sqlstore.Words(t)
		if len(words) == 0 {
			continue
		}
		for i, w := range words {
			words[i] = "+" + wordPrefix + w
			if i == len(words)-1 && utf8.RuneCountInString(t) >= sqlstore.PrefixChars {
				words[i] += "*"
			}
		}
		term := strings.Join(words, " ")
		if sq.Any {
			term = "(" + term + ")"
		}
		terms = append(terms, term)
	}
	return strings.Join(terms, " ")
}
