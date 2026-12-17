// SPDX-FileCopyrightText: 2026 Luca Maroglio
// SPDX-License-Identifier: GPL-3.0-only

package auth

import (
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha1"
	"crypto/subtle"
	"encoding/base32"
	"encoding/binary"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/LucaMaroglio/ScribIdea/internal/input"
	"github.com/LucaMaroglio/ScribIdea/internal/store"
)

// Verifica in due passaggi: codici TOTP (RFC 6238) con i parametri accettati
// da tutte le app, cioè SHA-1, 6 cifre e 30 secondi.

const (
	totpPeriod      = 30
	totpDigits      = 6
	totpSecretBytes = 20
	recoveryCodes   = 10
	recoveryChars   = 12
	// pendingTTL è il tempo per scrivere il codice dopo la password.
	pendingTTL = 5 * time.Minute
)

var (
	secretEncoding = base32.StdEncoding.WithPadding(base32.NoPadding)

	errCode     = input.Errorf("the code is wrong or has already been used")
	errCodes    = input.Errorf("too many attempts, try again in a few minutes")
	errPending  = input.Errorf("too much time has passed: sign in again")
	errPassword = input.Errorf("the current password is wrong")
	errTOTPOn   = input.Errorf("two-step verification is already on")
	errTOTPOff  = input.Errorf("two-step verification is not on")
)

// NewTOTPSecret genera la chiave da inserire nell'app.
func NewTOTPSecret() string {
	raw := make([]byte, totpSecretBytes)
	rand.Read(raw)
	return secretEncoding.EncodeToString(raw)
}

// TOTPURI è il contenuto del codice QR. L'host distingue nell'app gli account
// di servizi diversi.
func TOTPURI(secret, username, host string) string {
	v := url.Values{"secret": {secret}, "issuer": {"ScribIdea"}}
	return "otpauth://totp/ScribIdea:" + url.PathEscape(username+"@"+host) + "?" + v.Encode()
}

func totpCode(secret string, step int64) (string, error) {
	key, err := secretEncoding.DecodeString(secret)
	if err != nil || len(key) != totpSecretBytes {
		return "", errors.New("invalid TOTP secret")
	}
	mac := hmac.New(sha1.New, key)
	binary.Write(mac, binary.BigEndian, step)
	sum := mac.Sum(nil)
	offset := sum[len(sum)-1] & 0xf
	n := binary.BigEndian.Uint32(sum[offset:]) & 0x7fffffff
	return fmt.Sprintf("%0*d", totpDigits, n%1_000_000), nil
}

// matchTOTP restituisce l'intervallo a cui appartiene il codice, oppure 0.
// Accetta un intervallo di differenza fra gli orologi e mai un codice di un
// intervallo già usato.
func matchTOTP(secret, code string, now time.Time, last int64) (int64, error) {
	current := now.Unix() / totpPeriod
	for step := current - 1; step <= current+1; step++ {
		want, err := totpCode(secret, step)
		if err != nil {
			return 0, err
		}
		if step > last && subtle.ConstantTimeCompare([]byte(want), []byte(code)) == 1 {
			return step, nil
		}
	}
	return 0, nil
}

// normalizeCode toglie spazi e trattini, usati solo per leggere meglio.
func normalizeCode(code string) string {
	return strings.ToLower(strings.NewReplacer(" ", "", "-", "").Replace(code))
}

// useCode verifica un codice dell'app o di recupero e ne impedisce il riuso.
// u va letto nella stessa transazione.
func (s *Service) useCode(ctx context.Context, q store.Queries, u store.User, code string) (recovery bool, err error) {
	code = normalizeCode(code)
	if len(code) != totpDigits {
		i := slices.Index(u.RecoveryCodes, hash(code))
		if i < 0 {
			return false, errCode
		}
		return true, q.SetUserTOTP(ctx, u.ID, u.TOTPSecret, u.TOTPStep, slices.Delete(slices.Clone(u.RecoveryCodes), i, i+1))
	}
	step, err := matchTOTP(u.TOTPSecret, code, s.now(), u.TOTPStep)
	if err != nil {
		return false, err
	}
	if step == 0 {
		return false, errCode
	}
	return false, q.SetUserTOTP(ctx, u.ID, u.TOTPSecret, step, u.RecoveryCodes)
}

// pendingLogin è un accesso con password corretta, in attesa del codice. Resta
// in memoria: dopo un riavvio si ripete l'accesso.
type pendingLogin struct {
	userID, passwordHash string
	expires              time.Time
}

