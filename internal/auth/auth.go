// SPDX-FileCopyrightText: 2026 Luca Maroglio
// SPDX-License-Identifier: GPL-3.0-only

// Package auth gestisce utenti, token personali e riconoscimento del client.
package auth

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/LucaMaroglio/ScribIdea/internal/store"
)

const (
	ScopeRead  = "notes:read"
	ScopeWrite = "notes:write"

	// tokenPrefix rende riconoscibile un token finito per errore in un file.
	tokenPrefix = "scribidea_"
	tokenBytes  = 32

	// last_used_at si aggiorna al massimo una volta in questo intervallo, per
	// non scrivere sul database a ogni chiamata.
	touchInterval = time.Minute

	// ClientCLI identifica nel registro le operazioni da terminale.
	ClientCLI = "cli"
)

// ErrUnauthorized copre ogni token non valido, senza distinguere il motivo.
var ErrUnauthorized = errors.New("unauthorized")

var usernameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,62}$`)

// Principal è l'identità ricavata da un token valido.
type Principal struct {
	UserID string
	Client string // nome del token
	Scopes []string
}

func (p Principal) Can(scope string) bool { return slices.Contains(p.Scopes, scope) }

type Service struct {
	store store.Store
	log   *slog.Logger
	now   func() time.Time
}

func New(s store.Store, log *slog.Logger) *Service {
	return &Service{store: s, log: log, now: store.Now}
}

type NewUser struct {
	Username, DisplayName, Email string
	Admin                        bool
}

// AddUser crea un utente già attivo, come previsto per quelli creati
// direttamente dall'amministratore.
func (s *Service) AddUser(ctx context.Context, in NewUser) (store.User, error) {
	now := s.now()
	u := store.User{
		ID: store.NewID(), Username: strings.ToLower(in.Username), DisplayName: in.DisplayName, Email: in.Email,
		Role: store.RoleUser, Status: store.StatusActive, CreatedAt: now, ApprovedAt: &now,
	}
	if in.Admin {
		u.Role = store.RoleAdmin
	}
	if !usernameRE.MatchString(u.Username) {
		return store.User{}, fmt.Errorf("invalid username %q: use letters, digits, '.', '_' and '-' (at most 63)", in.Username)
	}
	err := s.store.InTx(ctx, func(q store.Queries) error {
		if err := q.CreateUser(ctx, u); err != nil {
			return err
		}
		return s.audit(ctx, q, u.ID, "user.create", u.ID)
	})
	if errors.Is(err, store.ErrConflict) {
		return store.User{}, fmt.Errorf("user %q already exists", u.Username)
	}
	return u, err
}

type NewToken struct {
	Username, Name string
	ReadOnly       bool
	TTL            time.Duration // zero: nessuna scadenza
}

// CreateToken restituisce il token in chiaro, che non è più recuperabile: il
// database ne conserva solo l'hash.
func (s *Service) CreateToken(ctx context.Context, in NewToken) (string, store.Token, error) {
	u, err := s.user(ctx, in.Username)
	if err != nil {
		return "", store.Token{}, err
	}
	if u.Status != store.StatusActive {
		return "", store.Token{}, fmt.Errorf("user %q is not active (%s)", u.Username, u.Status)
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || utf8.RuneCountInString(name) > 100 {
		return "", store.Token{}, errors.New("the token name must have between 1 and 100 characters")
	}
	if in.TTL < 0 {
		return "", store.Token{}, errors.New("the token duration must be positive")
	}
	raw := make([]byte, tokenBytes)
	rand.Read(raw) // non fallisce mai: in caso di errore termina il processo
	secret := tokenPrefix + base64.RawURLEncoding.EncodeToString(raw)

	t := store.Token{
		ID: store.NewID(), UserID: u.ID, Name: name, Hash: hash(secret),
		Scopes: []string{ScopeRead}, CreatedAt: s.now(),
	}
	if !in.ReadOnly {
		t.Scopes = append(t.Scopes, ScopeWrite)
	}
	if in.TTL > 0 {
		exp := t.CreatedAt.Add(in.TTL)
		t.ExpiresAt = &exp
	}
	err = s.store.InTx(ctx, func(q store.Queries) error {
		if err := q.CreateToken(ctx, t); err != nil {
			return err
		}
		return s.audit(ctx, q, u.ID, "token.create", t.ID)
	})
	if err != nil {
		return "", store.Token{}, err
	}
	return secret, t, nil
}

func (s *Service) ListTokens(ctx context.Context, username string) ([]store.Token, error) {
	u, err := s.user(ctx, username)
	if err != nil {
		return nil, err
	}
	return s.store.ListTokens(ctx, u.ID)
}

func (s *Service) RevokeToken(ctx context.Context, id string) error {
	err := s.store.InTx(ctx, func(q store.Queries) error {
		t, err := q.TokenByID(ctx, id)
		if err != nil {
			return err
		}
		if err := q.RevokeToken(ctx, id); err != nil {
			return err
		}
		return s.audit(ctx, q, t.UserID, "token.revoke", id)
	})
	if errors.Is(err, store.ErrNotFound) {
		return fmt.Errorf("token %q not found", id)
	}
	return err
}

// Authenticate controlla token e stato dell'utente. Va chiamata a ogni
// richiesta: revoca e blocco hanno così effetto immediato.
func (s *Service) Authenticate(ctx context.Context, secret string) (Principal, error) {
	if !strings.HasPrefix(secret, tokenPrefix) {
		return Principal{}, ErrUnauthorized
	}
	t, err := s.store.TokenByHash(ctx, hash(secret))
	if errors.Is(err, store.ErrNotFound) {
		return Principal{}, ErrUnauthorized
	}
	if err != nil {
		return Principal{}, err
	}
	now := s.now()
	if t.Revoked || (t.ExpiresAt != nil && !now.Before(*t.ExpiresAt)) {
		return Principal{}, ErrUnauthorized
	}
	u, err := s.store.UserByID(ctx, t.UserID)
	if err != nil {
		return Principal{}, err
	}
	if u.Status != store.StatusActive {
		return Principal{}, ErrUnauthorized
	}
	if t.LastUsedAt == nil || now.Sub(*t.LastUsedAt) >= touchInterval {
		// Un errore qui non deve impedire l'accesso.
		if err := s.store.TouchToken(ctx, t.ID, now); err != nil {
			s.log.Warn("cannot update token usage", "token", t.ID, "error", err)
		}
	}
	return Principal{UserID: u.ID, Client: t.Name, Scopes: t.Scopes}, nil
}

func (s *Service) user(ctx context.Context, username string) (store.User, error) {
	u, err := s.store.UserByUsername(ctx, strings.ToLower(username))
	if errors.Is(err, store.ErrNotFound) {
		return u, fmt.Errorf("user %q not found", username)
	}
	return u, err
}

func (s *Service) audit(ctx context.Context, q store.Queries, userID, action, target string) error {
	return q.AppendAudit(ctx, store.AuditEntry{
		ID: store.NewID(), UserID: userID, Action: action, TargetID: target, Client: ClientCLI, CreatedAt: s.now(),
	})
}

// hash usa SHA-256 senza sale: il token ha 256 bit casuali, quindi un hash
// lento come Argon2 non aggiungerebbe sicurezza.
func hash(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}
