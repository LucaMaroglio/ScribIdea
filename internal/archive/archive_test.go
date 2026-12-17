// SPDX-FileCopyrightText: 2026 Luca Maroglio
// SPDX-License-Identifier: GPL-3.0-only

package archive

import (
	"bytes"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/LucaMaroglio/ScribIdea/internal/auth"
	"github.com/LucaMaroglio/ScribIdea/internal/notes"
	"github.com/LucaMaroglio/ScribIdea/internal/store"
	"github.com/LucaMaroglio/ScribIdea/internal/store/mariadb"
	"github.com/LucaMaroglio/ScribIdea/internal/store/postgres"
	"github.com/LucaMaroglio/ScribIdea/internal/store/sqlite"
	"github.com/LucaMaroglio/ScribIdea/internal/store/storetest"
)

func openSQLite(t *testing.T) store.Store {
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

// Una stessa esportazione attraversa i tre database e torna identica.
func TestMoveBetweenDatabases(t *testing.T) {
	ctx := t.Context()
	src := openSQLite(t)
	a := authFor(src)
	u, err := a.AddUser(ctx, auth.CLI, auth.NewUser{Username: "anna", Password: "una password", Admin: true})
	check(t, err)
	check(t, src.SetUserTOTP(ctx, u.ID, auth.NewTOTPSecret(), 1, []string{"h1", "h2"}))
	secret, _, err := a.CreateToken(ctx, auth.CLI, auth.NewToken{Username: "anna", Name: "mac"})
	check(t, err)
	p, err := a.Authenticate(ctx, secret)
	check(t, err)
	svc := notes.New(src, 1000, 0)
	n, err := svc.Save(ctx, p, "Città", "Perché \\ 'apici' <b> 🙂\n  spazi  ")
	check(t, err)
	_, err = svc.Update(ctx, p, n.ID, "", "modificata martedì")
	check(t, err)

	export := func(s store.Store) string {
		t.Helper()
		var b bytes.Buffer
		check(t, Export(ctx, s, &b))
		return regexp.MustCompile(`"created":"[^"]*"`).ReplaceAllString(b.String(), `"created":"2026-01-01T00:00:00Z"`)
	}
	want := export(src)
	for name, open := range map[string]func(*testing.T) (store.Store, error){
		"postgres": func(t *testing.T) (store.Store, error) { return postgres.Open(storetest.PostgresDSN(t)) },
		"mariadb":  func(t *testing.T) (store.Store, error) { return mariadb.Open(storetest.MariaDBDSN(t)) },
	} {
		t.Run(name, func(t *testing.T) {
			dst, err := open(t)
			check(t, err)
			defer dst.Close()
			check(t, dst.Migrate(ctx))
			_, err = Import(ctx, dst, strings.NewReader(want))
			check(t, err)
			if got := export(dst); got != want {
				t.Fatalf("dati diversi:\n%s\n%s", got, want)
			}
			p, err := authFor(dst).Authenticate(ctx, secret)
			check(t, err)
			if in, err := authFor(dst).Login(ctx, "anna", "una password"); err != nil || in.Pending == "" {
				t.Fatalf("verifica in due passaggi persa: %v", err)
			}
			if found, err := notes.New(dst, 1000, 0).Search(ctx, p, "martedi citta", 0); err != nil || len(found) != 1 {
				t.Fatalf("ricerca: %v %v", found, err)
			}
			// Con questi database il backup è un'esportazione.
			path, err := Backup(ctx, dst, t.TempDir())
			check(t, err)
			f, err := os.Open(path)
			check(t, err)
			defer f.Close()
			back := openSQLite(t)
			_, err = Import(ctx, back, f)
			check(t, err)
			if got := export(back); got != want {
				t.Fatal("il backup non riproduce i dati")
			}
		})
	}
}

func authFor(s store.Store) *auth.Service {
	return auth.New(s, slog.New(slog.NewTextHandler(io.Discard, nil)), auth.ModeApproval)
}

func TestExportImport(t *testing.T) {
	ctx := t.Context()
	src := openSQLite(t)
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

	dst := openSQLite(t)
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
	src := openSQLite(t)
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
		dst := openSQLite(t)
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
	path, err := Backup(t.Context(), openSQLite(t), dir)
	check(t, err)
	list, err := Backups(dir)
	if err != nil || len(list) != 1 || list[0].Name != filepath.Base(path) || list[0].Size == 0 {
		t.Fatalf("%v %v", list, err)
	}
}
