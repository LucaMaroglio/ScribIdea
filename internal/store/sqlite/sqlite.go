// SPDX-FileCopyrightText: 2026 Luca Maroglio
// SPDX-License-Identifier: GPL-3.0-only

// Package sqlite implementa store.Store su SQLite.
package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/pressly/goose/v3"
	driver "modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/LucaMaroglio/ScribIdea/internal/store"
	"github.com/LucaMaroglio/ScribIdea/migrations"
)

// Date in UTC a lunghezza fissa: l'ordine alfabetico è quello cronologico.
const timeFormat = "2006-01-02T15:04:05.000Z"

// Lunghezza, in caratteri, del testo letto per gli estratti degli elenchi.
const excerptChars = 240

type Store struct {
	queries
	db *sql.DB
}

var _ store.Store = (*Store)(nil)

// Open apre il database, creando file e cartella se mancano. Il file è
// leggibile solo dal proprietario.
func Open(path string) (*Store, error) {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return nil, err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	f.Close()

	params := url.Values{
		"_pragma": {"busy_timeout(5000)", "journal_mode(WAL)", "foreign_keys(1)", "synchronous(NORMAL)"},
		// Le transazioni prendono subito il blocco in scrittura: evita errori
		// SQLITE_BUSY quando il servizio e la CLI scrivono insieme.
		"_txlock": {"immediate"},
	}
	dsn := url.URL{Scheme: "file", Path: path, RawQuery: params.Encode()}
	db, err := sql.Open("sqlite", dsn.String())
	if err != nil {
		return nil, err
	}
	if err := db.Ping(); err != nil {
		db.Close()
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	return &Store{queries: queries{db}, db: db}, nil
}

func (s *Store) Close() error { return s.db.Close() }

func (s *Store) Migrate(ctx context.Context) error {
	files, err := fs.Sub(migrations.FS, "sqlite")
	if err != nil {
		return err
	}
	p, err := goose.NewProvider(goose.DialectSQLite3, s.db, files)
	if err != nil {
		return err
	}
	_, err = p.Up(ctx)
	return err
}

func (s *Store) InTx(ctx context.Context, fn func(store.Queries) error) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if err := fn(queries{tx}); err != nil {
		return err
	}
	return tx.Commit()
}

// conn è la parte comune a *sql.DB e *sql.Tx.
type conn interface {
	ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error)
	QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error)
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

type queries struct{ c conn }

type scanner interface{ Scan(dest ...any) error }

// Utenti

const userColumns = `id, username, display_name, email, role, status, password_hash, created_at, approved_at, deleted_at`

func (q queries) CreateUser(ctx context.Context, u store.User) error {
	_, err := q.c.ExecContext(ctx, `INSERT INTO users (`+userColumns+`) VALUES (?,?,?,?,?,?,?,?,?,?)`,
		u.ID, u.Username, u.DisplayName, u.Email, u.Role, u.Status, u.PasswordHash, format(u.CreatedAt), formatPtr(u.ApprovedAt), formatPtr(u.DeletedAt))
	return translate(err)
}

