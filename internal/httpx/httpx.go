// SPDX-FileCopyrightText: 2026 Luca Maroglio
// SPDX-License-Identifier: GPL-3.0-only

// Package httpx contiene le protezioni HTTP comuni a MCP e interfaccia web.
package httpx

import (
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/time/rate"
)

// CheckHost rifiuta le richieste con Host o Origin estranei, contro il DNS
// rebinding. Gli indirizzi locali sono sempre ammessi.
func CheckHost(allowed []string, next http.Handler) http.Handler {
	ok := func(host string) bool {
		host = strings.ToLower(strings.TrimSuffix(host, "."))
		if host == "localhost" {
			return true
		}
		if ip := net.ParseIP(host); ip != nil && ip.IsLoopback() {
			return true
		}
		return slices.ContainsFunc(allowed, func(a string) bool { return strings.EqualFold(a, host) })
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		valid := ok((&url.URL{Host: r.Host}).Hostname())
		if origins := r.Header.Values("Origin"); len(origins) > 0 {
			u, err := url.Parse(origins[0])
			valid = valid && len(origins) == 1 && err == nil && ok(u.Hostname())
		}
		if !valid {
			http.Error(w, "host or origin not allowed", http.StatusForbidden)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// ClientIP restituisce l'indirizzo del client da usare per i limiti. Dietro un
// proxy è l'ultimo valore di X-Forwarded-For, l'unico scritto dal proxy stesso.
// Di un indirizzo IPv6 conta la rete /64, di solito assegnata a un solo utente.
func ClientIP(r *http.Request, behindProxy bool) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		host = r.RemoteAddr
	}
	if behindProxy {
		if v := r.Header.Values("X-Forwarded-For"); len(v) > 0 {
			last := v[len(v)-1]
			host = strings.TrimSpace(last[strings.LastIndex(last, ",")+1:])
		}
	}
	ip, err := netip.ParseAddr(host)
	if err != nil {
		return host
	}
	ip = ip.Unmap()
	if ip.Is6() {
		if p, err := ip.Prefix(64); err == nil {
			return p.String()
		}
	}
	return ip.String()
}

// Limiter limita la frequenza delle operazioni per ciascuna chiave.
type Limiter struct {
	mu    sync.Mutex
	limit rate.Limit
	burst int
	keys  map[string]*entry
	swept time.Time
}

type entry struct {
	lim  *rate.Limiter
	seen time.Time
}

// NewLimiter ammette n operazioni ogni intervallo per ogni chiave.
func NewLimiter(n int, every time.Duration) *Limiter {
	return &Limiter{limit: rate.Limit(float64(n) / every.Seconds()), burst: n, keys: map[string]*entry{}}
}

func (l *Limiter) Allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	// Una chiave inattiva per un intero intervallo è tornata al valore pieno:
	// eliminarla non cambia nulla.
	if full := time.Duration(float64(l.burst) / float64(l.limit) * float64(time.Second)); now.Sub(l.swept) > full {
		for k, e := range l.keys {
			if now.Sub(e.seen) > full {
				delete(l.keys, k)
			}
		}
		l.swept = now
	}
	e := l.keys[key]
	if e == nil {
		e = &entry{lim: rate.NewLimiter(l.limit, l.burst)}
		l.keys[key] = e
	}
	e.seen = now
	return e.lim.AllowN(now, 1)
}
