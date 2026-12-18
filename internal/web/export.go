// SPDX-FileCopyrightText: 2026 Luca Maroglio
// SPDX-License-Identifier: GPL-3.0-only

package web

import (
	"io"
	"mime"
	"regexp"
	"strings"
	"unicode"
)

// noteExport scarica il testo della nota. Lo usa anche il pulsante Copia,
// perché l'elenco contiene solo un estratto.
func (s *server) noteExport(r *request) error {
	n, err := s.notes.Get(r.Context(), r.principal(), r.PathValue("id"))
	if err != nil {
		return err
	}
	h := r.w.Header()
	h.Set("Content-Type", "text/plain; charset=utf-8")
	h.Set("Content-Disposition", mime.FormatMediaType("attachment", map[string]string{"filename": fileName(n.Title) + ".txt"}))
	_, _ = io.WriteString(r.w, n.Content)
	return nil
}

// I file system accettano di solito 255 byte per nome.
const maxFileName = 200

// Nomi che Windows riserva ai dispositivi, anche seguiti da un'estensione.
var reserved = regexp.MustCompile(`(?i)^(con|prn|aux|nul|com[0-9]|lpt[0-9])(\.|$)`)

// fileName ricava dal titolo un nome valido su Linux, macOS e Windows.
func fileName(title string) string {
	name := strings.Map(func(c rune) rune {
		switch {
		case strings.ContainsRune(`/\:*?"<>|`, c):
			return '-'
		case unicode.IsSpace(c):
			return ' '
		case c == '\u200d': // unisce le emoji composte
			return c
		case c == unicode.ReplacementChar || unicode.In(c, unicode.Cc, unicode.Cf):
			return -1 // anche i caratteri che invertono la direzione del testo
		}
		return c
	}, title)
	name = strings.Join(strings.Fields(name), " ")
	if len(name) > maxFileName {
		name = strings.ToValidUTF8(name[:maxFileName], "")
	}
	name = strings.Trim(name, ". ")
	if name == "" {
		return "note"
	}
	if reserved.MatchString(name) {
		return "_" + name
	}
	return name
}
