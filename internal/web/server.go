// SPDX-FileCopyrightText: 2026 Luca Maroglio
// SPDX-License-Identifier: GPL-3.0-only

// Package web è l'interfaccia di gestione: pagine HTML. JavaScript serve solo
// per copiare negli appunti.
package web

import (
	"bytes"
	"embed"
	"errors"
	"html/template"
	"io/fs"
	"log/slog"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/LucaMaroglio/ScribIdea/internal/auth"
	"github.com/LucaMaroglio/ScribIdea/internal/httpx"
	"github.com/LucaMaroglio/ScribIdea/internal/input"
	"github.com/LucaMaroglio/ScribIdea/internal/mcp"
	"github.com/LucaMaroglio/ScribIdea/internal/notes"
	"github.com/LucaMaroglio/ScribIdea/internal/store"
)

//go:embed templates static
var files embed.FS

const (
	cookieName = "scribidea_session"
	pageSize   = 30
)

type Options struct {
	Version         string
	Driver          string
	BackupDir       string
	AllowedHosts    []string
	BehindProxy     bool
	MaxContentBytes int
	Calls           *mcp.CallLog
	Log             *slog.Logger
}

type server struct {
	Options
	store   store.Store
	auth    *auth.Service
	notes   *notes.Service
	tmpl    *template.Template
	started time.Time
	// Limiti per indirizzo IP, contro tentativi ripetuti.
	logins, registrations *httpx.Limiter
}

// request raccoglie i dati di una richiesta già autenticata.
type request struct {
	*http.Request
	w    http.ResponseWriter
	user *store.User // nil nelle pagine pubbliche
	lang string
}

type handler func(*request) error

type access int

const (
	public access = iota
	member        // utente attivo
	admin
)

func NewHandler(st store.Store, a *auth.Service, n *notes.Service, o Options) (http.Handler, error) {
	tmpl, err := template.ParseFS(files, "templates/*.html")
	if err != nil {
		return nil, err
	}
	s := &server{
		Options: o, store: st, auth: a, notes: n, tmpl: tmpl, started: time.Now(),
		logins:        httpx.NewLimiter(10, 10*time.Minute),
		registrations: httpx.NewLimiter(5, time.Hour),
	}
	static, err := fs.Sub(files, "static")
	if err != nil {
		return nil, err
	}
	mux := http.NewServeMux()
	mux.Handle("GET /static/", http.StripPrefix("/static/", http.FileServerFS(static)))
	on := func(pattern string, level access, h handler) { mux.Handle(pattern, s.wrap(level, h)) }

	on("GET /login", public, s.loginForm)
	on("POST /login", public, s.login)
	on("POST /login/code", public, s.loginCode)
	on("POST /logout", public, s.logout)
	on("GET /register", public, s.registerForm)
	on("POST /register", public, s.register)

	on("GET /{$}", member, s.noteList)
	on("GET /notes/new", member, s.noteNew)
	on("POST /notes", member, s.noteCreate)
	on("GET /notes/{id}", member, s.noteView)
	on("GET /notes/{id}/edit", member, s.noteEdit)
	on("POST /notes/{id}", member, s.noteUpdate)
	on("POST /notes/{id}/delete", member, s.noteDelete)
	on("GET /notes/{id}/export", member, s.noteExport)
	on("GET /notes/{id}/history", member, s.noteHistory)
	on("POST /notes/{id}/revert", member, s.noteRevert)
	on("GET /trash", member, s.trash)
	on("POST /trash/empty", member, s.trashEmpty)
	on("POST /trash/{id}/restore", member, s.trashRestore)
	on("POST /trash/{id}/purge", member, s.trashPurge)
	on("GET /tokens", member, s.tokens)
	on("POST /tokens", member, s.tokenCreate)
	on("POST /tokens/{id}/revoke", member, s.tokenRevoke)
	on("GET /account", member, s.account)
	on("POST /account/password", member, s.accountPassword)
	on("GET /account/totp", member, s.totpForm)
	on("POST /account/totp", member, s.totpEnable)
	on("POST /account/totp/off", member, s.totpDisable)

	on("GET /admin", admin, s.status)
	on("POST /admin/backup", admin, s.backup)
	on("GET /admin/users", admin, s.users)
	on("POST /admin/users", admin, s.userCreate)
	on("GET /admin/users/{id}", admin, s.userView)
	on("POST /admin/users/{id}/{action}", admin, s.userAction)
	on("GET /admin/users/{id}/notes", admin, s.userNotes)
	on("GET /admin/users/{id}/notes/{note}", admin, s.userNote)
	on("POST /admin/users/{id}/tokens/{token}/revoke", admin, s.userTokenRevoke)
	on("POST /admin/registration", admin, s.registrationMode)
	on("GET /admin/audit", admin, s.audit)

	// Un testo inviato da un modulo può triplicare per la codifica.
	limit := int64(o.MaxContentBytes)*3 + 64*1024
	h := http.MaxBytesHandler(http.NewCrossOriginProtection().Handler(mux), limit)
	return httpx.CheckHost(o.AllowedHosts, headers(h)), nil
}

func headers(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; connect-src 'self'; style-src 'self'; img-src 'self'; form-action 'self'; frame-ancestors 'none'; base-uri 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		h.Set("Cache-Control", "no-store") // le pagine contengono note e token
		next.ServeHTTP(w, r)
	})
}

