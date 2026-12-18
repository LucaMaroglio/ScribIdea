// SPDX-FileCopyrightText: 2026 Luca Maroglio
// SPDX-License-Identifier: GPL-3.0-only

// Package store definisce i dati di ScribIdea e l'interfaccia verso il
// database. Nessun tipo di questo package dipende da un database specifico.
package store

import (
	"context"
	"errors"
	"time"
)

var (
	ErrNotFound = errors.New("not found")
	ErrConflict = errors.New("already exists")
)

type Role string

const (
	RoleAdmin Role = "admin"
	RoleUser  Role = "user"
)

type Status string

const (
	StatusPending Status = "pending"
	StatusActive  Status = "active"
	StatusBlocked Status = "blocked"
)

type User struct {
	ID           string
	Username     string
	DisplayName  string
	Email        string
	Role         Role
	Status       Status
	PasswordHash string // vuoto finché non esiste l'interfaccia web
	CreatedAt    time.Time
	ApprovedAt   *time.Time
	DeletedAt    *time.Time // cancellazione logica

	// Verifica in due passaggi; TOTPSecret vuoto: non attiva. TOTPStep è
	// l'ultimo intervallo usato, RecoveryCodes gli hash dei codici rimasti.
	TOTPSecret    string
	TOTPStep      int64
	RecoveryCodes []string
}

// TOTP indica se l'accesso web richiede anche il codice.
func (u User) TOTP() bool { return u.TOTPSecret != "" }

// Active indica se l'utente può usare il servizio.
func (u User) Active() bool { return u.Status == StatusActive && u.DeletedAt == nil }

// UserInfo aggiunge il numero di note, anche quelle nel cestino.
type UserInfo struct {
	User
	Notes, Trashed int
}

// Session è un accesso all'interfaccia web; si conserva solo l'hash.
type Session struct {
	Hash      string
	UserID    string
	CreatedAt time.Time
	ExpiresAt time.Time
}

type Token struct {
	ID         string
	UserID     string
	Name       string
	Hash       string
	Scopes     []string
	CreatedAt  time.Time
	ExpiresAt  *time.Time
	LastUsedAt *time.Time
	Revoked    bool
}

type Note struct {
	ID        string
	UserID    string
	Title     string
	Content   string
	Source    string
	CreatedAt time.Time
	UpdatedAt time.Time
	DeletedAt *time.Time
}

// Revision è una versione precedente di una nota.
type Revision struct {
	ID        string
	NoteID    string
	Title     string
	Content   string
	WrittenAt time.Time
}

// NoteSummary è una nota senza il testo completo.
type NoteSummary struct {
	ID        string
	Title     string
	Excerpt   string
	CreatedAt time.Time
	UpdatedAt time.Time
	DeletedAt *time.Time
}

// NotePatch contiene i campi da modificare; nil lascia il valore attuale.
type NotePatch struct {
	Title   *string
	Content *string
}

// ListFilter seleziona le note per data di creazione: From incluso, To escluso.
type ListFilter struct {
	From, To      *time.Time
	Limit, Offset int
}

// SearchQuery contiene parole già separate. Il confronto ignora maiuscole e
// accenti; le parole di almeno tre lettere valgono anche come prefisso.
type SearchQuery struct {
	Terms []string
	Any   bool // true: basta una parola; false: servono tutte
	Limit int
}

type AuditEntry struct {
	ID        string
	UserID    string // utente interessato dall'operazione
	ActorID   string // chi l'ha eseguita; vuoto per i comandi da terminale
	Action    string
	TargetID  string
	Client    string
	CreatedAt time.Time
}

