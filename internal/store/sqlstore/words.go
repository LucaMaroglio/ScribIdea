// SPDX-FileCopyrightText: 2026 Luca Maroglio
// SPDX-License-Identifier: GPL-3.0-only

package sqlstore

import (
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// PostgreSQL e MariaDB separano le parole in modo diverso fra loro e da FTS5.
// Per avere gli stessi risultati la separazione avviene qui, con le regole
// usate in SQLite: lettere e cifre, senza maiuscole né accenti.

const (
	// PrefixChars è la lunghezza da cui una parola cercata vale anche come prefisso.
	PrefixChars = 3
	// maxWordChars tronca le parole lunghissime, oltre i limiti degli indici.
	maxWordChars = 64
	// snippetWords è la lunghezza degli estratti.
	snippetWords = 32
)

// Words restituisce le parole normalizzate, nell'ordine del testo.
func Words(text string) []string {
	var words []string
	eachWord(text, func(word string, _, _ int) bool {
		words = append(words, word)
		return true
	})
	return words
}

// eachWord indica di ogni parola la forma normalizzata e la posizione in byte,
// finché fn restituisce true.
func eachWord(text string, fn func(word string, start, end int) bool) {
	start := -1
	for i, r := range text {
		if isWordRune(r) {
			if start < 0 && !unicode.Is(unicode.Mn, r) {
				start = i
			}
			continue
		}
		if start >= 0 {
			if !fn(normalize(text[start:i]), start, i) {
				return
			}
			start = -1
		}
	}
	if start >= 0 {
		fn(normalize(text[start:]), start, len(text))
	}
}

func isWordRune(r rune) bool { return unicode.In(r, unicode.L, unicode.N, unicode.Co, unicode.Mn) }

func normalize(word string) string {
	if isASCII(word) {
		word = strings.ToLower(word)
	} else {
		var b strings.Builder
		for _, r := range norm.NFD.String(word) {
			if !unicode.Is(unicode.Mn, r) {
				b.WriteRune(unicode.ToLower(r))
			}
		}
		word = norm.NFC.String(b.String())
	}
	if utf8.RuneCountInString(word) > maxWordChars {
		word = string([]rune(word)[:maxWordChars])
	}
	return word
}

func isASCII(s string) bool {
	for i := range len(s) {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

// Matches indica se una parola del testo corrisponde a una cercata.
func matches(word string, wanted []string) bool {
	return slices.ContainsFunc(wanted, func(w string) bool {
		return word == w || utf8.RuneCountInString(w) >= PrefixChars && strings.HasPrefix(word, w)
	})
}

// Snippet estrae dal testo la parte intorno alla prima parola trovata, oppure
// l'inizio se le parole sono solo nel titolo.
func Snippet(text string, wanted []string) string {
	const before = snippetWords / 4
	var spans [][2]int // ultime parole lette
	found, total := -1, 0
	eachWord(text, func(word string, start, end int) bool {
		if found < 0 && matches(word, wanted) {
			found = total
			spans = spans[max(0, len(spans)-before):]
		}
		spans = append(spans, [2]int{start, end})
		total++
		// Basta una parola oltre la fine per sapere che il testo continua.
		return found < 0 || len(spans) <= snippetWords
	})
	if found < 0 {
		spans = spans[:min(len(spans), snippetWords+1)]
	}
	if len(spans) == 0 {
		return ""
	}
	from, to := spans[0][0], len(text)
	out := ""
	if found > before {
		out = "…"
	} else {
		from = 0
	}
	if len(spans) > snippetWords {
		to = spans[snippetWords-1][1]
	}
	out += text[from:to]
	if to < len(text) {
		out += "…"
	}
	return out
}
