// SPDX-FileCopyrightText: 2026 Luca Maroglio
// SPDX-License-Identifier: GPL-3.0-only

package storetest

import (
	"database/sql"
	"fmt"
	"net/url"
	"os"
	"strings"
	"testing"

	// Driver usati per creare i database di prova.
	_ "github.com/go-sql-driver/mysql"
	_ "github.com/jackc/pgx/v5/stdlib"

	"github.com/LucaMaroglio/ScribIdea/internal/store"
)

// I test su PostgreSQL e MariaDB richiedono un server, indicato con queste
// variabili; senza, vengono saltati. L'utente deve poter creare schemi o
// database: ogni test ne usa uno nuovo e lo elimina alla fine.
const (
	PostgresEnv = "SCRIBIDEA_TEST_POSTGRES" // postgres://utente:password@host:porta/database
	MariaDBEnv  = "SCRIBIDEA_TEST_MARIADB"  // utente:password@tcp(host:porta)/
)

func newName() string { return "scribidea_test_" + strings.ReplaceAll(store.NewID(), "-", "") }

// PostgresDSN crea uno schema vuoto e restituisce l'indirizzo per usarlo.
func PostgresDSN(t *testing.T) string {
	dsn := server(t, PostgresEnv)
	name := newName()
	temporary(t, "pgx", dsn, "CREATE SCHEMA "+name, "DROP SCHEMA "+name+" CASCADE")
	u, err := url.Parse(dsn)
	check(t, err)
	q := u.Query()
	q.Set("search_path", name)
	u.RawQuery = q.Encode()
	return u.String()
}

// MariaDBDSN crea un database vuoto e restituisce l'indirizzo per usarlo.
func MariaDBDSN(t *testing.T) string {
	dsn := server(t, MariaDBEnv)
	name := newName()
	temporary(t, "mysql", dsn, "CREATE DATABASE "+name, "DROP DATABASE "+name)
	return fmt.Sprintf("%s%s", dsn, name)
}

func server(t *testing.T, env string) string {
	t.Helper()
	dsn := os.Getenv(env)
	if dsn == "" {
		t.Skipf("%s non impostata", env)
	}
	return dsn
}

func temporary(t *testing.T, driver, dsn, create, drop string) {
	t.Helper()
	db, err := sql.Open(driver, dsn)
	check(t, err)
	_, err = db.Exec(create)
	check(t, err)
	t.Cleanup(func() {
		if _, err := db.Exec(drop); err != nil {
			t.Error(err)
		}
		db.Close()
	})
}
