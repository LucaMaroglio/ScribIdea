// SPDX-FileCopyrightText: 2026 Luca Maroglio
// SPDX-License-Identifier: GPL-3.0-only

package web

import (
	"errors"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"github.com/LucaMaroglio/ScribIdea/internal/auth"
	"github.com/LucaMaroglio/ScribIdea/internal/httpx"
	"github.com/LucaMaroglio/ScribIdea/internal/input"
	"github.com/LucaMaroglio/ScribIdea/internal/notes"
	"github.com/LucaMaroglio/ScribIdea/internal/store"
)

var errTooMany = input.Errorf("too many attempts, try again in a few minutes")

// Accesso e registrazione

func (s *server) loginForm(r *request) error {
	if r.user != nil {
		return r.redirect("/", "")
	}
	return s.render(r, http.StatusOK, "login", "Sign in", "", nil)
}

func (s *server) login(r *request) error {
	username := r.FormValue("username")
	ip := httpx.ClientIP(r.Request, s.BehindProxy)
	if !s.logins.Allow(ip) {
		return s.render(r, http.StatusTooManyRequests, "login", "Sign in", username, errTooMany)
	}
	in, err := s.auth.Login(r.Context(), username, r.FormValue("password"))
	if err != nil {
		// Il nome utente non va nel log: potrebbe essere una password scritta
		// nel campo sbagliato.
		s.Log.Warn("web sign-in failed", "ip", ip)
		return s.form(r, "login", "Sign in", username, err)
	}
	if in.Pending != "" {
		return s.render(r, http.StatusOK, "code", "Verification code", in.Pending, nil)
	}
	s.setSession(r, in.Session)
	return r.redirect("/", "")
}

// loginCode riceve il secondo passaggio; l'accesso in corso viaggia in un campo
// nascosto.
func (s *server) loginCode(r *request) error {
	pending := r.FormValue("login")
	session, err := s.auth.LoginCode(r.Context(), pending, r.FormValue("code"))
	if errors.Is(err, auth.ErrLoginExpired) {
		return s.form(r, "login", "Sign in", "", err)
	}
	if err != nil {
		s.Log.Warn("web verification code rejected", "ip", httpx.ClientIP(r.Request, s.BehindProxy))
		return s.form(r, "code", "Verification code", pending, err)
	}
	s.setSession(r, session)
	return r.redirect("/", "")
}

func (s *server) setSession(r *request, secret string) {
	s.setCookie(r, secret, int(auth.SessionTTL.Seconds()))
}

func (s *server) setCookie(r *request, value string, maxAge int) {
	http.SetCookie(r.w, &http.Cookie{
		Name: cookieName, Value: value, Path: "/", MaxAge: maxAge,
		HttpOnly: true, Secure: s.BehindProxy, SameSite: http.SameSiteLaxMode,
	})
}

func (s *server) logout(r *request) error {
	if c, err := r.Cookie(cookieName); err == nil {
		if err := s.auth.Logout(r.Context(), c.Value); err != nil {
			return err
		}
	}
	s.setCookie(r, "", -1)
	return r.redirect("/login", "signed-out")
}

type registerData struct {
	In       auth.NewUser
	Approval bool
	Min      int
}

func (s *server) registerPage(r *request, in auth.NewUser, cause error) error {
	mode, err := s.auth.RegistrationMode(r.Context())
	if err != nil {
		return err
	}
	in.Password = ""
	d := registerData{in, mode == auth.ModeApproval, auth.MinPasswordChars}
	if cause != nil {
		return s.form(r, "register", "Create an account", d, cause)
	}
	return s.render(r, http.StatusOK, "register", "Create an account", d, nil)
}

func (s *server) registerForm(r *request) error { return s.registerPage(r, auth.NewUser{}, nil) }

func (s *server) register(r *request) error {
	in := auth.NewUser{
		Username: r.FormValue("username"), DisplayName: r.FormValue("display_name"),
		Email: r.FormValue("email"), Password: r.FormValue("password"),
	}
	if !s.registrations.Allow(httpx.ClientIP(r.Request, s.BehindProxy)) {
		return s.registerPage(r, in, errTooMany)
	}
	if in.Password != r.FormValue("password2") {
		return s.registerPage(r, in, input.Errorf("the two passwords are different"))
	}
	if _, err := s.auth.Register(r.Context(), in); err != nil {
		return s.registerPage(r, in, err)
	}
	return r.redirect("/login", "registered")
}

// Note

type listData struct {
	Notes []store.NoteSummary
	Total int
	Query string
	Pager pager
	// Base è l'inizio degli indirizzi delle note.
	Base  string
	Owner *store.User // solo nella consultazione dell'amministratore
}

