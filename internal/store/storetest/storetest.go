// SPDX-FileCopyrightText: 2026 Luca Maroglio
// SPDX-License-Identifier: GPL-3.0-only

// Package storetest contiene i test che ogni implementazione di store.Store
// deve superare, così i database si comportano allo stesso modo.
package storetest

import (
	"errors"
	"reflect"
	"strings"
	"sync"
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
		"UserAdmin": testUserAdmin, "Sessions": testSessions, "Settings": testSettings,
		"Trash": testTrash, "Revisions": testRevisions, "Purge": testPurge, "Concurrency": testConcurrency,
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
		Role: store.RoleAdmin, Status: store.StatusActive, PasswordHash: "x", CreatedAt: base, ApprovedAt: &approved,
		TOTPSecret: "S", TOTPStep: 60_000_000, RecoveryCodes: []string{"a", "b"}}
	check(t, s.CreateUser(ctx, u))
	got, err := s.UserByUsername(ctx, "anna")
	check(t, err)
	equal(t, got, u)

	dup := u
	dup.ID = store.NewID()
	wantErr(t, s.CreateUser(ctx, dup), store.ErrConflict)

	check(t, s.SetUserStatus(ctx, u.ID, store.StatusBlocked))
	check(t, s.SetUserTOTP(ctx, u.ID, "", 0, nil))
	got, err = s.UserByID(ctx, u.ID)
	check(t, err)
	u.Status, u.TOTPSecret, u.TOTPStep, u.RecoveryCodes = store.StatusBlocked, "", 0, nil
	equal(t, got, u)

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

	// Parole che gli indici di alcuni database scartano se non si interviene.
	addNote(t, s, u, "Comuni", "the IP 10 di about, e-mail: anna@example.com "+strings.Repeat("riempitivo ", 60)+"fine", base)
	for _, w := range []string{"the", "ip", "10", "about", "e-mail", "example"} {
		equal(t, search(t, s, u, false, w), []string{"Comuni"})
	}
	equal(t, search(t, s, u, false, "i"), []string(nil)) // una lettera non è un prefisso
	list, err := s.SearchNotes(t.Context(), u.ID, store.SearchQuery{Terms: []string{"fine"}, Limit: 1})
	check(t, err)
	if x := list[0].Excerpt; !strings.HasPrefix(x, "…") || !strings.Contains(x, "fine") || len(x) > 500 {
		t.Fatalf("estratto %q", x)
	}
	// Una parola nel titolo conta più di una nel testo.
	addNote(t, s, u, "Testo", "un accenno al progetto", base.Add(time.Hour))
	addNote(t, s, u, "Progetto", "altro contenuto di prova", base)
	equal(t, search(t, s, u, false, "progetto"), []string{"Progetto", "Testo"})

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
	a := store.AuditEntry{ID: store.NewID(), UserID: "u", ActorID: "admin", Action: "note.create", TargetID: "n", Client: "c", CreatedAt: base}
	b := a
	b.ID, b.Action, b.CreatedAt = store.NewID(), "note.delete", base.Add(time.Second)
	check(t, s.AppendAudit(ctx, a))
	check(t, s.AppendAudit(ctx, b))
	got, err := s.ListAudit(ctx, "u", 10, 0)
	check(t, err)
	equal(t, got, []store.AuditEntry{b, a})
	got, err = s.ListAudit(ctx, "", 1, 1) // tutti gli utenti, seconda pagina
	check(t, err)
	equal(t, got, []store.AuditEntry{a})
	var all []store.AuditEntry
	check(t, s.EachAudit(ctx, func(e store.AuditEntry) error { all = append(all, e); return nil }))
	equal(t, all, []store.AuditEntry{a, b})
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

