// SPDX-FileCopyrightText: 2026 Luca Maroglio
// SPDX-License-Identifier: GPL-3.0-only

package store

import (
	"time"

	"github.com/google/uuid"
)

// NewID genera un UUIDv7, ordinabile per data di creazione.
func NewID() string { return uuid.Must(uuid.NewV7()).String() }

// Now restituisce l'ora UTC con la precisione conservata nel database.
func Now() time.Time { return time.Now().UTC().Truncate(time.Millisecond) }
