// SPDX-FileCopyrightText: 2026 Luca Maroglio
// SPDX-License-Identifier: GPL-3.0-only

package notes

import (
	"errors"
	"fmt"
	"io"
	"log/slog"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/LucaMaroglio/ScribIdea/internal/auth"
	"github.com/LucaMaroglio/ScribIdea/internal/store"
	"github.com/LucaMaroglio/ScribIdea/internal/store/sqlite"
)

func setup(t *testing.T) (*Service, store.Store, auth.Principal) {
	t.Helper()
	st, err := sqlite.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	if err := st.Migrate(t.Context()); err != nil {
		t.Fatal(err)
	}
	u, err := auth.New(st, slog.New(slog.NewTextHandler(io.Discard, nil)), auth.ModeApproval).AddUser(t.Context(), auth.CLI, auth.NewUser{Username: "anna"})
	if err != nil {
		t.Fatal(err)
	}
	return New(st, 1000, 3), st, auth.Principal{UserID: u.ID, Client: "mac", Scopes: []string{auth.ScopeRead, auth.ScopeWrite}}
}

func wantInputErr(t *testing.T, err error, text string) {
	t.Helper()
	var in *InputError
	if !errors.As(err, &in) || !strings.Contains(err.Error(), text) {
		t.Fatalf("errore %v, atteso %q", err, text)
	}
}

func TestAutoTitle(t *testing.T) {
	cases := map[string]string{
		"Chiamare Mario":                                 "Chiamare Mario",
		"\n\n  ## Lista   spesa\nlatte":                  "Lista spesa",
		"---\n- uno due":                                 "uno due",
		"uno due tre quattro cinque sei sette otto nove": "uno due tre quattro cinque sei sette otto…",
		strings.Repeat("è", 70):                          strings.Repeat("è", 60) + "…",
		"***":                                            "Untitled",
	}
	for in, want := range cases {
		if got := autoTitle(in); got != want {
			t.Errorf("autoTitle(%q) = %q, atteso %q", in, got, want)
		}
	}
}

func TestLifecycleAndAudit(t *testing.T) {
	s, st, p := setup(t)
	ctx := t.Context()
	n, err := s.Save(ctx, p, "", "Chiamare Mario domani")
	if err != nil {
		t.Fatal(err)
	}
	if n.Title != "Chiamare Mario domani" || n.Source != "mac" {
		t.Fatalf("%+v", n)
	}
	u, err := s.Update(ctx, p, n.ID, "Mario", "")
	if err != nil || u.Title != "Mario" || u.Content != n.Content {
		t.Fatalf("%+v %v", u, err)
	}
	if err := s.Delete(ctx, p, n.ID); err != nil {
		t.Fatal(err)
	}
	_, err = s.Get(ctx, p, n.ID)
	wantInputErr(t, err, "not found")

	log, err := st.ListAudit(ctx, p.UserID, 10, 0)
	if err != nil {
		t.Fatal(err)
	}
	var actions []string
	for _, e := range log {
		actions = append(actions, e.Action)
	}
	slices.Sort(actions)
	if want := []string{"note.create", "note.delete", "note.update", "user.create"}; !slices.Equal(actions, want) {
		t.Fatalf("registro %v", actions)
	}
}

func TestValidation(t *testing.T) {
	s, _, p := setup(t)
	ctx := t.Context()
	_, err := s.Save(ctx, p, "", " \n ")
	wantInputErr(t, err, "empty")
	_, err = s.Save(ctx, p, "", strings.Repeat("x", 1001))
	wantInputErr(t, err, "too long")
	_, err = s.Save(ctx, p, strings.Repeat("x", 201), "testo")
	wantInputErr(t, err, "title is too long")
	_, err = s.Save(ctx, p, "", "a\x00b")
	wantInputErr(t, err, "invalid characters")
	_, err = s.Update(ctx, p, "id", "", "")
	wantInputErr(t, err, "nothing to update")
	_, err = s.Search(ctx, p, " ?! ", 0)
	wantInputErr(t, err, "at least one word")
	_, _, err = s.List(ctx, p, ListOptions{From: "ieri"})
	wantInputErr(t, err, "from must be a date")
}