func testUserAdmin(t *testing.T, s store.Store) {
	ctx := t.Context()
	u := store.User{ID: store.NewID(), Username: "bruno", Role: store.RoleUser, Status: store.StatusPending, CreatedAt: base}
	check(t, s.CreateUser(ctx, u))
	anna := addUser(t, s, "anna")
	n := addNote(t, s, anna, "a", "a", base)
	addNote(t, s, anna, "b", "b", base)
	check(t, s.DeleteNote(ctx, anna.ID, n.ID, base))

	check(t, s.ApproveUser(ctx, u.ID, base))
	wantErr(t, s.ApproveUser(ctx, u.ID, base), store.ErrNotFound) // non più in attesa
	check(t, s.SetUserPassword(ctx, u.ID, "hash"))
	check(t, s.SetUserRole(ctx, u.ID, store.RoleAdmin))
	wantErr(t, s.SetUserRole(ctx, store.NewID(), store.RoleAdmin), store.ErrNotFound)
	check(t, s.SetUserDeleted(ctx, u.ID, &base))
	u.Role = store.RoleAdmin
	u.Status, u.ApprovedAt, u.PasswordHash, u.DeletedAt = store.StatusActive, &base, "hash", &base
	list, err := s.ListUsers(ctx)
	check(t, err)
	equal(t, list, []store.UserInfo{{User: anna, Notes: 1, Trashed: 1}, {User: u}})
	if u.Active() || !anna.Active() {
		t.Fatal("un utente eliminato risulta attivo")
	}
	check(t, s.SetUserDeleted(ctx, u.ID, nil))
	got, err := s.UserByID(ctx, u.ID)
	check(t, err)
	equal(t, got.Active(), true)
}

func testSessions(t *testing.T, s store.Store) {
	ctx := t.Context()
	u := addUser(t, s, "anna")
	for _, h := range []string{"a", "b", "c"} {
		exp := base.Add(time.Hour)
		if h == "c" {
			exp = base
		}
		x := store.Session{Hash: h, UserID: u.ID, CreatedAt: base, ExpiresAt: exp}
		check(t, s.CreateSession(ctx, x))
		got, err := s.SessionByHash(ctx, h)
		check(t, err)
		equal(t, got, x)
	}
	gone := func(h string) {
		t.Helper()
		_, err := s.SessionByHash(ctx, h)
		wantErr(t, err, store.ErrNotFound)
	}
	check(t, s.DeleteExpiredSessions(ctx, base))
	gone("c")
	check(t, s.DeleteSession(ctx, "a"))
	gone("a")
	check(t, s.DeleteUserSessions(ctx, u.ID))
	gone("b")
}

func testSettings(t *testing.T, s store.Store) {
	ctx := t.Context()
	_, err := s.Setting(ctx, "x")
	wantErr(t, err, store.ErrNotFound)
	check(t, s.SetSetting(ctx, "x", "1"))
	check(t, s.SetSetting(ctx, "x", "2"))
	v, err := s.Setting(ctx, "x")
	check(t, err)
	equal(t, v, "2")
}

func testTrash(t *testing.T, s store.Store) {
	ctx := t.Context()
	u, other := addUser(t, s, "anna"), addUser(t, s, "bruno")
	a, b, c := addNote(t, s, u, "a", "testo", base), addNote(t, s, u, "b", "testo", base), addNote(t, s, u, "c", "testo", base)
	wantErr(t, s.PurgeNote(ctx, u.ID, a.ID), store.ErrNotFound) // non è nel cestino
	check(t, s.DeleteNote(ctx, u.ID, a.ID, base))
	check(t, s.DeleteNote(ctx, u.ID, b.ID, base.Add(time.Hour)))

	list, total, err := s.ListTrash(ctx, u.ID, 10, 0)
	check(t, err)
	equal(t, titles(list), []string{"b", "a"})
	equal(t, total, 2)
	wantErr(t, s.RestoreNote(ctx, other.ID, a.ID), store.ErrNotFound)
	wantErr(t, s.PurgeNote(ctx, other.ID, a.ID), store.ErrNotFound)

	check(t, s.RestoreNote(ctx, u.ID, a.ID))
	got, err := s.GetNote(ctx, u.ID, a.ID)
	check(t, err)
	equal(t, got, a)
	n, err := s.EmptyTrash(ctx, u.ID)
	check(t, err)
	equal(t, n, 1)
	count, err := s.CountNotes(ctx, u.ID)
	check(t, err)
	equal(t, count, 2)
	equal(t, len(search(t, s, u, false, "testo")), 2)
	check(t, s.DeleteNote(ctx, u.ID, c.ID, base))
	check(t, s.PurgeNote(ctx, u.ID, c.ID))
}