func (s *server) list(r *request, p auth.Principal) (listData, error) {
	d := listData{Query: strings.TrimSpace(r.URL.Query().Get("q")), Base: "/notes/"}
	var err error
	if d.Query != "" {
		d.Notes, err = s.notes.Search(r.Context(), p, d.Query, notes.MaxLimit)
		d.Total = len(d.Notes)
		return d, err
	}
	offset := r.offset()
	d.Notes, d.Total, err = s.notes.List(r.Context(), p, notes.ListOptions{Limit: pageSize, Offset: offset})
	if err == nil && len(d.Notes) == 0 && d.Total > 0 {
		// Pagina oltre la fine, per esempio dopo averne eliminato l'ultima nota.
		offset = (d.Total - 1) / pageSize * pageSize
		d.Notes, d.Total, err = s.notes.List(r.Context(), p, notes.ListOptions{Limit: pageSize, Offset: offset})
	}
	d.Pager = newPager(offset, d.Total > offset+pageSize)
	return d, err
}

func (s *server) noteList(r *request) error {
	d, err := s.list(r, r.principal())
	if err != nil {
		return err
	}
	return s.render(r, http.StatusOK, "notes", "Notes", d, nil)
}

type noteData struct {
	Note  store.Note
	Owner *store.User
	// Return è la pagina dell'elenco.
	Return string
}

func (s *server) noteView(r *request) error {
	n, err := s.notes.Get(r.Context(), r.principal(), r.PathValue("id"))
	if err != nil {
		return err
	}
	return s.render(r, http.StatusOK, "note", n.Title, noteData{Note: n, Return: "/"}, nil)
}

func (s *server) noteNew(r *request) error {
	return s.render(r, http.StatusOK, "edit", "New note", store.Note{}, nil)
}

func (s *server) noteEdit(r *request) error {
	n, err := s.notes.Get(r.Context(), r.principal(), r.PathValue("id"))
	if err != nil {
		return err
	}
	return s.render(r, http.StatusOK, "edit", "Edit note", n, nil)
}

// noteForm legge il modulo; i browser inviano gli a capo come CRLF.
func noteForm(r *request) (title, content string, err error) {
	if err := r.ParseForm(); err != nil {
		return "", "", err
	}
	return r.PostFormValue("title"), strings.ReplaceAll(r.PostFormValue("content"), "\r\n", "\n"), nil
}

func (s *server) noteCreate(r *request) error {
	title, content, err := noteForm(r)
	if err != nil {
		return err
	}
	n, err := s.notes.Save(r.Context(), r.principal(), title, content)
	if err != nil {
		return s.form(r, "edit", "New note", store.Note{Title: title, Content: content}, err)
	}
	return r.redirect("/notes/"+n.ID, "saved")
}

func (s *server) noteUpdate(r *request) error {
	id := r.PathValue("id")
	title, content, err := noteForm(r)
	if err != nil {
		return err
	}
	if strings.TrimSpace(content) == "" {
		err = input.Errorf("content cannot be empty")
	} else {
		_, err = s.notes.Update(r.Context(), r.principal(), id, title, content)
	}
	if err != nil {
		return s.form(r, "edit", "Edit note", store.Note{ID: id, Title: title, Content: content}, err)
	}
	return r.redirect("/notes/"+id, "saved")
}

func (s *server) noteDelete(r *request) error {
	if err := s.notes.Delete(r.Context(), r.principal(), r.PathValue("id")); err != nil {
		return err
	}
	// Dall'elenco si torna alla stessa ricerca o alla stessa pagina.
	back := url.Values{"msg": {"trashed"}}
	if q := r.PostFormValue("q"); q != "" {
		back.Set("q", q)
	}
	if n, err := strconv.Atoi(r.PostFormValue("page")); err == nil && n > 1 {
		back.Set("page", strconv.Itoa(n))
	}
	return r.redirect("/?"+back.Encode(), "")
}

type historyData struct {
	Note      store.Note
	Revisions []store.Revision
	Keep      int
}

func (s *server) noteHistory(r *request) error {
	n, err := s.notes.Get(r.Context(), r.principal(), r.PathValue("id"))
	if err != nil {
		return err
	}
	revs, err := s.notes.Revisions(r.Context(), r.principal(), n.ID)
	if err != nil {
		return err
	}
	return s.render(r, http.StatusOK, "history", "Previous versions", historyData{n, revs, notes.KeepRevisions}, nil)
}

