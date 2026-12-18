// SPDX-FileCopyrightText: 2026 Luca Maroglio
// SPDX-License-Identifier: GPL-3.0-only

package auth

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"strings"
	"time"

	"github.com/LucaMaroglio/ScribIdea/internal/input"
	"github.com/LucaMaroglio/ScribIdea/internal/store"
)

// SessionTTL è la durata di un accesso all'interfaccia web.
const SessionTTL = 7 * 24 * time.Hour

const (
	ModeOpen     = "open"
	ModeApproval = "approval"

	settingMode = "registration.mode"
	// maxPending limita le richieste di registrazione accumulabili.
	maxPending = 200
)

// ErrLoginExpired indica che l'accesso va ripetuto dalla password.
var ErrLoginExpired = errPending

// SignIn è l'esito di Login: una sessione oppure, con la verifica in due
// passaggi, un accesso da completare con LoginCode.
type SignIn struct{ Session, Pending string }

// Login verifica le credenziali e apre una sessione. Anche un utente in attesa
// può entrare, ma solo per vedere lo stato della propria richiesta.
func (s *Service) Login(ctx context.Context, username, password string) (SignIn, error) {
	u, err := s.store.UserByUsername(ctx, strings.ToLower(strings.TrimSpace(username)))
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		return SignIn{}, err
	}
	if !verifyPassword(u.PasswordHash, password) || !mayEnter(u) {
		return SignIn{}, input.Errorf("wrong username or password")
	}
	if u.TOTP() {
		return SignIn{Pending: s.newPending(u)}, nil
	}
	var session string
	err = s.store.InTx(ctx, func(q store.Queries) error {
		session, err = s.newSession(ctx, q, u.ID, "session.login")
		return err
	})
	return SignIn{Session: session}, err
}

// newSession apre una sessione; action vuota: nessuna voce nel registro.
func (s *Service) newSession(ctx context.Context, q store.Queries, userID, action string) (string, error) {
	raw := make([]byte, tokenBytes)
	rand.Read(raw)
	secret := base64.RawURLEncoding.EncodeToString(raw)
	now := s.now()
	if err := q.DeleteExpiredSessions(ctx, now); err != nil {
		return "", err
	}
	if err := q.CreateSession(ctx, store.Session{Hash: hash(secret), UserID: userID, CreatedAt: now, ExpiresAt: now.Add(SessionTTL)}); err != nil {
		return "", err
	}
	if action == "" {
		return secret, nil
	}
	return secret, s.audit(ctx, q, Actor{userID, ClientWeb}, userID, action, "")
}

func mayEnter(u store.User) bool { return u.DeletedAt == nil && u.Status != store.StatusBlocked }

// SessionUser restituisce l'utente della sessione, con lo stato attuale: un
// blocco ha effetto dalla richiesta successiva.
func (s *Service) SessionUser(ctx context.Context, secret string) (store.User, error) {
	sess, err := s.store.SessionByHash(ctx, hash(secret))
	if errors.Is(err, store.ErrNotFound) || (err == nil && !s.now().Before(sess.ExpiresAt)) {
		return store.User{}, ErrUnauthorized
	}
	if err != nil {
		return store.User{}, err
	}
	u, err := s.store.UserByID(ctx, sess.UserID)
	if err != nil {
		return store.User{}, err
	}
	if !mayEnter(u) {
		return store.User{}, ErrUnauthorized
	}
	return u, nil
}

func (s *Service) Logout(ctx context.Context, secret string) error {
	return s.store.DeleteSession(ctx, hash(secret))
}

// Register crea un utente su richiesta dell'interessato, attivo oppure in
// attesa secondo la modalità in vigore.
func (s *Service) Register(ctx context.Context, in NewUser) (store.User, error) {
	if in.Password == "" {
		return store.User{}, checkPassword("")
	}
	mode, err := s.RegistrationMode(ctx)
	if err != nil {
		return store.User{}, err
	}
	if mode == ModeApproval {
		users, err := s.store.ListUsers(ctx)
		if err != nil {
			return store.User{}, err
		}
		pending := 0
		for _, u := range users {
			if u.Status == store.StatusPending {
				pending++
			}
		}
		if pending >= maxPending {
			return store.User{}, input.Errorf("too many pending requests, try again later")
		}
	}
	in.Admin = false
	return s.createUser(ctx, Actor{Client: ClientWeb}, in, mode == ModeApproval)
}