func testRevisions(t *testing.T, s store.Store) {
	ctx := t.Context()
	u, other := addUser(t, s, "anna"), addUser(t, s, "bruno")
	n := addNote(t, s, u, "t", "c", base)
	var revs []store.Revision
	for i := range 4 {
		r := store.Revision{ID: store.NewID(), NoteID: n.ID, Title: "t", Content: string(rune('a' + i)), WrittenAt: base}
		check(t, s.CreateRevision(ctx, r))
		revs = append(revs, r)
	}
	check(t, s.TrimRevisions(ctx, n.ID, 2))
	list, err := s.ListRevisions(ctx, u.ID, n.ID)
	check(t, err)
	equal(t, list, []store.Revision{revs[3], revs[2]})
	got, err := s.GetRevision(ctx, u.ID, n.ID, revs[3].ID)
	check(t, err)
	equal(t, got, revs[3])
	_, err = s.GetRevision(ctx, other.ID, n.ID, revs[3].ID)
	wantErr(t, err, store.ErrNotFound)
	list, err = s.ListRevisions(ctx, other.ID, n.ID)
	check(t, err)
	equal(t, len(list), 0)
}

// L'eliminazione di un utente rimuove tutti i suoi dati e solo quelli.
func testPurge(t *testing.T, s store.Store) {
	ctx := t.Context()
	u, other := addUser(t, s, "anna"), addUser(t, s, "bruno")
	n, kept := addNote(t, s, u, "a", "condiviso", base), addNote(t, s, other, "b", "condiviso", base)
	check(t, s.CreateRevision(ctx, store.Revision{ID: store.NewID(), NoteID: n.ID, WrittenAt: base}))
	check(t, s.CreateToken(ctx, store.Token{ID: store.NewID(), UserID: u.ID, Hash: "h", CreatedAt: base}))
	check(t, s.CreateSession(ctx, store.Session{Hash: "s", UserID: u.ID, CreatedAt: base, ExpiresAt: base}))
	check(t, s.PurgeUser(ctx, u.ID))

	_, err := s.TokenByHash(ctx, "h")
	wantErr(t, err, store.ErrNotFound)
	_, err = s.SessionByHash(ctx, "s")
	wantErr(t, err, store.ErrNotFound)
	var notes []store.Note
	check(t, s.EachNote(ctx, func(n store.Note) error { notes = append(notes, n); return nil }))
	equal(t, notes, []store.Note{kept})
	check(t, s.EachRevision(ctx, func(store.Revision) error { return errors.New("versione rimasta") }))
	equal(t, search(t, s, other, false, "condiviso"), []string{"b"})
}

// Le transazioni si eseguono una alla volta: nessuna lettura è superata
// quando si scrive.
func testConcurrency(t *testing.T, s store.Store) {
	ctx := t.Context()
	const writers, limit = 20, 5
	u := addUser(t, s, "anna")
	var wg sync.WaitGroup
	for range writers {
		wg.Go(func() {
			err := s.InTx(ctx, func(q store.Queries) error {
				n, err := q.CountNotes(ctx, u.ID)
				if err != nil || n >= limit {
					return err
				}
				return q.CreateNote(ctx, store.Note{ID: store.NewID(), UserID: u.ID, Title: "t", Content: "c", CreatedAt: base, UpdatedAt: base})
			})
			if err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	n, err := s.CountNotes(ctx, u.ID)
	check(t, err)
	equal(t, n, limit)
}