// wrap riconosce l'utente, controlla il livello richiesto e gestisce gli errori.
func (s *server) wrap(level access, h handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, hr *http.Request) {
		r := &request{Request: hr, w: w, lang: language(hr.Header.Get("Accept-Language"))}
		if c, err := hr.Cookie(cookieName); err == nil {
			u, err := s.auth.SessionUser(hr.Context(), c.Value)
			if err == nil {
				r.user = &u
			} else if !errors.Is(err, auth.ErrUnauthorized) {
				s.fail(r, err)
				return
			}
		}
		if level != public {
			switch {
			case r.user == nil:
				r.redirect("/login", "")
				return
			case r.user.Status == store.StatusPending:
				s.render(r, http.StatusOK, "pending", "Waiting for approval", nil, nil)
				return
			case level == admin && r.user.Role != store.RoleAdmin:
				s.render(r, http.StatusForbidden, "error", "Not allowed", nil, input.Errorf("this page is for administrators"))
				return
			}
		}
		if err := h(r); err != nil {
			s.fail(r, err)
		}
	})
}

func (s *server) fail(r *request, err error) {
	var in *input.Error
	var tooBig *http.MaxBytesError
	switch {
	case errors.As(err, &in):
		s.render(r, http.StatusBadRequest, "error", "Operation not completed", nil, err)
	case errors.As(err, &tooBig):
		s.render(r, http.StatusRequestEntityTooLarge, "error", "Operation not completed", nil, input.Errorf("the text is too long"))
	default:
		s.Log.Error("web request failed", "path", r.Pattern, "error", err)
		s.render(r, http.StatusInternalServerError, "error", "Operation not completed", nil, input.Errorf("internal error, see the server log"))
	}
}

// page contiene i dati comuni a tutti i modelli HTML.
type page struct {
	Lang  string
	User  *store.User
	Title string
	Path  string
	Flash string
	Error string
	Data  any
	Body  template.HTML
}

// T traduce un testo dell'interfaccia.
func (p page) T(text string, args ...any) string { return translate(p.Lang, text, args...) }

// Current indica se la pagina appartiene alla voce di menu.
func (p page) Current(href string) bool {
	switch href {
	case "/":
		return p.Path == "/" || strings.HasPrefix(p.Path, "/notes")
	case "/admin":
		return p.Path == href
	}
	return strings.HasPrefix(p.Path, href)
}

func (p page) Time(t time.Time) string {
	if p.Lang == "it" {
		return t.Local().Format("02/01/2006 15:04")
	}
	return t.Local().Format("2006-01-02 15:04")
}

func (p page) Action(a string) string {
	if text, ok := actions[a]; ok {
		return p.T(text)
	}
	return a
}

// render compone la pagina. Un errore di input viene mostrato sopra il
// contenuto, così il modulo conserva quanto scritto.
func (s *server) render(r *request, status int, name, title string, data any, cause error) error {
	p := page{Lang: r.lang, User: r.user, Title: translate(r.lang, title), Path: r.URL.Path, Data: data}
	if text, ok := flashes[r.URL.Query().Get("msg")]; ok {
		p.Flash = p.T(text)
	}
	var in *input.Error
	if errors.As(cause, &in) {
		p.Error = p.T(in.Format, in.Args...)
	}
	var body, out bytes.Buffer
	err := s.tmpl.ExecuteTemplate(&body, name, p)
	if err == nil {
		p.Body = template.HTML(body.String()) // già protetto dal modello HTML
		err = s.tmpl.ExecuteTemplate(&out, "layout", p)
	}
	if err != nil {
		s.Log.Error("template failed", "template", name, "error", err)
		http.Error(r.w, "internal error", http.StatusInternalServerError)
		return nil
	}
	r.w.Header().Set("Content-Type", "text/html; charset=utf-8")
	r.w.WriteHeader(status)
	_, _ = out.WriteTo(r.w)
	return nil
}

// form mostra di nuovo un modulo dopo un errore di input; gli altri errori
// seguono la gestione comune.
func (s *server) form(r *request, name, title string, data any, cause error) error {
	var in *input.Error
	if !errors.As(cause, &in) {
		return cause
	}
	return s.render(r, http.StatusBadRequest, name, title, data, cause)
}

// redirect porta a una pagina dopo un'operazione; msg è una chiave di flashes.
func (r *request) redirect(path, msg string) error {
	if msg != "" {
		path += "?msg=" + url.QueryEscape(msg)
	}
	http.Redirect(r.w, r.Request, path, http.StatusSeeOther)
	return nil
}

func (r *request) actor() auth.Actor { return auth.Actor{ID: r.user.ID, Client: auth.ClientWeb} }

// principal dà accesso completo alle sole note dell'utente collegato.
func (r *request) principal() auth.Principal {
	return auth.Principal{UserID: r.user.ID, Client: auth.ClientWeb, Scopes: []string{auth.ScopeRead, auth.ScopeWrite}}
}

// pager calcola gli estremi di una pagina di risultati.
type pager struct{ Page, Prev, Next int }

func (r *request) offset() int {
	n, err := strconv.Atoi(r.URL.Query().Get("page"))
	if err != nil || n < 1 || n > 1_000_000 {
		n = 1
	}
	return (n - 1) * pageSize
}

func newPager(offset int, more bool) pager {
	p := pager{Page: offset/pageSize + 1}
	p.Prev = p.Page - 1
	if more {
		p.Next = p.Page + 1
	}
	return p
}