func TestScopes(t *testing.T) {
	s, _, p := setup(t)
	p.Scopes = []string{auth.ScopeRead}
	_, err := s.Save(t.Context(), p, "", "testo")
	wantInputErr(t, err, "read-only")
	_, err = s.Update(t.Context(), p, "id", "x", "")
	wantInputErr(t, err, "read-only")
	wantInputErr(t, s.Delete(t.Context(), p, "id"), "read-only")
	_, err = s.Search(t.Context(), auth.Principal{}, "x", 0)
	wantInputErr(t, err, "cannot read")
}

func TestSearchFallsBackToAnyWord(t *testing.T) {
	s, _, p := setup(t)
	for _, c := range []string{"riunione con Mario", "dentista giovedì"} {
		if _, err := s.Save(t.Context(), p, "", c); err != nil {
			t.Fatal(err)
		}
	}
	for q, want := range map[string]int{"riunione mario": 1, "appuntamento dal dentista": 1, "AND riunione": 1, "assente": 0} {
		got, err := s.Search(t.Context(), p, q, 0)
		if err != nil || len(got) != want {
			t.Errorf("%q: %d risultati, attesi %d (%v)", q, len(got), want, err)
		}
	}
}

func TestListDatesAreInclusive(t *testing.T) {
	s, _, p := setup(t)
	s.now = func() time.Time { return time.Date(2026, 3, 5, 23, 59, 59, 0, time.Local) }
	if _, err := s.Save(t.Context(), p, "", "ultima del giorno"); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		from, to string
		want     int
	}{{"2026-03-05", "2026-03-05", 1}, {"2026-03-06", "", 0}, {"", "2026-03-04", 0}} {
		_, total, err := s.List(t.Context(), p, ListOptions{From: c.from, To: c.to})
		if err != nil || total != c.want {
			t.Errorf("%+v: %d (%v)", c, total, err)
		}
	}
}

func TestRevisions(t *testing.T) {
	s, _, p := setup(t)
	ctx := t.Context()
	n, err := s.Save(ctx, p, "titolo", "versione 0")
	if err != nil {
		t.Fatal(err)
	}
	for i := 1; i <= KeepRevisions+5; i++ {
		if _, err := s.Update(ctx, p, n.ID, "", fmt.Sprintf("versione %d", i)); err != nil {
			t.Fatal(err)
		}
	}
	// Una modifica che non cambia nulla non crea versioni.
	if _, err := s.Update(ctx, p, n.ID, "titolo", ""); err != nil {
		t.Fatal(err)
	}
	revs, err := s.Revisions(ctx, p, n.ID)
	if err != nil || len(revs) != KeepRevisions || revs[0].Content != "versione 24" {
		t.Fatalf("%d versioni, %v", len(revs), err)
	}
	got, err := s.Revert(ctx, p, n.ID, revs[0].ID)
	if err != nil || got.Content != "versione 24" {
		t.Fatalf("%+v %v", got, err)
	}
	if revs, _ = s.Revisions(ctx, p, n.ID); revs[0].Content != "versione 25" {
		t.Fatalf("la versione sostituita non è nello storico: %q", revs[0].Content)
	}
}

func TestQuotaAndTrash(t *testing.T) {
	s, _, p := setup(t)
	ctx := t.Context()
	var id string
	for range 3 {
		n, err := s.Save(ctx, p, "", "testo")
		if err != nil {
			t.Fatal(err)
		}
		id = n.ID
	}
	if err := s.Delete(ctx, p, id); err != nil {
		t.Fatal(err)
	}
	_, err := s.Save(ctx, p, "", "testo")
	wantInputErr(t, err, "limit of 3 notes")
	if err := s.Restore(ctx, p, id); err != nil {
		t.Fatal(err)
	}
	wantInputErr(t, s.Purge(ctx, p, id), "not found") // non è nel cestino
	if err := s.Delete(ctx, p, id); err != nil {
		t.Fatal(err)
	}
	if err := s.EmptyTrash(ctx, p); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Save(ctx, p, "", "testo"); err != nil {
		t.Fatal(err)
	}
}
