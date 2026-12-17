// SPDX-FileCopyrightText: 2026 Luca Maroglio
// SPDX-License-Identifier: GPL-3.0-only

// Package storetest contiene i test che ogni implementazione di store.Store
// deve superare, così i database si comportano allo stesso modo.
package storetest

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/LucaMaroglio/ScribIdea/internal/store"
)

// Run esegue la suite. open deve restituire un database vuoto non ancora
// migrato e occuparsi di chiuderlo alla fine del test.
func Run(t *testing.T, open func(t *testing.T) store.Store) {
	tests := map[string]func(*testing.T, store.Store){
		"Migrate": testMigrate, "Users": testUsers, "Tokens": testTokens, "Notes": testNotes,
		"Isolation": testIsolation, "List": testList, "Search": testSearch, "Tx": testTx, "Audit": testAudit,
	}
	for name, fn := range tests {
		t.Run(name, func(t *testing.T) {
			s := open(t)
			check(t, s.Migrate(t.Context()))
			fn(t, s)
		})
	}
}

var base = time.Date(2026, 1, 10, 9, 30, 0, 123e6, time.UTC)

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func wantErr(t *testing.T, got, want error) {
	t.Helper()
	if !errors.Is(got, want) {
		t.Fatalf("errore %v, atteso %v", got, want)
	}
}

func equal(t *testing.T, got, want any) {
	t.Helper()
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ottenuto %+v\natteso   %+v", got, want)
	}
}

func addUser(t *testing.T, s store.Store, name string) store.User {
	t.Helper()
	u := store.User{ID: store.NewID(), Username: name, Role: store.RoleUser, Status: store.StatusActive, CreatedAt: base}
	check(t, s.CreateUser(t.Context(), u))
	return u
}

func addNote(t *testing.T, s store.Store, u store.User, title, content string, at time.Time) store.Note {
	t.Helper()
	n := store.Note{ID: store.NewID(), UserID: u.ID, Title: title, Content: content, Source: "test", CreatedAt: at, UpdatedAt: at}
	check(t, s.CreateNote(t.Context(), n))
	return n
}

func testMigrate(t *testing.T, s store.Store) {
	u := addUser(t, s, "anna")
	check(t, s.Migrate(t.Context())) // ripetuta: nessun effetto
	got, err := s.UserByID(t.Context(), u.ID)
	check(t, err)
	equal(t, got, u)
}

func testUsers(t *testing.T, s store.Store) {
	ctx := t.Context()
	approved := base.Add(time.Hour)
	u := store.User{ID: store.NewID(), Username: "anna", DisplayName: "Anna È", Email: "anna@example.com",
		Role: store.RoleAdmin, Status: store.StatusActive, PasswordHash: "x", CreatedAt: base, ApprovedAt: &approved}
	check(t, s.CreateUser(ctx, u))
	got, err := s.UserByUsername(ctx, "anna")
	check(t, err)
	equal(t, got, u)

	dup := u
	dup.ID = store.NewID()
	wantErr(t, s.CreateUser(ctx, dup), store.ErrConflict)

	check(t, s.SetUserStatus(ctx, u.ID, store.StatusBlocked))
	got, err = s.UserByID(ctx, u.ID)
	check(t, err)
	equal(t, got.Status, store.StatusBlocked)

	_, err = s.UserByUsername(ctx, "nessuno")
	wantErr(t, err, store.ErrNotFound)
	wantErr(t, s.SetUserStatus(ctx, store.NewID(), store.StatusActive), store.ErrNotFound)
}

func testTokens(t *testing.T, s store.Store) {
	ctx := t.Context()
	u := addUser(t, s, "anna")
	exp := base.Add(24 * time.Hour)
	tok := store.Token{ID: store.NewID(), UserID: u.ID, Name: "mac", Hash: "h1", Scopes: []string{"a", "b"}, CreatedAt: base, ExpiresAt: &exp}
	check(t, s.CreateToken(ctx, tok))
	got, err := s.TokenByHash(ctx, "h1")
	check(t, err)
	equal(t, got, tok)

	check(t, s.TouchToken(ctx, tok.ID, base))
	check(t, s.RevokeToken(ctx, tok.ID))
	got, err = s.TokenByID(ctx, tok.ID)
	check(t, err)
	tok.LastUsedAt, tok.Revoked = &base, true
	equal(t, got, tok)

	list, err := s.ListTokens(ctx, u.ID)
	check(t, err)
	equal(t, list, []store.Token{tok})
	_, err = s.TokenByHash(ctx, "h2")
	wantErr(t, err, store.ErrNotFound)
	wantErr(t, s.RevokeToken(ctx, store.NewID()), store.ErrNotFound)
}

func testNotes(t *testing.T, s store.Store) {
	ctx := t.Context()
	u := addUser(t, s, "anna")
	n := addNote(t, s, u, "Titolo", "Testo con \"virgolette\" e 🙂\n\nseconda riga  ", base)
	got, err := s.GetNote(ctx, u.ID, n.ID)
	check(t, err)
	equal(t, got, n)

	// Ogni campo non indicato resta invariato.
	title, later := "Nuovo", base.Add(time.Hour)
	check(t, s.UpdateNote(ctx, u.ID, n.ID, store.NotePatch{Title: &title}, later))
	n.Title, n.UpdatedAt = title, later
	got, err = s.GetNote(ctx, u.ID, n.ID)
	check(t, err)
	equal(t, got, n)

	check(t, s.DeleteNote(ctx, u.ID, n.ID, later))
	_, err = s.GetNote(ctx, u.ID, n.ID)
	wantErr(t, err, store.ErrNotFound)
	wantErr(t, s.DeleteNote(ctx, u.ID, n.ID, later), store.ErrNotFound)
	wantErr(t, s.UpdateNote(ctx, u.ID, n.ID, store.NotePatch{Title: &title}, later), store.ErrNotFound)
	list, total, err := s.ListNotes(ctx, u.ID, store.ListFilter{Limit: 10})
	check(t, err)
	if len(list) != 0 || total != 0 {
		t.Fatal("una nota cancellata compare nell'elenco")
	}
	equal(t, search(t, s, u, false, "testo"), []string(nil))
}