// Queries raccoglie le operazioni sui dati. I metodi sulle note richiedono
// sempre l'utente: una nota altrui si comporta come una nota inesistente.
type Queries interface {
	CreateUser(ctx context.Context, u User) error
	UserByID(ctx context.Context, id string) (User, error)
	UserByUsername(ctx context.Context, username string) (User, error)
	ListUsers(ctx context.Context) ([]UserInfo, error)
	SetUserStatus(ctx context.Context, id string, status Status) error
	SetUserRole(ctx context.Context, id string, role Role) error
	// ApproveUser attiva un utente in attesa.
	ApproveUser(ctx context.Context, id string, at time.Time) error
	SetUserDeleted(ctx context.Context, id string, at *time.Time) error
	SetUserPassword(ctx context.Context, id, hash string) error
	SetUserTOTP(ctx context.Context, id, secret string, step int64, recovery []string) error
	// PurgeUser elimina definitivamente l'utente con note, token e sessioni.
	PurgeUser(ctx context.Context, id string) error

	CreateSession(ctx context.Context, s Session) error
	SessionByHash(ctx context.Context, hash string) (Session, error)
	DeleteSession(ctx context.Context, hash string) error
	DeleteUserSessions(ctx context.Context, userID string) error
	DeleteExpiredSessions(ctx context.Context, now time.Time) error

	Setting(ctx context.Context, name string) (string, error)
	SetSetting(ctx context.Context, name, value string) error

	CreateToken(ctx context.Context, t Token) error
	TokenByID(ctx context.Context, id string) (Token, error)
	TokenByHash(ctx context.Context, hash string) (Token, error)
	ListTokens(ctx context.Context, userID string) ([]Token, error)
	RevokeToken(ctx context.Context, id string) error
	TouchToken(ctx context.Context, id string, at time.Time) error

	CreateNote(ctx context.Context, n Note) error
	GetNote(ctx context.Context, userID, id string) (Note, error)
	UpdateNote(ctx context.Context, userID, id string, p NotePatch, at time.Time) error
	DeleteNote(ctx context.Context, userID, id string, at time.Time) error
	ListNotes(ctx context.Context, userID string, f ListFilter) (notes []NoteSummary, total int, err error)
	SearchNotes(ctx context.Context, userID string, q SearchQuery) ([]NoteSummary, error)

	// CountNotes conta tutte le note dell'utente, cestino compreso.
	CountNotes(ctx context.Context, userID string) (int, error)

	// RestoreNote, PurgeNote ed EmptyTrash agiscono solo sulle note nel cestino.
	ListTrash(ctx context.Context, userID string, limit, offset int) (notes []NoteSummary, total int, err error)
	RestoreNote(ctx context.Context, userID, id string) error
	PurgeNote(ctx context.Context, userID, id string) error
	EmptyTrash(ctx context.Context, userID string) (int, error)

	CreateRevision(ctx context.Context, r Revision) error
	// TrimRevisions conserva solo le keep versioni più recenti.
	TrimRevisions(ctx context.Context, noteID string, keep int) error
	ListRevisions(ctx context.Context, userID, noteID string) ([]Revision, error)
	GetRevision(ctx context.Context, userID, noteID, id string) (Revision, error)

	AppendAudit(ctx context.Context, e AuditEntry) error
	// ListAudit elenca le operazioni più recenti; userID vuoto: di tutti.
	ListAudit(ctx context.Context, userID string, limit, offset int) ([]AuditEntry, error)

	// I metodi Each leggono tutti i dati, per l'esportazione. fn non deve usare
	// il database.
	EachNote(ctx context.Context, fn func(Note) error) error
	EachRevision(ctx context.Context, fn func(Revision) error) error
	EachAudit(ctx context.Context, fn func(AuditEntry) error) error
}

// Store è un database aperto.
type Store interface {
	Queries
	// Migrate porta lo schema alla versione corrente.
	Migrate(ctx context.Context) error
	// InTx esegue fn in una transazione, annullata se fn restituisce un errore.
	// Le transazioni si eseguono una alla volta: ciò che fn legge non cambia
	// per effetto di un'altra. Dentro fn si usa solo il parametro ricevuto.
	InTx(ctx context.Context, fn func(Queries) error) error
	Close() error
}

// FileBackup è offerto dai database che sanno copiarsi in un file. Per gli
// altri il backup è un'esportazione.
type FileBackup interface {
	// Backup scrive una copia completa in un file nuovo.
	Backup(ctx context.Context, path string) error
}