func (s *server) noteRevert(r *request) error {
	id := r.PathValue("id")
	if _, err := s.notes.Revert(r.Context(), r.principal(), id, r.FormValue("revision")); err != nil {
		return err
	}
	return r.redirect("/notes/"+id, "reverted")
}

// Cestino

func (s *server) trash(r *request) error {
	offset := r.offset()
	list, total, err := s.notes.Trash(r.Context(), r.principal(), pageSize, offset)
	if err != nil {
		return err
	}
	return s.render(r, http.StatusOK, "trash", "Trash", listData{Notes: list, Total: total, Pager: newPager(offset, total > offset+pageSize)}, nil)
}

func (s *server) trashRestore(r *request) error {
	id := r.PathValue("id")
	if err := s.notes.Restore(r.Context(), r.principal(), id); err != nil {
		return err
	}
	return r.redirect("/notes/"+id, "restored")
}

func (s *server) trashPurge(r *request) error {
	if err := s.notes.Purge(r.Context(), r.principal(), r.PathValue("id")); err != nil {
		return err
	}
	return r.redirect("/trash", "purged")
}

func (s *server) trashEmpty(r *request) error {
	if err := s.notes.EmptyTrash(r.Context(), r.principal()); err != nil {
		return err
	}
	return r.redirect("/trash", "emptied")
}

// Token

type tokenRow struct {
	store.Token
	Expired, ReadOnly bool
}

func tokenRows(list []store.Token) []tokenRow {
	rows := make([]tokenRow, len(list))
	for i, t := range list {
		rows[i] = tokenRow{t, t.ExpiresAt != nil && !time.Now().Before(*t.ExpiresAt), !auth.Principal{Scopes: t.Scopes}.Can(auth.ScopeWrite)}
	}
	return rows
}

type tokensData struct {
	Tokens []tokenRow
	Secret string // mostrato una sola volta
	Name   string
}

func (s *server) tokensPage(r *request, d tokensData, cause error) error {
	list, err := s.auth.ListTokens(r.Context(), r.user.Username)
	if err != nil {
		return err
	}
	d.Tokens = tokenRows(list)
	if cause != nil {
		return s.form(r, "tokens", "Tokens", d, cause)
	}
	return s.render(r, http.StatusOK, "tokens", "Tokens", d, nil)
}

func (s *server) tokens(r *request) error { return s.tokensPage(r, tokensData{}, nil) }

func (s *server) tokenCreate(r *request) error {
	days, err := strconv.Atoi(r.FormValue("days"))
	if err != nil || days < 0 || days > 3650 {
		days = 0
		if r.FormValue("days") != "" {
			return s.tokensPage(r, tokensData{Name: r.FormValue("name")}, input.Errorf("the number of days is not valid"))
		}
	}
	secret, t, err := s.auth.CreateToken(r.Context(), r.actor(), auth.NewToken{
		Username: r.user.Username, Name: r.FormValue("name"),
		ReadOnly: r.FormValue("read_only") != "", TTL: time.Duration(days) * 24 * time.Hour,
	})
	if err != nil {
		return s.tokensPage(r, tokensData{Name: r.FormValue("name")}, err)
	}
	return s.tokensPage(r, tokensData{Secret: secret, Name: t.Name}, nil)
}

func (s *server) tokenRevoke(r *request) error {
	if err := s.auth.RevokeToken(r.Context(), r.actor(), r.user.ID, r.PathValue("id")); err != nil {
		return err
	}
	return r.redirect("/tokens", "revoked")
}

// Account

type accountData struct {
	Min     int
	Entries []store.AuditEntry
}

func (s *server) accountPage(r *request, cause error) error {
	entries, err := s.store.ListAudit(r.Context(), r.user.ID, pageSize, 0)
	if err != nil {
		return err
	}
	d := accountData{auth.MinPasswordChars, entries}
	if cause != nil {
		return s.form(r, "account", "Account", d, cause)
	}
	return s.render(r, http.StatusOK, "account", "Account", d, nil)
}

func (s *server) account(r *request) error { return s.accountPage(r, nil) }

func (s *server) accountPassword(r *request) error {
	if !s.logins.Allow("user:" + r.user.ID) {
		return s.accountPage(r, errTooMany)
	}
	next := r.FormValue("password")
	if next != r.FormValue("password2") {
		return s.accountPage(r, input.Errorf("the two passwords are different"))
	}
	if err := s.auth.ChangePassword(r.Context(), *r.user, r.FormValue("current"), next); err != nil {
		return s.accountPage(r, err)
	}
	s.setCookie(r, "", -1)
	return r.redirect("/login", "password")
}