func (q queries) UserByID(ctx context.Context, id string) (store.User, error) {
	return scanUser(q.c.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users WHERE id = ?`, id))
}

func (q queries) UserByUsername(ctx context.Context, username string) (store.User, error) {
	return scanUser(q.c.QueryRowContext(ctx, `SELECT `+userColumns+` FROM users WHERE username = ?`, username))
}

func scanUser(row scanner) (store.User, error) {
	var u store.User
	err := row.Scan(userFields(&u)...)
	return u, translate(err)
}

// userFields elenca le destinazioni nell'ordine di userColumns.
func userFields(u *store.User) []any {
	return []any{&u.ID, &u.Username, &u.DisplayName, &u.Email, &u.Role, &u.Status, &u.PasswordHash,
		timeVal{&u.CreatedAt}, timePtr{&u.ApprovedAt}, timePtr{&u.DeletedAt}}
}

func (q queries) SetUserStatus(ctx context.Context, id string, status store.Status) error {
	return q.execOne(ctx, `UPDATE users SET status = ? WHERE id = ?`, status, id)
}

// Token

const tokenColumns = `id, user_id, name, token_hash, scopes, created_at, expires_at, last_used_at, revoked`

func (q queries) CreateToken(ctx context.Context, t store.Token) error {
	_, err := q.c.ExecContext(ctx, `INSERT INTO api_tokens (`+tokenColumns+`) VALUES (?,?,?,?,?,?,?,?,?)`,
		t.ID, t.UserID, t.Name, t.Hash, strings.Join(t.Scopes, " "), format(t.CreatedAt),
		formatPtr(t.ExpiresAt), formatPtr(t.LastUsedAt), t.Revoked)
	return translate(err)
}

func (q queries) TokenByID(ctx context.Context, id string) (store.Token, error) {
	return scanToken(q.c.QueryRowContext(ctx, `SELECT `+tokenColumns+` FROM api_tokens WHERE id = ?`, id))
}

func (q queries) TokenByHash(ctx context.Context, hash string) (store.Token, error) {
	return scanToken(q.c.QueryRowContext(ctx, `SELECT `+tokenColumns+` FROM api_tokens WHERE token_hash = ?`, hash))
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
	return t, translate(err)
}

func (q queries) RevokeToken(ctx context.Context, id string) error {
	return q.execOne(ctx, `UPDATE api_tokens SET revoked = 1 WHERE id = ?`, id)
}

func (q queries) TouchToken(ctx context.Context, id string, at time.Time) error {
	return q.execOne(ctx, `UPDATE api_tokens SET last_used_at = ? WHERE id = ?`, format(at), id)
}

// Note

const noteColumns = `id, user_id, title, content, source, created_at, updated_at, deleted_at`

func (q queries) CreateNote(ctx context.Context, n store.Note) error {
	_, err := q.c.ExecContext(ctx,
		`INSERT INTO notes (`+noteColumns+`) VALUES (?,?,?,?,?,?,?,?)`,
		n.ID, n.UserID, n.Title, n.Content, n.Source, format(n.CreatedAt), format(n.UpdatedAt), formatPtr(n.DeletedAt))
	return translate(err)
}

func (q queries) GetNote(ctx context.Context, userID, id string) (store.Note, error) {
	n, err := scanNote(q.c.QueryRowContext(ctx,
		`SELECT `+noteColumns+` FROM notes WHERE id = ? AND user_id = ? AND deleted_at IS NULL`, id, userID))
	return n, translate(err)
}

func scanNote(row scanner) (store.Note, error) {
	var n store.Note
	err := row.Scan(&n.ID, &n.UserID, &n.Title, &n.Content, &n.Source,
		timeVal{&n.CreatedAt}, timeVal{&n.UpdatedAt}, timePtr{&n.DeletedAt})
	return n, err
}

func (q queries) UpdateNote(ctx context.Context, userID, id string, p store.NotePatch, at time.Time) error {
	return q.execOne(ctx,
		`UPDATE notes SET title = COALESCE(?, title), content = COALESCE(?, content), updated_at = ?
		 WHERE id = ? AND user_id = ? AND deleted_at IS NULL`, p.Title, p.Content, format(at), id, userID)
}

func (q queries) DeleteNote(ctx context.Context, userID, id string, at time.Time) error {
	return q.execOne(ctx,
		`UPDATE notes SET deleted_at = ? WHERE id = ? AND user_id = ? AND deleted_at IS NULL`, format(at), id, userID)
}

func (q queries) ListNotes(ctx context.Context, userID string, f store.ListFilter) ([]store.NoteSummary, int, error) {
	where := `user_id = ? AND deleted_at IS NULL`
	args := []any{userID}
	if f.From != nil {
		where += ` AND created_at >= ?`
		args = append(args, format(*f.From))
	}
	if f.To != nil {
		where += ` AND created_at < ?`
		args = append(args, format(*f.To))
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
	match := matchExpr(sq)
	if match == "" {
		return nil, nil
	}
	// Una parola nel titolo pesa cinque volte una parola nel testo.
	rows, err := q.c.QueryContext(ctx,
		`SELECT n.id, n.title, snippet(notes_fts, 1, '', '', '…', 32), n.created_at, n.updated_at, n.deleted_at
		 FROM notes_fts JOIN notes n ON n.seq = notes_fts.rowid
		 WHERE notes_fts MATCH ? AND n.user_id = ? AND n.deleted_at IS NULL
		 ORDER BY bm25(notes_fts, 5.0, 1.0), n.updated_at DESC, n.id DESC LIMIT ?`, match, userID, sq.Limit)
	return collect(rows, err, scanSummary)
}

// matchExpr costruisce l'espressione FTS5. Ogni parola è tra virgolette, così
// gli operatori scritti dall'utente (AND, NEAR, *, ...) restano testo.
func matchExpr(sq store.SearchQuery) string {
	var parts []string
	for _, t := range sq.Terms {
		p := `"` + strings.ReplaceAll(t, `"`, `""`) + `"`
		if utf8.RuneCountInString(t) >= 3 {
			p += `*`
		}
		parts = append(parts, p)
	}
	if sq.Any {
		return strings.Join(parts, " OR ")
	}
	return strings.Join(parts, " AND ")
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
		e.ID, e.UserID, e.ActorID, e.Action, e.TargetID, e.Client, format(e.CreatedAt))
	return translate(err)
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

// execOne esegue una modifica che deve riguardare una riga esistente.
func (q queries) execOne(ctx context.Context, query string, args ...any) error {
	res, err := q.c.ExecContext(ctx, query, args...)
	if err != nil {
		return translate(err)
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

func translate(err error) error {
	if errors.Is(err, sql.ErrNoRows) {
		return store.ErrNotFound
	}
	var e *driver.Error
	if errors.As(err, &e) && (e.Code() == sqlite3.SQLITE_CONSTRAINT_UNIQUE || e.Code() == sqlite3.SQLITE_CONSTRAINT_PRIMARYKEY) {
		return store.ErrConflict
	}
	return err
}

func format(t time.Time) string { return t.UTC().Format(timeFormat) }

func formatPtr(t *time.Time) any {
	if t == nil {
		return nil
	}
	return format(*t)
}

type timeVal struct{ t *time.Time }

func (v timeVal) Scan(src any) error {
	s, ok := src.(string)
	if !ok {
		return fmt.Errorf("unexpected time value %T", src)
	}
	t, err := time.Parse(timeFormat, s)
	*v.t = t
	return err
}

type timePtr struct{ t **time.Time }

func (v timePtr) Scan(src any) error {
	if src == nil {
		*v.t = nil
		return nil
	}
	var t time.Time
	if err := (timeVal{&t}).Scan(src); err != nil {
		return err
	}
	*v.t = &t
	return nil
}
