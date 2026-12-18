// SPDX-FileCopyrightText: 2026 Luca Maroglio
// SPDX-License-Identifier: GPL-3.0-only

package web

import (
	"net/http"
	"path/filepath"
	"time"

	"github.com/LucaMaroglio/ScribIdea/internal/archive"
	"github.com/LucaMaroglio/ScribIdea/internal/auth"
	"github.com/LucaMaroglio/ScribIdea/internal/input"
	"github.com/LucaMaroglio/ScribIdea/internal/mcp"
	"github.com/LucaMaroglio/ScribIdea/internal/store"
)

type statusData struct {
	Version, Driver        string
	Started                time.Time
	Users, Pending         int
	Notes, Trashed         int
	Calls                  []mcp.Call
	Names                  map[string]string // nome utente per id
	Backups                []archive.File
	BackupDir, Mode        string
	ModeOpen, ModeApproval string
}

func (s *server) status(r *request) error {
	users, err := s.auth.Users(r.Context())
	if err != nil {
		return err
	}
	d := statusData{
		Version: s.Version, Driver: s.Driver, Started: s.started, Users: len(users), Calls: s.Calls.Recent(),
		Names: names(users), BackupDir: s.BackupDir, ModeOpen: auth.ModeOpen, ModeApproval: auth.ModeApproval,
	}
	for _, u := range users {
		d.Notes += u.Notes
		d.Trashed += u.Trashed
		if u.Status == store.StatusPending {
			d.Pending++
		}
	}
	if d.Backups, err = archive.Backups(s.BackupDir); err != nil {
		return err
	}
	if d.Mode, err = s.auth.RegistrationMode(r.Context()); err != nil {
		return err
	}
	return s.render(r, http.StatusOK, "status", "Service status", d, nil)
}

func names(users []store.UserInfo) map[string]string {
	m := make(map[string]string, len(users))
	for _, u := range users {
		m[u.ID] = u.Username
	}
	return m
}

func (s *server) backup(r *request) error {
	path, err := archive.Backup(r.Context(), s.store, s.BackupDir)
	if err != nil {
		return err
	}
	if err := s.auth.Record(r.Context(), r.actor(), r.user.ID, "backup.create", filepath.Base(path)); err != nil {
		return err
	}
	return r.redirect("/admin", "backup")
}

func (s *server) registrationMode(r *request) error {
	if err := s.auth.SetRegistrationMode(r.Context(), r.actor(), r.FormValue("mode")); err != nil {
		return err
	}
	return r.redirect("/admin", "settings")
}

// Utenti

type usersData struct {
	Users    []store.UserInfo
	In       auth.NewUser
	Password string // password provvisoria, mostrata una sola volta
	Created  string
}

func (s *server) usersPage(r *request, d usersData, cause error) error {
	var err error
	if d.Users, err = s.auth.Users(r.Context()); err != nil {
		return err
	}
	if cause != nil {
		return s.form(r, "users", "Users", d, cause)
	}
	return s.render(r, http.StatusOK, "users", "Users", d, nil)
}

func (s *server) users(r *request) error { return s.usersPage(r, usersData{}, nil) }

func (s *server) userCreate(r *request) error {
	in := auth.NewUser{
		Username: r.FormValue("username"), DisplayName: r.FormValue("display_name"), Email: r.FormValue("email"),
		Admin: r.FormValue("admin") != "", Password: auth.RandomPassword(),
	}
	u, err := s.auth.AddUser(r.Context(), r.actor(), in)
	if err != nil {
		return s.usersPage(r, usersData{In: in}, err)
	}
	return s.usersPage(r, usersData{Password: in.Password, Created: u.Username}, nil)
}

type userData struct {
	Target   store.User
	Self     bool
	Tokens   []tokenRow
	Password string
}

