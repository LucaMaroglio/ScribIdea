// SPDX-FileCopyrightText: 2026 Luca Maroglio
// SPDX-License-Identifier: GPL-3.0-only

package archive

import (
	"bytes"
	"io"
	"log/slog"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/LucaMaroglio/ScribIdea/internal/auth"
	"github.com/LucaMaroglio/ScribIdea/internal/notes"
	"github.com/LucaMaroglio/ScribIdea/internal/store"
	"github.com/LucaMaroglio/ScribIdea/internal/store/sqlite"
)

func open(t *testing.T) store.Store {
	t.Helper()
	s, err := sqlite.Open(filepath.Join(t.TempDir(), "test.db"))
	check(t, err)
	t.Cleanup(func() { s.Close() })
	check(t, s.Migrate(t.Context()))
	return s
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func authFor(s store.Store) *auth.Service {
	return auth.New(s, slog.New(slog.NewTextHandler(io.Discard, nil)), auth.ModeApproval)
}

func TestExportImport(t *testing.T) {
	ctx := t.Context()
	src := open(t)
	a := authFor(src)
	u, err := a.AddUser(ctx, auth.CLI, auth.NewUser{Username: "anna", Password: "una password", Admin: true})
	check(t, err)
	secret, _, err := a.CreateToken(ctx, auth.CLI, auth.NewToken{Username: "anna", Name: "mac"})
	check(t, err)
	check(t, a.SetRegistrationMode(ctx, auth.CLI, auth.ModeOpen))
	p, err := a.Authenticate(ctx, secret)
	check(t, err)
	svc := notes.New(src, 1000, 0)
	n, err := svc.Save(ctx, p, "", "prima <b>\nversione è 🙂")
	check(t, err)
	_, err = svc.Update(ctx, p, n.ID, "", "seconda")
	check(t, err)
	deleted, err := svc.Save(ctx, p, "", "nel cestino")
	check(t, err)
	check(t, svc.Delete(ctx, p, deleted.ID))

	var file bytes.Buffer
	check(t, Export(ctx, src, &file))
	if strings.Contains(file.String(), secret) {
		t.Fatal("l'esportazione contiene un token in chiaro")
	}

	dst := open(t)
	_, err = Import(ctx, dst, bytes.NewReader(file.Bytes()))
	check(t, err)
	var again bytes.Buffer
	check(t, Export(ctx, dst, &again))
	// Il solo campo che cambia è la data dell'esportazione.
	created := regexp.MustCompile(`"created":"[^"]*"`)
	if x, y := created.ReplaceAllString(file.String(), ""), created.ReplaceAllString(again.String(), ""); x != y {
		t.Fatalf("esportazioni diverse:\n%s\n%s", x, y)
	}

	// Token, password, ricerca e storico funzionano nel nuovo database.
	b := authFor(dst)
	p, err = b.Authenticate(ctx, secret)
	check(t, err)
	_, err = b.Login(ctx, "anna", "una password")
	check(t, err)
	svc = notes.New(dst, 1000, 0)
	if found, err := svc.Search(ctx, p, "seconda", 0); err != nil || len(found) != 1 {
		t.Fatalf("%v %v", found, err)
	}
	if revs, err := svc.Revisions(ctx, p, n.ID); err != nil || len(revs) != 1 || revs[0].Content != n.Content {
		t.Fatalf("%v %v", revs, err)
	}
	if mode, _ := b.RegistrationMode(ctx); mode != auth.ModeOpen || p.UserID != u.ID {
		t.Fatal("impostazioni o utente non importati")
	}

	if _, err := Import(ctx, dst, bytes.NewReader(file.Bytes())); err == nil {
		t.Fatal("importazione accettata in un database con utenti")
	}
}

func TestImportRejectsDamagedFiles(t *testing.T) {
	src := open(t)
	_, err := authFor(src).AddUser(t.Context(), auth.CLI, auth.NewUser{Username: "anna"})
	check(t, err)
	var file bytes.Buffer
	check(t, Export(t.Context(), src, &file))
	lines := strings.SplitAfter(file.String(), "\n")

	for name, text := range map[string]string{
		"vuoto":         "",
		"altro formato": `{"a":1}`,
		"troncato":      strings.Join(lines[:2], ""),
		"riga mancante": lines[0] + lines[1] + lines[3],
	} {
		dst := open(t)
		if _, err := Import(t.Context(), dst, strings.NewReader(text)); err == nil {
			t.Errorf("%s: accettato", name)
		}
		if users, _ := dst.ListUsers(t.Context()); len(users) != 0 {
			t.Errorf("%s: dati rimasti dopo l'errore", name)
		}
	}
}

func TestBackupFiles(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "backup")
	if list, err := Backups(dir); err != nil || list != nil {
		t.Fatalf("%v %v", list, err)
	}
	path, err := Backup(t.Context(), open(t), dir)
	check(t, err)
	list, err := Backups(dir)
	if err != nil || len(list) != 1 || list[0].Name != filepath.Base(path) || list[0].Size == 0 {
		t.Fatalf("%v %v", list, err)
	}
}
