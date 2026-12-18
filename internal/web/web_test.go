// SPDX-FileCopyrightText: 2026 Luca Maroglio
// SPDX-License-Identifier: GPL-3.0-only

package web

import (
	"fmt"
	"html"
	"io"
	"log/slog"
	"mime"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/LucaMaroglio/ScribIdea/internal/auth"
	"github.com/LucaMaroglio/ScribIdea/internal/mcp"
	"github.com/LucaMaroglio/ScribIdea/internal/notes"
	"github.com/LucaMaroglio/ScribIdea/internal/store"
	"github.com/LucaMaroglio/ScribIdea/internal/store/sqlite"
)

const password = "una password lunga"

type fixture struct {
	t     *testing.T
	store store.Store
	auth  *auth.Service
	url   string
}

func setup(t *testing.T) fixture {
	t.Helper()
	st, err := sqlite.Open(filepath.Join(t.TempDir(), "test.db"))
	check(t, err)
	t.Cleanup(func() { st.Close() })
	check(t, st.Migrate(t.Context()))
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	a := auth.New(st, log, auth.ModeApproval)
	h, err := NewHandler(st, a, notes.New(st, 2000, 0), Options{
		BackupDir: filepath.Join(t.TempDir(), "b"), MaxContentBytes: 2000, Calls: &mcp.CallLog{}, Log: log,
	})
	check(t, err)
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	return fixture{t, st, a, srv.URL}
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func (f fixture) user(name string, admin bool) store.User {
	f.t.Helper()
	u, err := f.auth.AddUser(f.t.Context(), auth.CLI, auth.NewUser{Username: name, Password: password, Admin: admin})
	check(f.t, err)
	return u
}

type browser struct {
	f    fixture
	http *http.Client
}

func (f fixture) browser() browser {
	jar, _ := cookiejar.New(nil)
	return browser{f, &http.Client{Jar: jar}}
}

func (f fixture) signIn(name string) browser {
	f.t.Helper()
	b := f.browser()
	if code, body := b.post("/login", "username", name, "password", password); code != 200 || !strings.Contains(body, "Sign out") {
		f.t.Fatalf("accesso di %s non riuscito: %d", name, code)
	}
	return b
}

func (b browser) do(r *http.Request) (int, string) {
	b.f.t.Helper()
	res, err := b.http.Do(r)
	check(b.f.t, err)
	defer res.Body.Close()
	body, err := io.ReadAll(res.Body)
	check(b.f.t, err)
	return res.StatusCode, html.UnescapeString(string(body))
}

func (b browser) get(path string) (int, string) {
	b.f.t.Helper()
	r, err := http.NewRequest("GET", b.f.url+path, nil)
	check(b.f.t, err)
	return b.do(r)
}

func (b browser) post(path string, pairs ...string) (int, string) {
	b.f.t.Helper()
	form := url.Values{}
	for i := 0; i < len(pairs); i += 2 {
		form.Set(pairs[i], pairs[i+1])
	}
	r, err := http.NewRequest("POST", b.f.url+path, strings.NewReader(form.Encode()))
	check(b.f.t, err)
	r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	return b.do(r)
}

func want(t *testing.T, what string, code int, body string, wantCode int, text string) {
	t.Helper()
	if code != wantCode || !strings.Contains(body, text) {
		t.Fatalf("%s: stato %d, atteso %d con %q\n%s", what, code, wantCode, text, body)
	}
}

func TestNotes(t *testing.T) {
	f := setup(t)
	u := f.user("anna", false)
	b := f.signIn("anna")

	code, body := b.post("/notes", "title", "", "content", "\r\n<script>alert(1)</script>\r\nseconda")
	want(t, "creazione", code, body, 200, "Note saved.")
	list, _, err := f.store.ListNotes(t.Context(), u.ID, store.ListFilter{Limit: 5})
	check(t, err)
	id := list[0].ID
	n, err := f.store.GetNote(t.Context(), u.ID, id)
	check(t, err)
	if n.Content != "\n<script>alert(1)</script>\nseconda" {
		t.Fatalf("testo alterato: %q", n.Content)
	}
	res, err := b.http.Get(f.url + "/notes/" + id)
	check(t, err)
	raw, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if strings.Contains(string(raw), "<script>") {
		t.Fatal("il testo della nota non è protetto nell'HTML")
	}

	code, body = b.post("/notes/"+id, "title", "Titolo", "content", "nuovo testo")
	want(t, "modifica", code, body, 200, "nuovo testo")
	code, body = b.get("/?q=nuovo")
	want(t, "ricerca", code, body, 200, "1 results")
	code, body = b.post("/notes/"+id, "title", "Titolo", "content", strings.Repeat("x", 2001))
	want(t, "testo troppo lungo", code, body, 400, "xxxx") // il testo scritto non va perso
	code, body = b.get("/notes/" + id + "/history")
	want(t, "storico", code, body, 200, "seconda")
	rev := regexp.MustCompile(`name="revision" value="([^"]+)"`).FindStringSubmatch(body)[1]
	code, body = b.post("/notes/"+id+"/revert", "revision", rev)
	want(t, "versione precedente", code, body, 200, "seconda")

	code, body = b.post("/notes/" + id + "/delete")
	want(t, "cestino", code, body, 200, "moved to the trash")
	code, body = b.post("/trash/" + id + "/restore")
	want(t, "ripristino", code, body, 200, "Note restored.")
	if !strings.Contains(body, `class="notes"`) {
		t.Error("il ripristino non porta all'elenco delle note")
	}
	b.post("/notes/" + id + "/delete")
	code, body = b.post("/trash/empty")
	want(t, "svuotamento", code, body, 200, "The trash is empty.")
}

func TestNoteListActions(t *testing.T) {
	f := setup(t)
	u := f.user("anna", false)
	b := f.signIn("anna")
	p := auth.Principal{UserID: u.ID, Scopes: []string{auth.ScopeRead, auth.ScopeWrite}}
	svc := notes.New(f.store, 2000, 0)
	text := strings.Repeat("perché no? ", 60) + "\n<b>fine</b>"
	n, err := svc.Save(t.Context(), p, "Città: 1/2", text)
	check(t, err)

	_, body := b.get("/")
	for _, s := range []string{`data-copy="/notes/` + n.ID + `/export"`, `href="/notes/` + n.ID + `/export"`, `action="/notes/` + n.ID + `/delete"`} {
		if !strings.Contains(body, s) {
			t.Errorf("manca %s", s)
		}
	}
	res, err := b.http.Get(f.url + "/notes/" + n.ID + "/export")
	check(t, err)
	raw, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if string(raw) != text {
		t.Errorf("testo esportato diverso: %q", raw)
	}
	if got := res.Header.Get("Content-Type"); got != "text/plain; charset=utf-8" {
		t.Errorf("tipo %q", got)
	}
	kind, params, err := mime.ParseMediaType(res.Header.Get("Content-Disposition"))
	if err != nil || kind != "attachment" || params["filename"] != "Città- 1-2.txt" {
		t.Errorf("%q %v %v", kind, params, err)
	}

	// L'eliminazione riporta alla ricerca o alla pagina da cui si è partiti.
	for i := range pageSize {
		_, err := svc.Save(t.Context(), p, "", fmt.Sprintf("nota %d", i))
		check(t, err)
	}
	code, body := b.get("/?page=2")
	want(t, "seconda pagina", code, body, 200, `name="page" value="2"`)
	code, body = b.post("/notes/"+n.ID+"/delete", "page", "2") // l'unica della pagina
	want(t, "eliminazione", code, body, 200, "moved to the trash")
	if !strings.Contains(body, "nota 0") {
		t.Error("dopo aver svuotato l'ultima pagina l'elenco è vuoto")
	}
	last, _, err := f.store.ListNotes(t.Context(), u.ID, store.ListFilter{Limit: 1})
	check(t, err)
	code, body = b.post("/notes/"+last[0].ID+"/delete", "q", "nota & altro")
	want(t, "eliminazione da una ricerca", code, body, 200, `value="nota & altro"`)
}

func TestFileName(t *testing.T) {
	for in, want := range map[string]string{
		"Corso Linux":                  "Corso Linux",
		`a/b\c:d*e?f"g<h>i|j`:          "a-b-c-d-e-f-g-h-i-j",
		"../../etc/passwd":             "-..-etc-passwd",
		" .nascosto. ":                 "nascosto",
		"riga\r\nX-Altro: 1":           "riga X-Altro- 1",
		"fattura\u202etxt.exe":         "fatturatxt.exe",
		"con":                          "_con",
		"Nul.txt":                      "_Nul.txt",
		"conto":                        "conto",
		"...":                          "note",
		strings.Repeat("è", 150):       strings.Repeat("è", 100),
		"x" + strings.Repeat("è", 150): "x" + strings.Repeat("è", 99),
	} {
		if got := fileName(in); got != want {
			t.Errorf("%q: %q, atteso %q", in, got, want)
		}
	}
}

func TestAccessControl(t *testing.T) {
	f := setup(t)
	anna, bruno := f.user("anna", false), f.user("bruno", false)
	b := f.signIn("bruno")
	p := auth.Principal{UserID: anna.ID, Scopes: []string{auth.ScopeRead, auth.ScopeWrite}}
	n, err := notes.New(f.store, 1000, 0).Save(t.Context(), p, "", "segreto")
	check(t, err)
	secret, tok, err := f.auth.CreateToken(t.Context(), auth.CLI, auth.NewToken{Username: "anna", Name: "mac"})
	check(t, err)

	for _, path := range []string{"/notes/" + n.ID, "/notes/" + n.ID + "/edit", "/notes/" + n.ID + "/export", "/notes/" + n.ID + "/history"} {
		if code, body := b.get(path); code != 400 || strings.Contains(body, "segreto") {
			t.Errorf("%s: stato %d", path, code)
		}
	}
	for _, path := range []string{"/notes/" + n.ID, "/notes/" + n.ID + "/delete", "/notes/" + n.ID + "/revert", "/tokens/" + tok.ID + "/revoke"} {
		if code, _ := b.post(path, "content", "x"); code != 400 {
			t.Errorf("POST %s: stato %d", path, code)
		}
	}
	if _, err := f.auth.Authenticate(t.Context(), secret); err != nil {
		t.Error("un utente ha revocato il token di un altro")
	}
	for _, path := range []string{"/admin", "/admin/users", "/admin/users/" + anna.ID, "/admin/users/" + anna.ID + "/notes", "/admin/audit"} {
		if code, body := b.get(path); code != 403 || strings.Contains(body, "segreto") {
			t.Errorf("%s: stato %d", path, code)
		}
	}
	for _, path := range []string{"/admin/backup", "/admin/registration", "/admin/users", "/admin/users/" + bruno.ID + "/approve"} {
		if code, _ := b.post(path); code != 403 {
			t.Errorf("POST %s: stato %d", path, code)
		}
	}
	if _, body := f.browser().get("/"); !strings.Contains(body, `action="/login"`) {
		t.Error("la pagina principale non richiede l'accesso")
	}
}

func TestCrossSiteRequestsAreRejected(t *testing.T) {
	f := setup(t)
	f.user("anna", false)
	b := f.signIn("anna")
	for _, h := range [][2]string{{"Origin", "https://evil.example"}, {"Sec-Fetch-Site", "cross-site"}} {
		r, _ := http.NewRequest("POST", f.url+"/notes", strings.NewReader("content=x"))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		r.Header.Set(h[0], h[1])
		if code, _ := b.do(r); code != 403 {
			t.Errorf("%v: stato %d", h, code)
		}
	}
}

func TestRegistrationAndUserStates(t *testing.T) {
	f := setup(t)
	f.user("capo", true)
	boss := f.signIn("capo")
	form := func(name string) []string {
		return []string{"username", name, "password", password, "password2", password}
	}

	b := f.browser()
	code, body := b.post("/register", "username", "bruno", "password", "corta", "password2", "corta")
	want(t, "password corta", code, body, 400, "at least 10")
	code, body = b.post("/register", form("bruno")...)
	want(t, "registrazione", code, body, 200, "Account created")
	_, body = b.post("/login", "username", "bruno", "password", password)
	if !strings.Contains(body, "Waiting for approval") {
		t.Fatal("un utente in attesa può usare il servizio")
	}
	if code, body := b.post("/tokens", "name", "x"); !strings.Contains(body, "Waiting for approval") {
		t.Fatalf("un utente in attesa può creare token: %d", code)
	}

	u, err := f.store.UserByUsername(t.Context(), "bruno")
	check(t, err)
	page := "/admin/users/" + u.ID
	code, body = boss.post(page + "/approve")
	want(t, "approvazione", code, body, 200, "active")
	code, body = b.post("/tokens", "name", "mac", "days", "30")
	want(t, "token", code, body, 200, "scribidea_")
	secret := regexp.MustCompile(`scribidea_[\w-]{43}`).FindString(body)
	if _, body := b.get("/tokens"); strings.Contains(body, secret) {
		t.Fatal("il token resta visibile")
	}

	// Il blocco vale subito per sessione e token.
	boss.post(page + "/block")
	if _, body := b.get("/"); !strings.Contains(body, `action="/login"`) {
		t.Fatal("la sessione di un utente bloccato resta valida")
	}
	if _, err := f.auth.Authenticate(t.Context(), secret); err == nil {
		t.Fatal("il token di un utente bloccato resta valido")
	}
	code, body = b.post("/login", "username", "bruno", "password", password)
	want(t, "accesso da bloccato", code, body, 400, "wrong username or password")
	boss.post(page + "/unblock")
	if _, err := f.auth.Authenticate(t.Context(), secret); err != nil {
		t.Fatal("il token non funziona dopo lo sblocco")
	}

	// Eliminazione in due passi.
	code, _ = boss.post(page+"/purge", "confirm", "bruno")
	if code != 400 {
		t.Fatal("eliminazione definitiva senza quella logica")
	}
	boss.post(page + "/delete")
	if _, err := f.auth.Authenticate(t.Context(), secret); err == nil {
		t.Fatal("il token di un utente eliminato resta valido")
	}
	code, body = boss.post(page+"/purge", "confirm", "altro")
	want(t, "conferma errata", code, body, 400, "type the username")
	code, body = boss.post(page+"/purge", "confirm", "bruno")
	want(t, "eliminazione", code, body, 200, "Done.")
	if _, err := f.store.UserByID(t.Context(), u.ID); err == nil {
		t.Fatal("utente ancora presente")
	}

	// In modalità aperta non serve approvazione.
	boss.post("/admin/registration", "mode", auth.ModeOpen)
	f.browser().post("/register", form("carla")...)
	f.signIn("carla")
}

func TestAdminCannotLockThemselvesOut(t *testing.T) {
	f := setup(t)
	u := f.user("capo", true)
	b := f.signIn("capo")
	for _, action := range []string{"block", "delete", "purge", "password", "role"} {
		code, body := b.post("/admin/users/"+u.ID+"/"+action, "confirm", "capo", "role", "user")
		want(t, action, code, body, 400, "your own account")
	}
}

func TestChangeRole(t *testing.T) {
	f := setup(t)
	f.user("capo", true)
	u := f.user("bruno", false)
	boss, b := f.signIn("capo"), f.signIn("bruno")
	page := "/admin/users/" + u.ID

	if code, _ := b.post(page+"/role", "role", "admin"); code != 403 {
		t.Fatalf("un utente può assegnarsi il ruolo: %d", code)
	}
	code, body := boss.get(page)
	want(t, "pagina", code, body, 200, "Change role")
	code, body = boss.post(page+"/role", "role", "altro")
	want(t, "ruolo sconosciuto", code, body, 400, "unknown role")
	code, body = boss.post(page+"/role", "role", "user")
	want(t, "stesso ruolo", code, body, 400, "already has this role")

	// Vale subito, senza un nuovo accesso.
	code, body = boss.post(page+"/role", "role", "admin")
	want(t, "promozione", code, body, 200, "Done.")
	code, body = b.get("/admin/users")
	want(t, "pagina da amministratore", code, body, 200, "capo")
	code, body = boss.post(page+"/role", "role", "user")
	want(t, "rimozione", code, body, 200, "Done.")
	if code, _ := b.get("/admin/users"); code != 403 {
		t.Fatalf("il ruolo tolto vale ancora: %d", code)
	}
	code, body = boss.get("/admin/audit")
	want(t, "registro", code, body, 200, "Administrator role assigned")
	want(t, "registro", code, body, 200, "Administrator role removed")

	boss.post(page + "/delete")
	if code, _ := boss.post(page+"/role", "role", "admin"); code != 400 {
		t.Fatalf("ruolo cambiato a un utente eliminato: %d", code)
	}
}

// Richieste già autorizzate, ma eseguite una dopo l'altra: la seconda non deve
// lasciare il servizio senza amministratori.
func TestLastAdminRemains(t *testing.T) {
	f := setup(t)
	a, b := f.user("capo", true), f.user("vice", true)
	by := func(u store.User) auth.Actor { return auth.Actor{ID: u.ID, Client: auth.ClientWeb} }
	check(t, f.auth.SetRole(t.Context(), by(a), b.ID, store.RoleUser))
	if err := f.auth.SetRole(t.Context(), by(b), a.ID, store.RoleUser); err == nil {
		t.Fatal("un ex amministratore toglie il ruolo all'ultimo rimasto")
	}
	if err := f.auth.SetBlocked(t.Context(), by(b), a.ID, true); err == nil {
		t.Fatal("un ex amministratore blocca l'ultimo rimasto")
	}
}

// La lettura da parte dell'amministratore è ammessa, ma lascia traccia.
func TestAdminReadingIsRecorded(t *testing.T) {
	f := setup(t)
	boss, anna := f.user("capo", true), f.user("anna", false)
	p := auth.Principal{UserID: anna.ID, Scopes: []string{auth.ScopeWrite}}
	n, err := notes.New(f.store, 1000, 0).Save(t.Context(), p, "", "diario")
	check(t, err)
	b := f.signIn("capo")
	base := "/admin/users/" + anna.ID + "/notes"
	code, body := b.get(base)
	want(t, "elenco", code, body, 200, "diario")
	if strings.Contains(body, "/delete") || strings.Contains(body, "/export") {
		t.Fatal("l'elenco in consultazione offre i comandi delle note")
	}
	code, body = b.get(base + "/" + n.ID)
	want(t, "lettura", code, body, 200, "diario")
	if strings.Contains(body, "/edit") || strings.Contains(body, "/delete") || strings.Contains(body, "/export") {
		t.Fatal("la consultazione offre comandi di modifica")
	}
	log, err := f.store.ListAudit(t.Context(), anna.ID, 2, 0)
	check(t, err)
	if log[0].Action != "admin.note.read" || log[0].ActorID != boss.ID || log[0].TargetID != n.ID || log[1].Action != "admin.notes.list" {
		t.Fatalf("%+v", log)
	}
	_, body = f.signIn("anna").get("/account")
	if !strings.Contains(body, "Note read by an administrator") {
		t.Fatal("l'utente non vede la lettura nel proprio account")
	}
}

func TestAdminPages(t *testing.T) {
	f := setup(t)
	f.user("capo", true)
	b := f.signIn("capo")
	code, body := b.post("/admin/backup")
	want(t, "backup", code, body, 200, "Backup created.")
	code, body = b.get("/admin/audit")
	want(t, "registro", code, body, 200, "Backup created")
	code, body = b.post("/admin/users", "username", "dario")
	want(t, "nuovo utente", code, body, 200, "Temporary password for dario")
	temp := regexp.MustCompile(`<pre>(\w+)</pre>`).FindStringSubmatch(body)[1]
	if _, err := f.auth.Login(t.Context(), "dario", temp); err != nil {
		t.Fatal(err)
	}
}

func TestPasswordChangeAndLoginLimit(t *testing.T) {
	f := setup(t)
	f.user("anna", false)
	b, other := f.signIn("anna"), f.signIn("anna")
	code, body := b.post("/account/password", "current", "errata", "password", "nuova password", "password2", "nuova password")
	want(t, "password attuale errata", code, body, 400, "current password is wrong")
	code, body = b.post("/account/password", "current", password, "password", "nuova password", "password2", "nuova password")
	want(t, "cambio password", code, body, 200, "Password changed.")
	if _, body := other.get("/"); !strings.Contains(body, `action="/login"`) {
		t.Fatal("le altre sessioni restano aperte")
	}
	for range 10 {
		code, _ = b.post("/login", "username", "anna", "password", "x")
	}
	if code != http.StatusTooManyRequests {
		t.Fatalf("nessun limite ai tentativi: %d", code)
	}
}

func TestLanguage(t *testing.T) {
	for in, want := range map[string]string{
		"": "en", "it-IT,it;q=0.9,en;q=0.8": "it", "en-US,it;q=0.5": "en", "fr,it;q=0.5": "it", "de": "en",
	} {
		if got := language(in); got != want {
			t.Errorf("%q: %s", in, got)
		}
	}
}

// Ogni testo dell'interfaccia e ogni messaggio d'errore ha una traduzione con
// gli stessi segnaposto.
func TestTranslationsAreComplete(t *testing.T) {
	used := map[string]string{}
	collect := func(pattern, glob string) {
		paths, err := filepath.Glob(glob)
		check(t, err)
		if len(paths) == 0 {
			t.Fatalf("nessun file per %s", glob)
		}
		re := regexp.MustCompile(pattern)
		for _, p := range paths {
			if strings.HasSuffix(p, "_test.go") {
				continue
			}
			data, err := os.ReadFile(p)
			check(t, err)
			for _, m := range re.FindAllStringSubmatch(string(data), -1) {
				text, err := strconv.Unquote(m[1])
				check(t, err)
				used[text] = p
			}
		}
	}
	const quoted = `("(?:[^"\\]|\\.)*")`
	collect(`\.T `+quoted, "templates/*.html")
	collect(`(?:render|form)\(r, (?:http\.\w+, )?"\w+", `+quoted, "*.go")
	for _, dir := range []string{"*.go", "../auth/*.go", "../notes/*.go"} {
		collect(`input\.Errorf\(`+quoted, dir)
	}
	for _, m := range []map[string]string{flashes, actions} {
		for _, text := range m {
			used[text] = "i18n.go"
		}
	}
	for _, s := range []string{"admin", "user", "pending", "active", "blocked"} {
		used[s] = "stati"
	}
	verbs := func(s string) []string {
		v := regexp.MustCompile(`%(?:\[\d\])?([a-z])`).FindAllStringSubmatch(s, -1)
		out := []string{}
		for _, m := range v {
			out = append(out, m[1])
		}
		slices.Sort(out)
		return out
	}
	for text, where := range used {
		tr, ok := italian[text]
		if !ok {
			t.Errorf("%s: manca la traduzione di %q", where, text)
		} else if !slices.Equal(verbs(text), verbs(tr)) {
			t.Errorf("segnaposto diversi in %q", tr)
		}
	}
	for text := range italian {
		if _, ok := used[text]; !ok {
			t.Errorf("traduzione non usata: %q", text)
		}
	}
	if got := translate("it", "%d results for “%s”", 2, "x"); got != `Risultati per “x”: 2` {
		t.Error(fmt.Sprint(got))
	}
}