func testIsolation(t *testing.T, s store.Store) {
	ctx := t.Context()
	anna, bruno := addUser(t, s, "anna"), addUser(t, s, "bruno")
	n := addNote(t, s, anna, "Segreto", "contenuto riservato", base)
	title := "Violato"

	_, err := s.GetNote(ctx, bruno.ID, n.ID)
	wantErr(t, err, store.ErrNotFound)
	wantErr(t, s.UpdateNote(ctx, bruno.ID, n.ID, store.NotePatch{Title: &title}, base), store.ErrNotFound)
	wantErr(t, s.DeleteNote(ctx, bruno.ID, n.ID, base), store.ErrNotFound)
	list, total, err := s.ListNotes(ctx, bruno.ID, store.ListFilter{Limit: 10})
	check(t, err)
	if len(list) != 0 || total != 0 {
		t.Fatal("l'elenco contiene note altrui")
	}
	equal(t, search(t, s, bruno, true, "segreto", "riservato"), []string(nil))

	got, err := s.GetNote(ctx, anna.ID, n.ID)
	check(t, err)
	equal(t, got, n)
}

func testList(t *testing.T, s store.Store) {
	u := addUser(t, s, "anna")
	for i, title := range []string{"uno", "due", "tre"} {
		addNote(t, s, u, title, "testo "+title, base.AddDate(0, 0, i))
	}
	list := func(f store.ListFilter, wantTotal int, want ...string) {
		t.Helper()
		got, total, err := s.ListNotes(t.Context(), u.ID, f)
		check(t, err)
		equal(t, titles(got), want)
		equal(t, total, wantTotal)
	}
	from, to := base.AddDate(0, 0, 1), base.AddDate(0, 0, 2)
	list(store.ListFilter{Limit: 10}, 3, "tre", "due", "uno")
	list(store.ListFilter{Limit: 1, Offset: 1}, 3, "due")
	list(store.ListFilter{Limit: 10, From: &from}, 2, "tre", "due")
	list(store.ListFilter{Limit: 10, To: &to}, 2, "due", "uno")
	list(store.ListFilter{Limit: 10, From: &from, To: &to}, 1, "due")
}

func testSearch(t *testing.T, s store.Store) {
	u := addUser(t, s, "anna")
	n := addNote(t, s, u, "Riunione", "Perché la città è chiusa martedì", base)
	addNote(t, s, u, "Spesa", "latte, pane e caffè", base.Add(time.Minute))

	equal(t, search(t, s, u, false, "PERCHE", "citta"), []string{"Riunione"}) // accenti e maiuscole
	equal(t, search(t, s, u, false, "perché"), []string{"Riunione"})
	equal(t, search(t, s, u, false, "riun"), []string{"Riunione"}) // prefisso, titolo
	equal(t, search(t, s, u, false, "la", "pane"), []string(nil))  // servono tutte; "la" non è prefisso di "latte"
	equal(t, len(search(t, s, u, true, "citta", "pane")), 2)       // ne basta una
	equal(t, search(t, s, u, false, "OR", "pane\""), []string(nil))
	equal(t, search(t, s, u, false), []string(nil))

	// L'indice segue le modifiche.
	content := "Rinviata a giovedì"
	check(t, s.UpdateNote(t.Context(), u.ID, n.ID, store.NotePatch{Content: &content}, base))
	equal(t, search(t, s, u, false, "martedì"), []string(nil))
	equal(t, search(t, s, u, false, "giovedi"), []string{"Riunione"})
}

func testTx(t *testing.T, s store.Store) {
	ctx := t.Context()
	u := addUser(t, s, "anna")
	boom := errors.New("boom")
	n := store.Note{ID: store.NewID(), UserID: u.ID, Title: "t", Content: "c", CreatedAt: base, UpdatedAt: base}
	err := s.InTx(ctx, func(q store.Queries) error {
		check(t, q.CreateNote(ctx, n))
		return boom
	})
	wantErr(t, err, boom)
	_, err = s.GetNote(ctx, u.ID, n.ID)
	wantErr(t, err, store.ErrNotFound)

	check(t, s.InTx(ctx, func(q store.Queries) error { return q.CreateNote(ctx, n) }))
	_, err = s.GetNote(ctx, u.ID, n.ID)
	check(t, err)
}

func testAudit(t *testing.T, s store.Store) {
	ctx := t.Context()
	a := store.AuditEntry{ID: store.NewID(), UserID: "u", Action: "note.create", TargetID: "n", Client: "c", CreatedAt: base}
	b := a
	b.ID, b.Action, b.CreatedAt = store.NewID(), "note.delete", base.Add(time.Second)
	check(t, s.AppendAudit(ctx, a))
	check(t, s.AppendAudit(ctx, b))
	got, err := s.ListAudit(ctx, "u", 10)
	check(t, err)
	equal(t, got, []store.AuditEntry{b, a})
}

func search(t *testing.T, s store.Store, u store.User, any bool, terms ...string) []string {
	t.Helper()
	list, err := s.SearchNotes(t.Context(), u.ID, store.SearchQuery{Terms: terms, Any: any, Limit: 10})
	check(t, err)
	return titles(list)
}

func titles(list []store.NoteSummary) []string {
	var out []string
	for _, n := range list {
		out = append(out, n.Title)
	}
	return out
}
