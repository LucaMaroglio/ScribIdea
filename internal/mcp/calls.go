// SPDX-FileCopyrightText: 2026 Luca Maroglio
// SPDX-License-Identifier: GPL-3.0-only

package mcp

import (
	"slices"
	"sync"
	"time"
)

const callLogSize = 20

// Call è una chiamata a uno strumento, senza parametri né contenuti.
type Call struct {
	Time   time.Time
	UserID string
	Client string
	Tool   string
	OK     bool
}

// CallLog conserva in memoria le ultime chiamate, per la pagina di stato. Il
// valore nil è valido e non registra nulla.
type CallLog struct {
	mu    sync.Mutex
	calls []Call
}

func (l *CallLog) add(c Call) {
	if l == nil {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.calls) == callLogSize {
		l.calls = slices.Delete(l.calls, 0, 1)
	}
	l.calls = append(l.calls, c)
}

// Recent restituisce le chiamate dalla più recente.
func (l *CallLog) Recent() []Call {
	l.mu.Lock()
	defer l.mu.Unlock()
	out := slices.Clone(l.calls)
	slices.Reverse(out)
	return out
}
