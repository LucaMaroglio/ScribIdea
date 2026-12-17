// SPDX-FileCopyrightText: 2026 Luca Maroglio
// SPDX-License-Identifier: GPL-3.0-only

package web

import (
	"crypto/hmac"
	"crypto/sha1"
	"encoding/base32"
	"encoding/binary"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/LucaMaroglio/ScribIdea/internal/auth"
)

// appCode calcola il codice come farebbe l'app, steps intervalli dopo adesso.
func appCode(t *testing.T, secret string, steps int64) string {
	t.Helper()
	key, err := base32.StdEncoding.DecodeString(secret)
	check(t, err)
	mac := hmac.New(sha1.New, key)
	binary.Write(mac, binary.BigEndian, time.Now().Unix()/30+steps)
	sum := mac.Sum(nil)
	n := binary.BigEndian.Uint32(sum[sum[19]&15:]) & 0x7fffffff
	return fmt.Sprintf("%06d", n%1_000_000)
}

var (
	secretRE   = regexp.MustCompile(`name="secret" value="([A-Z2-7]{32})"`)
	pendingRE  = regexp.MustCompile(`name="login" value="(\w+)"`)
	recoveryRE = regexp.MustCompile(`[a-z2-7]{4}-[a-z2-7]{4}-[a-z2-7]{4}`)
)

// enableTOTP attiva la verifica e restituisce chiave e codici di recupero.
func (b browser) enableTOTP() (string, []string) {
	b.f.t.Helper()
	_, body := b.get("/account/totp")
	m := secretRE.FindStringSubmatch(body)
	if m == nil || !strings.Contains(body, "<path") {
		b.f.t.Fatal("pagina di attivazione senza chiave o codice QR")
	}
	code, body := b.post("/account/totp", "secret", m[1], "password", password, "code", appCode(b.f.t, m[1], 0))
	want(b.f.t, "attivazione", code, body, 200, "Two-step verification is on.")
	codes := recoveryRE.FindAllString(body, -1)
	if len(codes) != 10 {
		b.f.t.Fatalf("%d codici di recupero", len(codes))
	}
	return m[1], codes
}

func (f fixture) firstStep(name string) (browser, string) {
	f.t.Helper()
	b := f.browser()
	_, body := b.post("/login", "username", name, "password", password)
	m := pendingRE.FindStringSubmatch(body)
	if m == nil || strings.Contains(body, "Sign out") {
		f.t.Fatal("il codice non è stato chiesto")
	}
	if _, body := b.get("/"); !strings.Contains(body, `action="/login"`) {
		f.t.Fatal("la sola password apre una sessione")
	}
	return b, m[1]
}

func TestTOTP(t *testing.T) {
	f := setup(t)
	u := f.user("anna", false)
	b, other := f.signIn("anna"), f.signIn("anna")

	_, body := b.get("/account/totp")
	secret := secretRE.FindStringSubmatch(body)[1]
	code, body := b.post("/account/totp", "secret", secret, "password", "errata", "code", appCode(t, secret, 0))
	want(t, "password errata", code, body, 400, "current password is wrong")
	if !strings.Contains(body, secret) {
		t.Fatal("dopo un errore la chiave è cambiata")
	}
	code, body = b.post("/account/totp", "secret", secret, "password", password, "code", appCode(t, secret, 5))
	want(t, "codice errato", code, body, 400, "code is wrong")
	code, body = b.post("/account/totp", "secret", "AAAA", "password", password, "code", "000000")
	want(t, "chiave non valida", code, body, 400, "key is not valid")

	secret, recovery := b.enableTOTP()
	if _, body := other.get("/"); !strings.Contains(body, `action="/login"`) {
		t.Fatal("una sessione precedente resta aperta")
	}
	code, body = b.get("/account")
	want(t, "la sessione corrente continua", code, body, 200, "Recovery codes left: 10.")
	code, body = b.post("/account/totp", "secret", secret, "password", password, "code", appCode(t, secret, 1))
	want(t, "seconda attivazione", code, body, 400, "already on")

	c, pending := f.firstStep("anna")
	code, body = c.post("/login/code", "login", pending, "code", appCode(t, secret, 0))
	want(t, "codice già usato", code, body, 400, "already been used")
	code, body = c.post("/login/code", "login", pending, "code", " "+appCode(t, secret, 1)[:3]+" "+appCode(t, secret, 1)[3:])
	want(t, "accesso con l'app", code, body, 200, "Sign out")
	code, body = f.browser().post("/login/code", "login", pending, "code", recovery[0])
	want(t, "accesso già completato", code, body, 400, "sign in again")

	c, pending = f.firstStep("anna")
	code, body = c.post("/login/code", "login", pending, "code", strings.ToUpper(recovery[0]))
	want(t, "codice di recupero", code, body, 200, "Sign out")
	c, pending = f.firstStep("anna")
	code, body = c.post("/login/code", "login", pending, "code", recovery[0])
	want(t, "codice di recupero riusato", code, body, 400, "already been used")
	_, body = b.get("/account")
	for _, text := range []string{"Recovery codes left: 9.", "Wrong verification code", "with a recovery code"} {
		if !strings.Contains(body, text) {
			t.Errorf("manca %q", text)
		}
	}

	// Un cambio di password annulla gli accessi in corso.
	check(t, f.auth.SetPassword(t.Context(), auth.CLI, u.ID, "un'altra password"))
	code, body = c.post("/login/code", "login", pending, "code", recovery[1])
	want(t, "password cambiata", code, body, 400, "sign in again")
}

func TestTOTPOff(t *testing.T) {
	f := setup(t)
	f.user("anna", false)
	b := f.signIn("anna")
	_, recovery := b.enableTOTP()
	code, body := b.post("/account/totp/off", "password", "errata", "code", recovery[0])
	want(t, "password errata", code, body, 400, "current password is wrong")
	code, body = b.post("/account/totp/off", "password", password, "code", "000000")
	want(t, "codice errato", code, body, 400, "code is wrong")
	code, body = b.post("/account/totp/off", "password", password, "code", recovery[0])
	want(t, "disattivazione", code, body, 200, "Two-step verification is off.")
	f.signIn("anna")
}

func TestTOTPCodeLimit(t *testing.T) {
	f := setup(t)
	f.user("anna", false)
	_, recovery := f.signIn("anna").enableTOTP()
	b, pending := f.firstStep("anna")
	for range 10 {
		b.post("/login/code", "login", pending, "code", "000000")
	}
	code, body := b.post("/login/code", "login", pending, "code", recovery[0])
	want(t, "limite", code, body, 400, "too many attempts")
}

// L'amministratore aiuta chi ha perso il telefono, ma non sé stesso.
func TestTOTPReset(t *testing.T) {
	f := setup(t)
	anna, admin := f.user("anna", false), f.user("capo", true)
	f.signIn("anna").enableTOTP()
	a := f.signIn("capo")
	code, body := a.get("/admin/users/" + anna.ID)
	want(t, "pagina utente", code, body, 200, "Turn off two-step verification")
	code, body = a.post("/admin/users/"+anna.ID+"/totp", "x", "1")
	want(t, "disattivazione", code, body, 200, "Done.")
	f.signIn("anna")

	a.enableTOTP()
	if code, _ := a.post("/admin/users/"+admin.ID+"/totp", "x", "1"); code != http.StatusBadRequest {
		t.Fatalf("un amministratore disattiva la propria verifica senza codice: %d", code)
	}
}
