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
	"log/slog"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/LucaMaroglio/ScribIdea/internal/httpx"
	"github.com/LucaMaroglio/ScribIdea/internal/input"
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

	// Client indicati nel registro per le operazioni non eseguite via MCP.
	ClientCLI = "cli"
	ClientWeb = "web"
)

// ErrUnauthorized copre ogni token non valido, senza distinguere il motivo.
var ErrUnauthorized = errors.New("unauthorized")

var usernameRE = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,62}$`)

// Actor è chi esegue un'operazione, per il registro. ID è vuoto per i comandi
// da terminale e per chi si registra.
type Actor struct {
	ID     string
	Client string
}

// CLI indica un comando da terminale.
var CLI = Actor{Client: ClientCLI}

// Principal è l'identità ricavata da un token valido.
type Principal struct {
	UserID  string
	TokenID string
	Client  string // nome del token
	Scopes  []string
}

func (p Principal) Can(scope string) bool { return slices.Contains(p.Scopes, scope) }

type Service struct {
	store store.Store
	log   *slog.Logger
	now   func() time.Time
	// defaultMode vale finché l'amministratore non sceglie una modalità.
	defaultMode string

	mu      sync.Mutex
	pending map[string]pendingLogin // per hash
	codes   *httpx.Limiter          // tentativi di codice, per utente
}

func New(s store.Store, log *slog.Logger, registrationMode string) *Service {
	return &Service{store: s, log: log, now: store.Now, defaultMode: registrationMode,
		pending: map[string]pendingLogin{}, codes: httpx.NewLimiter(10, 30*time.Minute)}
}

type NewUser struct {
	Username, DisplayName, Email string
	Password                     string // facoltativa: senza, niente accesso web
	Admin                        bool
}

// AddUser crea un utente già attivo, come previsto per quelli creati
// direttamente dall'amministratore.
func (s *Service) AddUser(ctx context.Context, by Actor, in NewUser) (store.User, error) {
	return s.createUser(ctx, by, in, false)
}

func (s *Service) createUser(ctx context.Context, by Actor, in NewUser, pending bool) (store.User, error) {
	now := s.now()
	u := store.User{
		ID: store.NewID(), Username: strings.ToLower(strings.TrimSpace(in.Username)),
		DisplayName: strings.TrimSpace(in.DisplayName), Email: strings.TrimSpace(in.Email),
		Role: store.RoleUser, Status: store.StatusActive, CreatedAt: now, ApprovedAt: &now,
	}
	if in.Admin {
		u.Role = store.RoleAdmin
	}
	if pending {
		u.Status, u.ApprovedAt = store.StatusPending, nil
	}
	if !usernameRE.MatchString(u.Username) {
		return store.User{}, input.Errorf("invalid username %q: use letters, digits, '.', '_' and '-' (at most 63)", in.Username)
	}
	for _, v := range []string{u.DisplayName, u.Email} {
		if len(v) > 200 || !utf8.ValidString(v) || strings.ContainsFunc(v, unicode.IsControl) {
			return store.User{}, input.Errorf("name or email not valid")
		}
	}
	if in.Password != "" {
		if err := checkPassword(in.Password); err != nil {
			return store.User{}, err
		}
		u.PasswordHash = hashPassword(in.Password)
	}
	err := s.store.InTx(ctx, func(q store.Queries) error {
		if err := q.CreateUser(ctx, u); err != nil {
			return err
		}
		actor := by
		if actor == (Actor{Client: ClientWeb}) { // si è registrato da solo
			actor.ID = u.ID
		}
		return s.audit(ctx, q, actor, u.ID, "user.create", u.Username)
	})
	if errors.Is(err, store.ErrConflict) {
		return store.User{}, input.Errorf("user %q already exists", u.Username)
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
func (s *Service) CreateToken(ctx context.Context, by Actor, in NewToken) (string, store.Token, error) {
	u, err := s.user(ctx, in.Username)
	if err != nil {
		return "", store.Token{}, err
	}
	if !u.Active() {
		return "", store.Token{}, input.Errorf("user %q is not active", u.Username)
	}
	name := strings.TrimSpace(in.Name)
	if name == "" || utf8.RuneCountInString(name) > 100 {
		return "", store.Token{}, input.Errorf("the token name must have between 1 and 100 characters")
	}
	if in.TTL < 0 {
		return "", store.Token{}, input.Errorf("the token duration must be positive")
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
		return s.audit(ctx, q, by, u.ID, "token.create", t.Name)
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

// RevokeToken revoca un token. Se owner non è vuoto, il token deve essere suo.
func (s *Service) RevokeToken(ctx context.Context, by Actor, owner, id string) error {
	err := s.store.InTx(ctx, func(q store.Queries) error {
		t, err := q.TokenByID(ctx, id)
		if err != nil {
			return err
		}
		if owner != "" && t.UserID != owner {
			return store.ErrNotFound
		}
		if err := q.RevokeToken(ctx, id); err != nil {
			return err
		}
		return s.audit(ctx, q, by, t.UserID, "token.revoke", t.Name)
	})
	if errors.Is(err, store.ErrNotFound) {
		return input.Errorf("token %q not found", id)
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
	if !u.Active() {
		return Principal{}, ErrUnauthorized
	}
	if t.LastUsedAt == nil || now.Sub(*t.LastUsedAt) >= touchInterval {
		// Un errore qui non deve impedire l'accesso.
		if err := s.store.TouchToken(ctx, t.ID, now); err != nil {
			s.log.Warn("cannot update token usage", "token", t.ID, "error", err)
		}
	}
	return Principal{UserID: u.ID, TokenID: t.ID, Client: t.Name, Scopes: t.Scopes}, nil
}

func (s *Service) user(ctx context.Context, username string) (store.User, error) {
	u, err := s.store.UserByUsername(ctx, strings.ToLower(username))
	if errors.Is(err, store.ErrNotFound) {
		return u, input.Errorf("user %q not found", username)
	}
	return u, err
}

func (s *Service) audit(ctx context.Context, q store.Queries, by Actor, userID, action, target string) error {
	return q.AppendAudit(ctx, store.AuditEntry{
		ID: store.NewID(), UserID: userID, ActorID: by.ID, Action: action, TargetID: target, Client: by.Client, CreatedAt: s.now(),
	})
}

// hash usa SHA-256 senza sale: il token ha 256 bit casuali, quindi un hash
// lento come Argon2 non aggiungerebbe sicurezza.
func hash(secret string) string {
	sum := sha256.Sum256([]byte(secret))
	return hex.EncodeToString(sum[:])
}