// RegistrationMode restituisce la scelta dell'amministratore o, se non ne ha
// fatta una, il valore della configurazione.
func (s *Service) RegistrationMode(ctx context.Context) (string, error) {
	mode, err := s.store.Setting(ctx, settingMode)
	if errors.Is(err, store.ErrNotFound) {
		return s.defaultMode, nil
	}
	return mode, err
}

func (s *Service) SetRegistrationMode(ctx context.Context, by Actor, mode string) error {
	if mode != ModeOpen && mode != ModeApproval {
		return input.Errorf("unknown registration mode")
	}
	return s.store.InTx(ctx, func(q store.Queries) error {
		if err := q.SetSetting(ctx, settingMode, mode); err != nil {
			return err
		}
		return s.audit(ctx, q, by, by.ID, "settings.registration", mode)
	})
}

// ChangePassword richiede la password attuale e chiude le altre sessioni.
func (s *Service) ChangePassword(ctx context.Context, u store.User, current, next string) error {
	if !verifyPassword(u.PasswordHash, current) {
		return errPassword
	}
	return s.SetPassword(ctx, Actor{u.ID, ClientWeb}, u.ID, next)
}

// SetPassword imposta la password e chiude tutte le sessioni dell'utente.
func (s *Service) SetPassword(ctx context.Context, by Actor, userID, password string) error {
	if err := checkPassword(password); err != nil {
		return err
	}
	h := hashPassword(password)
	return s.onUser(ctx, by, userID, "user.password", func(q store.Queries, _ store.User) error {
		if err := q.SetUserPassword(ctx, userID, h); err != nil {
			return err
		}
		return q.DeleteUserSessions(ctx, userID)
	})
}

// ResetPassword assegna una password casuale e la restituisce.
func (s *Service) ResetPassword(ctx context.Context, by Actor, userID string) (string, error) {
	if by.ID == userID {
		return "", errSelf
	}
	password := RandomPassword()
	return password, s.SetPassword(ctx, by, userID, password)
}

// RandomPassword genera una password provvisoria con 80 bit casuali.
func RandomPassword() string { return strings.ToLower(rand.Text()[:16]) }

// errSelf protegge l'amministratore dal rimanere escluso: chi agisce è un
// amministratore attivo, come verifica onUser, quindi ne resta sempre almeno uno.
var errSelf = input.Errorf("you cannot do this to your own account")

func (s *Service) Approve(ctx context.Context, by Actor, userID string) error {
	return s.onUser(ctx, by, userID, "user.approve", func(q store.Queries, _ store.User) error {
		return q.ApproveUser(ctx, userID, s.now())
	})
}

// Reject elimina una richiesta di registrazione ancora in attesa.
func (s *Service) Reject(ctx context.Context, by Actor, userID string) error {
	return s.onUser(ctx, by, userID, "user.reject", func(q store.Queries, u store.User) error {
		if u.Status != store.StatusPending {
			return store.ErrNotFound
		}
		return q.PurgeUser(ctx, userID)
	})
}

// SetRole assegna il ruolo. Le sessioni restano aperte: il ruolo si legge a ogni
// richiesta, quindi vale dalla successiva.
func (s *Service) SetRole(ctx context.Context, by Actor, userID string, role store.Role) error {
	if by.ID == userID {
		return errSelf
	}
	action := "user.role-user"
	switch role {
	case store.RoleAdmin:
		action = "user.role-admin"
	case store.RoleUser:
	default:
		return input.Errorf("unknown role")
	}
	return s.onUser(ctx, by, userID, action, func(q store.Queries, u store.User) error {
		if u.DeletedAt != nil || u.Status == store.StatusPending {
			return store.ErrNotFound
		}
		if u.Role == role {
			return input.Errorf("the user already has this role")
		}
		return q.SetUserRole(ctx, userID, role)
	})
}

