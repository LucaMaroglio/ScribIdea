// SPDX-FileCopyrightText: 2026 Luca Maroglio
// SPDX-License-Identifier: GPL-3.0-only

package sqlite

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/LucaMaroglio/ScribIdea/internal/store"
)

// Backup scrive una copia coerente del database, anche con il servizio in
// funzione. Il file non deve esistere.
func (s *Store) Backup(ctx context.Context, path string) error {
	// Creato prima e vuoto, così nasce già leggibile solo dal proprietario.
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	f.Close()
	if _, err := s.db.ExecContext(ctx, `VACUUM INTO ?`, path); err != nil {
		os.Remove(path)
		return fmt.Errorf("backup: %w", err)
	}
	return nil
}

// Utenti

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
	return q.execOne(ctx, `UPDATE users SET status = 'active', approved_at = ? WHERE id = ? AND status = 'pending'`, format(at), id)
}

func (q queries) SetUserDeleted(ctx context.Context, id string, at *time.Time) error {
	return q.execOne(ctx, `UPDATE users SET deleted_at = ? WHERE id = ?`, formatPtr(at), id)
}

func (q queries) SetUserPassword(ctx context.Context, id, hash string) error {
	return q.execOne(ctx, `UPDATE users SET password_hash = ? WHERE id = ?`, hash, id)
}

func (q queries) PurgeUser(ctx context.Context, id string) error {
	return q.execOne(ctx, `DELETE FROM users WHERE id = ?`, id)
}

// Sessioni web

func (q queries) CreateSession(ctx context.Context, s store.Session) error {
	_, err := q.c.ExecContext(ctx, `INSERT INTO web_sessions (token_hash, user_id, created_at, expires_at) VALUES (?,?,?,?)`,
		s.Hash, s.UserID, format(s.CreatedAt), format(s.ExpiresAt))
	return translate(err)
}

func (q queries) SessionByHash(ctx context.Context, hash string) (store.Session, error) {
	var s store.Session
	err := q.c.QueryRowContext(ctx, `SELECT token_hash, user_id, created_at, expires_at FROM web_sessions WHERE token_hash = ?`, hash).
		Scan(&s.Hash, &s.UserID, timeVal{&s.CreatedAt}, timeVal{&s.ExpiresAt})
	return s, translate(err)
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
	_, err := q.c.ExecContext(ctx, `DELETE FROM web_sessions WHERE expires_at <= ?`, format(now))
	return err
}

// Impostazioni

func (q queries) Setting(ctx context.Context, name string) (string, error) {
	var v string
	err := q.c.QueryRowContext(ctx, `SELECT value FROM settings WHERE name = ?`, name).Scan(&v)
	return v, translate(err)
}

func (q queries) SetSetting(ctx context.Context, name, value string) error {
	_, err := q.c.ExecContext(ctx, `INSERT INTO settings (name, value) VALUES (?, ?)
		ON CONFLICT (name) DO UPDATE SET value = excluded.value`, name, value)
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
		r.ID, r.NoteID, r.Title, r.Content, format(r.WrittenAt))
	return translate(err)
}

func (q queries) TrimRevisions(ctx context.Context, noteID string, keep int) error {
	_, err := q.c.ExecContext(ctx, `DELETE FROM note_revisions WHERE note_id = ? AND id NOT IN
		(SELECT id FROM note_revisions WHERE note_id = ? ORDER BY id DESC LIMIT ?)`, noteID, noteID, keep)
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
	return r, translate(err)
}

func scanRevision(row scanner) (store.Revision, error) {
	var r store.Revision
	err := row.Scan(&r.ID, &r.NoteID, &r.Title, &r.Content, timeVal{&r.WrittenAt})
	return r, err
}

// Lettura completa per l'esportazione

func (q queries) EachNote(ctx context.Context, fn func(store.Note) error) error {
	rows, err := q.c.QueryContext(ctx, `SELECT `+noteColumns+` FROM notes ORDER BY seq`)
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
