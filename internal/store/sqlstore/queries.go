// SPDX-FileCopyrightText: 2026 Luca Maroglio
// SPDX-License-Identifier: GPL-3.0-only

package sqlstore

import (
	"context"
	"database/sql"
	"strings"
	"time"

	"github.com/LucaMaroglio/ScribIdea/internal/store"
)

// Lunghezza, in caratteri, del testo letto per gli estratti degli elenchi.
const excerptChars = 240

type queries struct {
	c conn
	d *Dialect
}

type scanner interface{ Scan(dest ...any) error }

// Utenti

const userColumns = `id, username, display_name, email, role, status, password_hash, created_at, approved_at, deleted_at,
	totp_secret, totp_step, recovery_codes`

func (q queries) CreateUser(ctx context.Context, u store.User) error {
	_, err := q.c.ExecContext(ctx, `INSERT INTO users (`+userColumns+`) VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		u.ID, u.Username, u.DisplayName, u.Email, u.Role, u.Status, u.PasswordHash, q.d.time(u.CreatedAt), q.d.timePtr(u.ApprovedAt), q.d.timePtr(u.DeletedAt),
		u.TOTPSecret, u.TOTPStep, strings.Join(u.RecoveryCodes, " "))
	return q.d.translate(err)
}

func (q queries) UserByID(ctx context.Context, id string) (store.User, error) {
	return one(q, q.c.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users WHERE id = ?`, id), scanUser)
}