// SetBlocked blocca o sblocca. Il blocco chiude le sessioni web; i token
// smettono di funzionare perché lo stato si controlla a ogni richiesta.
func (s *Service) SetBlocked(ctx context.Context, by Actor, userID string, blocked bool) error {
	if by.ID == userID {
		return errSelf
	}
	from, to, action := store.StatusBlocked, store.StatusActive, "user.unblock"
	if blocked {
		from, to, action = store.StatusActive, store.StatusBlocked, "user.block"
	}
	return s.onUser(ctx, by, userID, action, func(q store.Queries, u store.User) error {
		if u.Status != from {
			return store.ErrNotFound
		}
		if err := q.SetUserStatus(ctx, userID, to); err != nil {
			return err
		}
		return q.DeleteUserSessions(ctx, userID)
	})
}

// SetDeleted elimina in modo reversibile, oppure annulla l'eliminazione.
func (s *Service) SetDeleted(ctx context.Context, by Actor, userID string, deleted bool) error {
	if by.ID == userID {
		return errSelf
	}
	var at *time.Time
	action := "user.restore"
	if deleted {
		now := s.now()
		at, action = &now, "user.delete"
	}
	return s.onUser(ctx, by, userID, action, func(q store.Queries, _ store.User) error {
		if err := q.SetUserDeleted(ctx, userID, at); err != nil {
			return err
		}
		return q.DeleteUserSessions(ctx, userID)
	})
}

// Purge elimina per sempre un utente già eliminato, con tutte le sue note.
// confirm deve ripetere il nome utente.
func (s *Service) Purge(ctx context.Context, by Actor, userID, confirm string) error {
	if by.ID == userID {
		return errSelf
	}
	return s.onUser(ctx, by, userID, "user.purge", func(q store.Queries, u store.User) error {
		if u.DeletedAt == nil {
			return store.ErrNotFound
		}
		if confirm != u.Username {
			return input.Errorf("type the username to confirm")
		}
		return q.PurgeUser(ctx, userID)
	})
}

// Record aggiunge al registro un'operazione eseguita altrove.
func (s *Service) Record(ctx context.Context, by Actor, userID, action, target string) error {
	return s.audit(ctx, s.store, by, userID, action, target)
}

func (s *Service) User(ctx context.Context, id string) (store.User, error) {
	u, err := s.store.UserByID(ctx, id)
	if errors.Is(err, store.ErrNotFound) {
		err = input.Errorf("user not found")
	}
	return u, err
}

func (s *Service) Users(ctx context.Context) ([]store.UserInfo, error) { return s.store.ListUsers(ctx) }

// onUser esegue fn e scrive il registro nella stessa transazione. ErrNotFound
// indica un'operazione non possibile nello stato attuale dell'utente. Chi agisce
// su un altro utente deve essere ancora un amministratore attivo: due
// amministratori che si escludono a vicenda nello stesso momento non devono
// restare fuori entrambi.
func (s *Service) onUser(ctx context.Context, by Actor, userID, action string, fn func(store.Queries, store.User) error) error {
	err := s.store.InTx(ctx, func(q store.Queries) error {
		if by.ID != "" && by.ID != userID {
			a, err := q.UserByID(ctx, by.ID)
			if err != nil && !errors.Is(err, store.ErrNotFound) {
				return err
			}
			if err != nil || !a.Active() || a.Role != store.RoleAdmin {
				return input.Errorf("this page is for administrators")
			}
		}
		u, err := q.UserByID(ctx, userID)
		if err != nil {
			return err
		}
		if err := fn(q, u); err != nil {
			return err
		}
		return s.audit(ctx, q, by, userID, action, u.Username)
	})
	if errors.Is(err, store.ErrNotFound) {
		return input.Errorf("this user does not exist or is in a different state")
	}
	return err
}