func (s *Service) newPending(u store.User) string {
	secret := rand.Text()
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.now()
	for k, p := range s.pending {
		if !now.Before(p.expires) {
			delete(s.pending, k)
		}
	}
	s.pending[hash(secret)] = pendingLogin{u.ID, u.PasswordHash, now.Add(pendingTTL)}
	return secret
}

// LoginCode completa un accesso iniziato con Login e restituisce la sessione.
func (s *Service) LoginCode(ctx context.Context, pending, code string) (string, error) {
	key := hash(pending)
	s.mu.Lock()
	p, ok := s.pending[key]
	s.mu.Unlock()
	if !ok || !s.now().Before(p.expires) {
		return "", ErrLoginExpired
	}
	// Il limite riguarda l'utente: chi conosce la password non può aggirarlo
	// cambiando indirizzo.
	if !s.codes.Allow(p.userID) {
		return "", errCodes
	}
	var session string
	err := s.store.InTx(ctx, func(q store.Queries) error {
		u, err := q.UserByID(ctx, p.userID)
		if errors.Is(err, store.ErrNotFound) {
			return ErrLoginExpired
		}
		if err != nil {
			return err
		}
		// Nel frattempo l'utente può essere stato bloccato o modificato.
		if !mayEnter(u) || u.PasswordHash != p.passwordHash || !u.TOTP() {
			return ErrLoginExpired
		}
		recovery, err := s.useCode(ctx, q, u, code)
		if err != nil {
			return err
		}
		action := "session.login"
		if recovery {
			action = "session.recovery"
		}
		session, err = s.newSession(ctx, q, u.ID, action)
		return err
	})
	if errors.Is(err, errCode) {
		// Avvisa l'utente: qualcuno conosce la sua password.
		return "", errors.Join(err, s.audit(ctx, s.store, Actor{p.userID, ClientWeb}, p.userID, "session.code", ""))
	}
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	delete(s.pending, key)
	s.mu.Unlock()
	return session, nil
}

// EnableTOTP attiva la verifica dopo aver controllato la password e un codice
// prodotto dall'app. Chiude le sessioni aperte con la sola password e ne
// restituisce una nuova, con i codici di recupero da mostrare una volta.
func (s *Service) EnableTOTP(ctx context.Context, u store.User, password, secret, code string) (session string, codes []string, err error) {
	if !verifyPassword(u.PasswordHash, password) {
		return "", nil, errPassword
	}
	step, err := matchTOTP(secret, normalizeCode(code), s.now(), 0)
	if err != nil {
		return "", nil, input.Errorf("the key is not valid")
	}
	if step == 0 {
		return "", nil, errCode
	}
	var hashes []string
	for range recoveryCodes {
		c := strings.ToLower(rand.Text()[:recoveryChars])
		hashes = append(hashes, hash(c))
		codes = append(codes, c[:4]+"-"+c[4:8]+"-"+c[8:])
	}
	err = s.onUser(ctx, Actor{u.ID, ClientWeb}, u.ID, "user.totp-on", func(q store.Queries, u store.User) error {
		if u.TOTP() {
			return errTOTPOn
		}
		if err := q.SetUserTOTP(ctx, u.ID, secret, step, hashes); err != nil {
			return err
		}
		if err := q.DeleteUserSessions(ctx, u.ID); err != nil {
			return err
		}
		session, err = s.newSession(ctx, q, u.ID, "")
		return err
	})
	if err != nil {
		return "", nil, err
	}
	return session, codes, nil
}

// DisableTOTP richiede password e codice, dell'app o di recupero.
func (s *Service) DisableTOTP(ctx context.Context, u store.User, password, code string) error {
	if !s.codes.Allow(u.ID) {
		return errCodes
	}
	if !verifyPassword(u.PasswordHash, password) {
		return errPassword
	}
	return s.onUser(ctx, Actor{u.ID, ClientWeb}, u.ID, "user.totp-off", func(q store.Queries, u store.User) error {
		if !u.TOTP() {
			return errTOTPOff
		}
		if _, err := s.useCode(ctx, q, u, code); err != nil {
			return err
		}
		return q.SetUserTOTP(ctx, u.ID, "", 0, nil)
	})
}

// ResetTOTP disattiva la verifica di chi ha perso telefono e codici. Un
// amministratore non può farlo su di sé dal web: aggirerebbe la verifica.
func (s *Service) ResetTOTP(ctx context.Context, by Actor, userID string) error {
	if by.ID == userID {
		return errSelf
	}
	return s.onUser(ctx, by, userID, "user.totp-off", func(q store.Queries, u store.User) error {
		if !u.TOTP() {
			return errTOTPOff
		}
		return q.SetUserTOTP(ctx, userID, "", 0, nil)
	})
}
