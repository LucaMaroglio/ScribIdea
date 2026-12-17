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
}

// NoteSummary è una nota senza il testo completo.
type NoteSummary struct {
	ID        string
	Title     string
	Excerpt   string
	CreatedAt time.Time
	UpdatedAt time.Time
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
	SetUserStatus(ctx context.Context, id string, status Status) error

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

	AppendAudit(ctx context.Context, e AuditEntry) error
	ListAudit(ctx context.Context, userID string, limit int) ([]AuditEntry, error)
}

// Store è un database aperto.
type Store interface {
	Queries
	// Migrate porta lo schema alla versione corrente.
	Migrate(ctx context.Context) error
	// InTx esegue fn in una transazione, annullata se fn restituisce un errore.
	InTx(ctx context.Context, fn func(Queries) error) error
	Close() error
}