func (s *server) userPage(r *request, id, password string) error {
	u, err := s.auth.User(r.Context(), id)
	if err != nil {
		return err
	}
	tokens, err := s.auth.ListTokens(r.Context(), u.Username)
	if err != nil {
		return err
	}
	return s.render(r, http.StatusOK, "user", u.Username, userData{u, u.ID == r.user.ID, tokenRows(tokens), password}, nil)
}

func (s *server) userView(r *request) error { return s.userPage(r, r.PathValue("id"), "") }

func (s *server) userAction(r *request) error {
	ctx, by, id := r.Context(), r.actor(), r.PathValue("id")
	back := "/admin/users/" + id
	var err error
	switch r.PathValue("action") {
	case "approve":
		err = s.auth.Approve(ctx, by, id)
	case "reject":
		err, back = s.auth.Reject(ctx, by, id), "/admin/users"
	case "block":
		err = s.auth.SetBlocked(ctx, by, id, true)
	case "unblock":
		err = s.auth.SetBlocked(ctx, by, id, false)
	case "delete":
		err = s.auth.SetDeleted(ctx, by, id, true)
	case "restore":
		err = s.auth.SetDeleted(ctx, by, id, false)
	case "purge":
		err, back = s.auth.Purge(ctx, by, id, r.FormValue("confirm")), "/admin/users"
	case "role":
		err = s.auth.SetRole(ctx, by, id, store.Role(r.FormValue("role")))
	case "totp":
		err = s.auth.ResetTOTP(ctx, by, id)
	case "password":
		password, err := s.auth.ResetPassword(ctx, by, id)
		if err != nil {
			return err
		}
		return s.userPage(r, id, password)
	default:
		err = input.Errorf("unknown operation")
	}
	if err != nil {
		return err
	}
	return r.redirect(back, "done")
}

func (s *server) userTokenRevoke(r *request) error {
	id := r.PathValue("id")
	if err := s.auth.RevokeToken(r.Context(), r.actor(), id, r.PathValue("token")); err != nil {
		return err
	}
	return r.redirect("/admin/users/"+id, "revoked")
}

// Consultazione delle note altrui, in sola lettura. La voce nel registro si
// scrive prima di mostrare i dati e l'interessato la vede nel proprio account.

func (s *server) inspect(r *request, action, target string) (store.User, auth.Principal, error) {
	u, err := s.auth.User(r.Context(), r.PathValue("id"))
	if err != nil {
		return u, auth.Principal{}, err
	}
	err = s.auth.Record(r.Context(), r.actor(), u.ID, action, target)
	return u, auth.Principal{UserID: u.ID, Client: auth.ClientWeb, Scopes: []string{auth.ScopeRead}}, err
}

func (s *server) userNotes(r *request) error {
	u, p, err := s.inspect(r, "admin.notes.list", "")
	if err != nil {
		return err
	}
	d, err := s.list(r, p)
	if err != nil {
		return err
	}
	d.Owner, d.Base = &u, "/admin/users/"+u.ID+"/notes/"
	return s.render(r, http.StatusOK, "notes", "Notes", d, nil)
}

func (s *server) userNote(r *request) error {
	u, p, err := s.inspect(r, "admin.note.read", r.PathValue("note"))
	if err != nil {
		return err
	}
	n, err := s.notes.Get(r.Context(), p, r.PathValue("note"))
	if err != nil {
		return err
	}
	return s.render(r, http.StatusOK, "note", n.Title, noteData{n, &u, "/admin/users/" + u.ID + "/notes"}, nil)
}

type auditData struct {
	Entries []store.AuditEntry
	Names   map[string]string
	Pager   pager
}

func (s *server) audit(r *request) error {
	users, err := s.auth.Users(r.Context())
	if err != nil {
		return err
	}
	offset := r.offset()
	entries, err := s.store.ListAudit(r.Context(), "", pageSize+1, offset)
	if err != nil {
		return err
	}
	more := len(entries) > pageSize
	return s.render(r, http.StatusOK, "audit", "Activity log",
		auditData{entries[:min(len(entries), pageSize)], names(users), newPager(offset, more)}, nil)
}
