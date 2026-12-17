// SPDX-FileCopyrightText: 2026 Luca Maroglio
// SPDX-License-Identifier: GPL-3.0-only

package auth

import (
	"testing"
	"time"
)

// Valori di prova della RFC 6238, appendice B (ultime 6 cifre).
func TestTOTPVectors(t *testing.T) {
	secret := secretEncoding.EncodeToString([]byte("12345678901234567890"))
	for at, want := range map[int64]string{
		59: "287082", 1111111109: "081804", 1111111111: "050471", 1234567890: "005924", 2000000000: "279037", 20000000000: "353130",
	} {
		if got, err := totpCode(secret, at/totpPeriod); err != nil || got != want {
			t.Errorf("%d: %s %v, atteso %s", at, got, err, want)
		}
	}
}

func TestTOTPWindowAndReplay(t *testing.T) {
	secret, now := NewTOTPSecret(), time.Unix(1_800_000_000, 0)
	step := now.Unix() / totpPeriod
	for d := int64(-2); d <= 2; d++ {
		code, err := totpCode(secret, step+d)
		if err != nil {
			t.Fatal(err)
		}
		got, err := matchTOTP(secret, code, now, 0)
		if ok := d >= -1 && d <= 1; err != nil || (got == step+d) != ok {
			t.Errorf("differenza %d: %d %v", d, got, err)
		}
		if got, _ := matchTOTP(secret, code, now, step+d); got != 0 {
			t.Errorf("differenza %d: codice riusato", d)
		}
	}
	for _, bad := range []string{"", "AAAA", "non base32!"} {
		if _, err := matchTOTP(bad, "000000", now, 0); err == nil {
			t.Errorf("chiave accettata: %q", bad)
		}
	}
}