func (q queries) UserByUsername(ctx context.Context, username string) (store.User, error) {
	return one(q, q.c.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users WHERE username = ?`, username), scanUser)
}

func scanUser(row scanner) (store.User, error) {
	var u store.User
	err := row.Scan(userFields(&u)...)
	return u, err
}

// userFields elenca le destinazioni nell'ordine di userColumns.
func userFields(u *store.User) []any {
	return []any{&u.ID, &u.Username, &u.DisplayName, &u.Email, &u.Role, &u.Status, &u.PasswordHash,
		timeVal{&u.CreatedAt}, timePtr{&u.ApprovedAt}, timePtr{&u.DeletedAt},
		&u.TOTPSecret, &u.TOTPStep, words{&u.RecoveryCodes}}
}

func (q queries) SetUserStatus(ctx context.Context, id string, status store.Status) error {
	return q.execOne(ctx, `UPDATE users SET status = ? WHERE id = ?`, status, id)
}

func (q queries) SetUserRole(ctx context.Context, id string, role store.Role) error {
	return q.execOne(ctx, `UPDATE users SET role = ? WHERE id = ?`, role, id)
}

// Token

const tokenColumns = `id, user_id, name, token_hash, scopes, created_at, expires_at, last_used_at, revoked`

func (q queries) CreateToken(ctx context.Context, t store.Token) error {
	_, err := q.c.ExecContext(ctx, `INSERT INTO api_tokens (`+tokenColumns+`) VALUES (?,?,?,?,?,?,?,?,?)`,
		t.ID, t.UserID, t.Name, t.Hash, strings.Join(t.Scopes, " "), q.d.time(t.CreatedAt),
		q.d.timePtr(t.ExpiresAt), q.d.timePtr(t.LastUsedAt), t.Revoked)
	return q.d.translate(err)
}

func (q queries) TokenByID(ctx context.Context, id string) (store.Token, error) {
	return one(q, q.c.QueryRowContext(ctx, `SELECT `+tokenColumns+` FROM api_tokens WHERE id = ?`, id), scanToken)
}

func (q queries) TokenByHash(ctx context.Context, hash string) (store.Token, error) {
	return one(q, q.c.QueryRowContext(ctx, `SELECT `+tokenColumns+` FROM api_tokens WHERE token_hash = ?`, hash), scanToken)
}

func (q queries) ListTokens(ctx context.Context, userID string) ([]store.Token, error) {
	rows, err := q.c.QueryContext(ctx, `SELECT `+tokenColumns+` FROM api_tokens WHERE user_id = ? ORDER BY created_at, id`, userID)
	return collect(rows, err, scanToken)
}

func scanToken(row scanner) (store.Token, error) {
	var t store.Token
	var scopes string
	err := row.Scan(&t.ID, &t.UserID, &t.Name, &t.Hash, &scopes,
		timeVal{&t.CreatedAt}, timePtr{&t.ExpiresAt}, timePtr{&t.LastUsedAt}, &t.Revoked)
	t.Scopes = strings.Fields(scopes)
	return t, err
}

func (q queries) RevokeToken(ctx context.Context, id string) error {
	return q.execOne(ctx, `UPDATE api_tokens SET revoked = ? WHERE id = ?`, true, id)
}

func (q queries) TouchToken(ctx context.Context, id string, at time.Time) error {
	return q.execOne(ctx, `UPDATE api_tokens SET last_used_at = ? WHERE id = ?`, q.d.time(at), id)
}

// Note

const noteColumns = `id, user_id, title, content, source, created_at, updated_at, deleted_at`

func (q queries) CreateNote(ctx context.Context, n store.Note) error {
	columns, marks := noteColumns, `?,?,?,?,?,?,?,?`
	args := []any{n.ID, n.UserID, n.Title, n.Content, n.Source, q.d.time(n.CreatedAt), q.d.time(n.UpdatedAt), q.d.timePtr(n.DeletedAt)}
	if q.d.Index != nil {
		columns += `, search`
		marks += `,` + q.d.indexMark()
		args = append(args, q.d.Index(n.Title, n.Content))
	}
	_, err := q.c.ExecContext(ctx, `INSERT INTO notes (`+columns+`) VALUES (`+marks+`)`, args...)
	return q.d.translate(err)
}

func (q queries) GetNote(ctx context.Context, userID, id string) (store.Note, error) {
	n, err := scanNote(q.c.QueryRowContext(ctx,
		`SELECT `+noteColumns+` FROM notes WHERE id = ? AND user_id = ? AND deleted_at IS NULL`, id, userID))
	return n, q.d.translate(err)
}

func scanNote(row scanner) (store.Note, error) {
	var n store.Note
	err := row.Scan(&n.ID, &n.UserID, &n.Title, &n.Content, &n.Source,
		timeVal{&n.CreatedAt}, timeVal{&n.UpdatedAt}, timePtr{&n.DeletedAt})
	return n, err
}

func (q queries) UpdateNote(ctx context.Context, userID, id string, p store.NotePatch, at time.Time) error {
	set := `title = COALESCE(?, title), content = COALESCE(?, content), updated_at = ?`
	args := []any{p.Title, p.Content, q.d.time(at)}
	if q.d.Index != nil {
		// L'indice riguarda titolo e testo insieme: serve anche il campo che
		// non cambia.
		n, err := q.GetNote(ctx, userID, id)
		if err != nil {
			return err
		}
		if p.Title != nil {
			n.Title = *p.Title
		}
		if p.Content != nil {
			n.Content = *p.Content
		}
		set += `, search = ` + q.d.indexMark()
		args = append(args, q.d.Index(n.Title, n.Content))
	}
	return q.execOne(ctx, `UPDATE notes SET `+set+` WHERE id = ? AND user_id = ? AND deleted_at IS NULL`, append(args, id, userID)...)
}

func (q queries) DeleteNote(ctx context.Context, userID, id string, at time.Time) error {
	return q.execOne(ctx,
		`UPDATE notes SET deleted_at = ? WHERE id = ? AND user_id = ? AND deleted_at IS NULL`, q.d.time(at), id, userID)
}

func (q queries) ListNotes(ctx context.Context, userID string, f store.ListFilter) ([]store.NoteSummary, int, error) {
	where := `user_id = ? AND deleted_at IS NULL`
	args := []any{userID}
	if f.From != nil {
		where += ` AND created_at >= ?`
		args = append(args, q.d.time(*f.From))
	}
	if f.To != nil {
		where += ` AND created_at < ?`
		args = append(args, q.d.time(*f.To))
	}
	var total int
	if err := q.c.QueryRowContext(ctx, `SELECT count(*) FROM notes WHERE `+where, args...).Scan(&total); err != nil {
		return nil, 0, err
	}
	args = append([]any{excerptChars}, append(args, f.Limit, f.Offset)...)
	rows, err := q.c.QueryContext(ctx,
		`SELECT id, title, substr(content, 1, ?), created_at, updated_at, deleted_at FROM notes
		 WHERE `+where+` ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`, args...)
	list, err := collect(rows, err, scanSummary)
	return list, total, err
}

func (q queries) SearchNotes(ctx context.Context, userID string, sq store.SearchQuery) ([]store.NoteSummary, error) {
	if len(sq.Terms) == 0 {
		return nil, nil
	}
	query, args := q.d.Search(userID, sq)
	rows, err := q.c.QueryContext(ctx, query, args...)
	list, err := collect(rows, err, scanSummary)
	if q.d.Index != nil {
		// Questi database restituiscono il testo intero.
		words := Words(strings.Join(sq.Terms, " "))
		for i := range list {
			list[i].Excerpt = Snippet(list[i].Excerpt, words)
		}
	}
	return list, err
}

func scanSummary(row scanner) (store.NoteSummary, error) {
	var n store.NoteSummary
	err := row.Scan(&n.ID, &n.Title, &n.Excerpt, timeVal{&n.CreatedAt}, timeVal{&n.UpdatedAt}, timePtr{&n.DeletedAt})
	return n, err
}

// Registro delle operazioni

const auditColumns = `id, user_id, actor_id, action, target_id, client, created_at`

func (q queries) AppendAudit(ctx context.Context, e store.AuditEntry) error {
	_, err := q.c.ExecContext(ctx,
		`INSERT INTO audit_log (`+auditColumns+`) VALUES (?,?,?,?,?,?,?)`,
		e.ID, e.UserID, e.ActorID, e.Action, e.TargetID, e.Client, q.d.time(e.CreatedAt))
	return q.d.translate(err)
}

func (q queries) ListAudit(ctx context.Context, userID string, limit, offset int) ([]store.AuditEntry, error) {
	rows, err := q.c.QueryContext(ctx, `SELECT `+auditColumns+` FROM audit_log
		 WHERE ? = '' OR user_id = ? ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`, userID, userID, limit, offset)
	return collect(rows, err, scanAudit)
}

func scanAudit(row scanner) (store.AuditEntry, error) {
	var e store.AuditEntry
	err := row.Scan(&e.ID, &e.UserID, &e.ActorID, &e.Action, &e.TargetID, &e.Client, timeVal{&e.CreatedAt})
	return e, err
}

// Funzioni comuni

// one legge una sola riga; se manca restituisce store.ErrNotFound.
func one[T any](q queries, row *sql.Row, scan func(scanner) (T, error)) (T, error) {
	v, err := scan(row)
	return v, q.d.translate(err)
}

// execOne esegue una modifica che deve riguardare una riga esistente.
func (q queries) execOne(ctx context.Context, query string, args ...any) error {
	res, err := q.c.ExecContext(ctx, query, args...)
	if err != nil {
		return q.d.translate(err)
	}
	n, err := res.RowsAffected()
	if err != nil {
		return err
	}
	if n == 0 {
		return store.ErrNotFound
	}
	return nil
}

func collect[T any](rows *sql.Rows, err error, scan func(scanner) (T, error)) ([]T, error) {
	var list []T
	err = each(rows, err, scan, func(v T) error {
		list = append(list, v)
		return nil
	})
	return list, err
}

func each[T any](rows *sql.Rows, err error, scan func(scanner) (T, error), fn func(T) error) error {
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
		v, err := scan(rows)
		if err != nil {
			return err
		}
		if err := fn(v); err != nil {
			return err
		}
	}
	return rows.Err()
}

// Amministrazione degli utenti

func (q queries) ListUsers(ctx context.Context) ([]store.UserInfo, error) {
	rows, err := q.c.QueryContext(ctx, `SELECT `+userColumns+`,
		(SELECT count(*) FROM notes n WHERE n.user_id = users.id AND n.deleted_at IS NULL),
		(SELECT count(*) FROM notes n WHERE n.user_id = users.id AND n.deleted_at IS NOT NULL)
		FROM users ORDER BY username`)
	return collect(rows, err, func(row scanner) (store.UserInfo, error) {
		var i store.UserInfo
		err := row.Scan(append(userFields(&i.User), &i.Notes, &i.Trashed)...)
		return i, err
	})
}

func (q queries) ApproveUser(ctx context.Context, id string, at time.Time) error {
	return q.execOne(ctx, `UPDATE users SET status = 'active', approved_at = ? WHERE id = ? AND status = 'pending'`, q.d.time(at), id)
}

func (q queries) SetUserDeleted(ctx context.Context, id string, at *time.Time) error {
	return q.execOne(ctx, `UPDATE users SET deleted_at = ? WHERE id = ?`, q.d.timePtr(at), id)
}

func (q queries) SetUserPassword(ctx context.Context, id, hash string) error {
	return q.execOne(ctx, `UPDATE users SET password_hash = ? WHERE id = ?`, hash, id)
}

func (q queries) SetUserTOTP(ctx context.Context, id, secret string, step int64, recovery []string) error {
	return q.execOne(ctx, `UPDATE users SET totp_secret = ?, totp_step = ?, recovery_codes = ? WHERE id = ?`,
		secret, step, strings.Join(recovery, " "), id)
}

func (q queries) PurgeUser(ctx context.Context, id string) error {
	return q.execOne(ctx, `DELETE FROM users WHERE id = ?`, id)
}

// Sessioni web

func (q queries) CreateSession(ctx context.Context, s store.Session) error {
	_, err := q.c.ExecContext(ctx, `INSERT INTO web_sessions (token_hash, user_id, created_at, expires_at) VALUES (?,?,?,?)`,
		s.Hash, s.UserID, q.d.time(s.CreatedAt), q.d.time(s.ExpiresAt))
	return q.d.translate(err)
}

func (q queries) SessionByHash(ctx context.Context, hash string) (store.Session, error) {
	var s store.Session
	err := q.c.QueryRowContext(ctx, `SELECT token_hash, user_id, created_at, expires_at FROM web_sessions WHERE token_hash = ?`, hash).
		Scan(&s.Hash, &s.UserID, timeVal{&s.CreatedAt}, timeVal{&s.ExpiresAt})
	return s, q.d.translate(err)
}

func (q queries) DeleteSession(ctx context.Context, hash string) error {
	_, err := q.c.ExecContext(ctx, `DELETE FROM web_sessions WHERE token_hash = ?`, hash)
	return err
}

func (q queries) DeleteUserSessions(ctx context.Context, userID string) error {
	_, err := q.c.ExecContext(ctx, `DELETE FROM web_sessions WHERE user_id = ?`, userID)
	return err
}

func (q queries) DeleteExpiredSessions(ctx context.Context, now time.Time) error {
	_, err := q.c.ExecContext(ctx, `DELETE FROM web_sessions WHERE expires_at <= ?`, q.d.time(now))
	return err
}

// Impostazioni

func (q queries) Setting(ctx context.Context, name string) (string, error) {
	var v string
	err := q.c.QueryRowContext(ctx, `SELECT value FROM settings WHERE name = ?`, name).Scan(&v)
	return v, q.d.translate(err)
}

func (q queries) SetSetting(ctx context.Context, name, value string) error {
	_, err := q.c.ExecContext(ctx, `INSERT INTO settings (name, value) VALUES (?, ?)
		`+q.d.Upsert, name, value)
	return err
}

// Cestino e versioni delle note

func (q queries) CountNotes(ctx context.Context, userID string) (int, error) {
	var n int
	err := q.c.QueryRowContext(ctx, `SELECT count(*) FROM notes WHERE user_id = ?`, userID).Scan(&n)
	return n, err
}

func (q queries) ListTrash(ctx context.Context, userID string, limit, offset int) ([]store.NoteSummary, int, error) {
	var total int
	if err := q.c.QueryRowContext(ctx, `SELECT count(*) FROM notes WHERE user_id = ? AND deleted_at IS NOT NULL`, userID).Scan(&total); err != nil {
		return nil, 0, err
	}
	rows, err := q.c.QueryContext(ctx,
		`SELECT id, title, substr(content, 1, ?), created_at, updated_at, deleted_at FROM notes
		 WHERE user_id = ? AND deleted_at IS NOT NULL ORDER BY deleted_at DESC, id DESC LIMIT ? OFFSET ?`,
		excerptChars, userID, limit, offset)
	list, err := collect(rows, err, scanSummary)
	return list, total, err
}

func (q queries) RestoreNote(ctx context.Context, userID, id string) error {
	return q.execOne(ctx, `UPDATE notes SET deleted_at = NULL WHERE id = ? AND user_id = ? AND deleted_at IS NOT NULL`, id, userID)
}

func (q queries) PurgeNote(ctx context.Context, userID, id string) error {
	return q.execOne(ctx, `DELETE FROM notes WHERE id = ? AND user_id = ? AND deleted_at IS NOT NULL`, id, userID)
}

func (q queries) EmptyTrash(ctx context.Context, userID string) (int, error) {
	res, err := q.c.ExecContext(ctx, `DELETE FROM notes WHERE user_id = ? AND deleted_at IS NOT NULL`, userID)
	if err != nil {
		return 0, err
	}
	n, err := res.RowsAffected()
	return int(n), err
}

func (q queries) CreateRevision(ctx context.Context, r store.Revision) error {
	_, err := q.c.ExecContext(ctx, `INSERT INTO note_revisions (id, note_id, title, content, written_at) VALUES (?,?,?,?,?)`,
		r.ID, r.NoteID, r.Title, r.Content, q.d.time(r.WrittenAt))
	return q.d.translate(err)
}

func (q queries) TrimRevisions(ctx context.Context, noteID string, keep int) error {
	_, err := q.c.ExecContext(ctx, `DELETE FROM note_revisions WHERE note_id = ? AND id NOT IN
		(SELECT id FROM (SELECT id FROM note_revisions WHERE note_id = ? ORDER BY id DESC LIMIT ?) AS recent)`, noteID, noteID, keep)
	return err
}

const revisionSelect = `SELECT r.id, r.note_id, r.title, r.content, r.written_at FROM note_revisions r `

func (q queries) ListRevisions(ctx context.Context, userID, noteID string) ([]store.Revision, error) {
	rows, err := q.c.QueryContext(ctx, revisionSelect+`JOIN notes n ON n.id = r.note_id
		WHERE r.note_id = ? AND n.user_id = ? AND n.deleted_at IS NULL ORDER BY r.id DESC`, noteID, userID)
	return collect(rows, err, scanRevision)
}

func (q queries) GetRevision(ctx context.Context, userID, noteID, id string) (store.Revision, error) {
	r, err := scanRevision(q.c.QueryRowContext(ctx, revisionSelect+`JOIN notes n ON n.id = r.note_id
		WHERE r.id = ? AND r.note_id = ? AND n.user_id = ? AND n.deleted_at IS NULL`, id, noteID, userID))
	return r, q.d.translate(err)
}

func scanRevision(row scanner) (store.Revision, error) {
	var r store.Revision
	err := row.Scan(&r.ID, &r.NoteID, &r.Title, &r.Content, timeVal{&r.WrittenAt})
	return r, err
}

// Lettura completa per l'esportazione

func (q queries) EachNote(ctx context.Context, fn func(store.Note) error) error {
	rows, err := q.c.QueryContext(ctx, `SELECT `+noteColumns+` FROM notes ORDER BY id`)
	return each(rows, err, scanNote, fn)
}

func (q queries) EachRevision(ctx context.Context, fn func(store.Revision) error) error {
	rows, err := q.c.QueryContext(ctx, revisionSelect+`ORDER BY r.id`)
	return each(rows, err, scanRevision, fn)
}

func (q queries) EachAudit(ctx context.Context, fn func(store.AuditEntry) error) error {
	rows, err := q.c.QueryContext(ctx, `SELECT `+auditColumns+` FROM audit_log ORDER BY created_at, id`)
	return each(rows, err, scanAudit, fn)
}
