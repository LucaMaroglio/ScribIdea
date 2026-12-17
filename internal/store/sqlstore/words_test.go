// SPDX-FileCopyrightText: 2026 Luca Maroglio
// SPDX-License-Identifier: GPL-3.0-only

package sqlstore

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

func TestWords(t *testing.T) {
	got := Words("L'È-mail: PERCHÉ www.Example.com/a_b 日本 🙂 x2")
	want := []string{"l", "e", "mail", "perche", "www", "example", "com", "a", "b", "日本", "x2"}
	if !slices.Equal(got, want) {
		t.Fatalf("%q", got)
	}
	if w := Words(strings.Repeat("è", 200)); len(w) != 1 || w[0] != strings.Repeat("e", maxWordChars) {
		t.Fatalf("parola lunga: %q", w)
	}
}

func TestSnippet(t *testing.T) {
	long := ""
	for i := range 100 {
		long += fmt.Sprintf("p%d ", i)
	}
	if got := Snippet(long, []string{"p50"}); !strings.HasPrefix(got, "…p42 ") || !strings.HasSuffix(got, " p73…") {
		t.Errorf("parola al centro: %q", got)
	}
	if got := Snippet(long, []string{"assente"}); !strings.HasPrefix(got, "p0 ") || !strings.HasSuffix(got, " p31…") {
		t.Errorf("parola assente: %q", got)
	}
	if got := Snippet(long, []string{"p99"}); !strings.HasPrefix(got, "…p91 ") || !strings.HasSuffix(got, "p99 ") {
		t.Errorf("parola alla fine: %q", got)
	}
	if got := Snippet("«La città» è lì.", []string{"citta"}); got != "«La città» è lì." {
		t.Errorf("testo breve: %q", got)
	}
	if got := Snippet("🙂", []string{"x"}); got != "" {
		t.Errorf("senza parole: %q", got)
	}
}

func TestNumber(t *testing.T) {
	if got := number("a = ? AND b IN (?, ?)"); got != "a = $1 AND b IN ($2, $3)" {
		t.Fatal(got)
	}
}
