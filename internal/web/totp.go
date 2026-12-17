// SPDX-FileCopyrightText: 2026 Luca Maroglio
// SPDX-License-Identifier: GPL-3.0-only

package web

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"

	"rsc.io/qr"

	"github.com/LucaMaroglio/ScribIdea/internal/auth"
)

// Verifica in due passaggi

type totpData struct {
	Secret string
	QR     qrImage
}

func (s *server) totpForm(r *request) error {
	if r.user.TOTP() {
		return r.redirect("/account", "")
	}
	return s.totpPage(r, auth.NewTOTPSecret(), nil)
}

func (s *server) totpPage(r *request, secret string, cause error) error {
	image, err := newQR(auth.TOTPURI(secret, r.user.Username, (&url.URL{Host: r.Host}).Hostname()))
	if err != nil {
		return err
	}
	d := totpData{secret, image}
	if cause != nil {
		return s.form(r, "totp", "Two-step verification", d, cause)
	}
	return s.render(r, http.StatusOK, "totp", "Two-step verification", d, nil)
}

// totpEnable riceve la chiave dalla pagina stessa: prima dell'attivazione non
// si conserva nulla.
func (s *server) totpEnable(r *request) error {
	secret := r.FormValue("secret")
	if len(secret) > 64 {
		secret = ""
	}
	if !s.logins.Allow("user:" + r.user.ID) {
		return s.totpPage(r, secret, errTooMany)
	}
	session, codes, err := s.auth.EnableTOTP(r.Context(), *r.user, r.FormValue("password"), secret, r.FormValue("code"))
	if err != nil {
		return s.totpPage(r, secret, err)
	}
	s.setSession(r, session)
	return s.render(r, http.StatusOK, "recovery", "Recovery codes", strings.Join(codes, "\n"), nil)
}

func (s *server) totpDisable(r *request) error {
	if err := s.auth.DisableTOTP(r.Context(), *r.user, r.FormValue("password"), r.FormValue("code")); err != nil {
		return s.accountPage(r, err)
	}
	return r.redirect("/account", "totp-off")
}

// qrImage è un codice QR come tracciato SVG, da inserire nella pagina: un
// indirizzo separato porterebbe la chiave nei registri del proxy.
type qrImage struct {
	Size int
	Path string
}

func newQR(text string) (qrImage, error) {
	code, err := qr.Encode(text, qr.M)
	if err != nil {
		return qrImage{}, err
	}
	const border = 4
	var b strings.Builder
	for y := range code.Size {
		for x := range code.Size {
			if code.Black(x, y) {
				fmt.Fprintf(&b, "M%d %dh1v1h-1z", x+border, y+border)
			}
		}
	}
	return qrImage{code.Size + 2*border, b.String()}, nil
}
