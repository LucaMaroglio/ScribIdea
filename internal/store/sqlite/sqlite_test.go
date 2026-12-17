// SPDX-FileCopyrightText: 2026 Luca Maroglio
// SPDX-License-Identifier: GPL-3.0-only

package sqlite

import (
	"os"
	"path/filepath"
	"sync"
	"testing"

	"github.com/LucaMaroglio/ScribIdea/internal/store"
	"github.com/LucaMaroglio/ScribIdea/internal/store/storetest"
)

// Il percorso contiene caratteri con un significato speciale negli URI.
func open(t *testing.T, dir string) *Store {
	t.Helper()
	s, err := Open(filepath.Join(dir, "dati di prova #1?", "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { s.Close() })
	return s
}

func TestStore(t *testing.T) {
	storetest.Run(t, func(t *testing.T) store.Store { return open(t, t.TempDir()) })
}

func TestFilePermissions(t *testing.T) {
	dir := t.TempDir()
	open(t, dir)
	info, err := os.Stat(filepath.Join(dir, "dati di prova #1?", "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("permessi %v", info.Mode().Perm())
	}
}

// Servizio e CLI aprono lo stesso file e possono scrivere insieme.
func TestConcurrentWriters(t *testing.T) {
	dir := t.TempDir()
	a, b := open(t, dir), open(t, dir)
	if err := a.Migrate(t.Context()); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for i := range 40 {
		s := a
		if i%2 == 1 {
			s = b
		}
		wg.Go(func() {
			err := s.InTx(t.Context(), func(q store.Queries) error {
				if _, err := q.ListAudit(t.Context(), "u", 1); err != nil {
					return err
				}
				return q.AppendAudit(t.Context(), store.AuditEntry{ID: store.NewID(), UserID: "u", Action: "x", CreatedAt: store.Now()})
			})
			if err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	list, err := b.ListAudit(t.Context(), "u", 100)
	if err != nil || len(list) != 40 {
		t.Fatalf("%d righe, errore %v", len(list), err)
	}
}
