// SPDX-FileCopyrightText: 2026 Luca Maroglio
// SPDX-License-Identifier: GPL-3.0-only

package httpx

import (
	"net/http/httptest"
	"testing"
	"time"
)

func TestClientIP(t *testing.T) {
	for _, c := range []struct {
		remote, forwarded string
		proxy             bool
		want              string
	}{
		{"10.0.0.1:5000", "", false, "10.0.0.1"},
		{"10.0.0.1:5000", "1.2.3.4", false, "10.0.0.1"}, // intestazione non attendibile
		{"127.0.0.1:5000", "9.9.9.9, 1.2.3.4", true, "1.2.3.4"},
		{"127.0.0.1:5000", "", true, "127.0.0.1"},
		{"[2001:db8:1:2:3::4]:5000", "", false, "2001:db8:1:2::/64"},
		{"[::ffff:1.2.3.4]:5000", "", false, "1.2.3.4"},
	} {
		r := httptest.NewRequest("GET", "/", nil)
		r.RemoteAddr = c.remote
		if c.forwarded != "" {
			r.Header.Set("X-Forwarded-For", c.forwarded)
		}
		if got := ClientIP(r, c.proxy); got != c.want {
			t.Errorf("%+v: %q", c, got)
		}
	}
}

func TestLimiter(t *testing.T) {
	l := NewLimiter(2, 100*time.Millisecond)
	if !l.Allow("a") || !l.Allow("a") || l.Allow("a") {
		t.Fatal("attese due operazioni ammesse e la terza rifiutata")
	}
	if !l.Allow("b") {
		t.Fatal("le chiavi non sono indipendenti")
	}
	time.Sleep(250 * time.Millisecond)
	if !l.Allow("a") {
		t.Fatal("il limite non si ripristina")
	}
	if len(l.keys) != 1 {
		t.Fatalf("chiavi inattive non eliminate: %d", len(l.keys))
	}
}
