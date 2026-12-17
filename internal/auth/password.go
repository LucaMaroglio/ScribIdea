// SPDX-FileCopyrightText: 2026 Luca Maroglio
// SPDX-License-Identifier: GPL-3.0-only

package auth

import (
	"crypto/rand"
	"crypto/subtle"
	"encoding/base64"
	"fmt"
	"strings"
	"unicode/utf8"

	"golang.org/x/crypto/argon2"

	"github.com/LucaMaroglio/ScribIdea/internal/input"
)

const (
	MinPasswordChars = 10
	maxPasswordBytes = 256
)

// Parametri di Argon2id consigliati da OWASP. Sono scritti in ogni hash,
// quindi si possono cambiare senza invalidare le password esistenti.
const (
	argonTime    = 2
	argonMemory  = 19 * 1024 // KiB
	argonThreads = 1
	argonKeyLen  = 32
)

// hashSlots limita i calcoli contemporanei, e quindi la memoria occupata.
var hashSlots = make(chan struct{}, 4)

func derive(password string, salt []byte, time, memory uint32, threads uint8, size uint32) []byte {
	hashSlots <- struct{}{}
	defer func() { <-hashSlots }()
	return argon2.IDKey([]byte(password), salt, time, memory, threads, size)
}

func checkPassword(password string) error {
	if utf8.RuneCountInString(password) < MinPasswordChars {
		return input.Errorf("the password must have at least %d characters", MinPasswordChars)
	}
	if len(password) > maxPasswordBytes {
		return input.Errorf("the password is too long")
	}
	return nil
}

func hashPassword(password string) string {
	salt := make([]byte, 16)
	rand.Read(salt)
	key := derive(password, salt, argonTime, argonMemory, argonThreads, argonKeyLen)
	b64 := base64.RawStdEncoding
	return fmt.Sprintf("$argon2id$v=%d$m=%d,t=%d,p=%d$%s$%s", argon2.Version, argonMemory, argonTime, argonThreads,
		b64.EncodeToString(salt), b64.EncodeToString(key))
}

// dummyHash fa durare un accesso con utente inesistente quanto uno con
// password errata, così i tempi non rivelano quali utenti esistono.
var dummyHash = hashPassword(rand.Text())

func verifyPassword(encoded, password string) bool {
	if len(password) > maxPasswordBytes {
		return false
	}
	usable := encoded != ""
	if !usable {
		encoded = dummyHash
	}
	parts := strings.Split(encoded, "$")
	if len(parts) != 6 || parts[1] != "argon2id" {
		return false
	}
	var memory, time uint32
	var threads uint8
	if _, err := fmt.Sscanf(parts[3], "m=%d,t=%d,p=%d", &memory, &time, &threads); err != nil {
		return false
	}
	salt, err1 := base64.RawStdEncoding.DecodeString(parts[4])
	want, err2 := base64.RawStdEncoding.DecodeString(parts[5])
	if err1 != nil || err2 != nil || len(want) == 0 {
		return false
	}
	got := derive(password, salt, time, memory, threads, uint32(len(want)))
	return subtle.ConstantTimeCompare(got, want) == 1 && usable
}
