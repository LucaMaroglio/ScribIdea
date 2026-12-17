// SPDX-FileCopyrightText: 2026 Luca Maroglio
// SPDX-License-Identifier: GPL-3.0-only

package postgres

import (
	"strings"
	"testing"

	"github.com/LucaMaroglio/ScribIdea/internal/store"
	"github.com/LucaMaroglio/ScribIdea/internal/store/storetest"
)

func TestStore(t *testing.T) {
	storetest.Run(t, func(t *testing.T) store.Store {
		s, err := Open(storetest.PostgresDSN(t))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { s.Close() })
		return s
	})
}

// Più processi avviati insieme non devono ostacolarsi nel creare lo schema.
func TestConcurrentMigrations(t *testing.T) {
	dsn := storetest.PostgresDSN(t)
	errs := make(chan error)
	for range 4 {
		go func() {
			s, err := Open(dsn)
			if err == nil {
				err = s.Migrate(t.Context())
				s.Close()
			}
			errs <- err
		}()
	}
	for range 4 {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
}

// Il messaggio d'errore finisce nel log: non deve contenere la password.
func TestErrorsHidePassword(t *testing.T) {
	for _, dsn := range badDSN {
		_, err := Open(dsn)
		if err == nil {
			t.Errorf("%s: accettato", dsn)
		} else if strings.Contains(err.Error(), "segretissima") {
			t.Errorf("password nell'errore: %v", err)
		}
	}
}

var badDSN = []string{"postgres://u:segretissima@127.0.0.1:1/x", "postgres://u:segretissima@127.0.0.1:porta/x", "host=127.0.0.1 port=1 password=segretissima x"}
