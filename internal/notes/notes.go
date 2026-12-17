// SPDX-FileCopyrightText: 2026 Luca Maroglio
// SPDX-License-Identifier: GPL-3.0-only

// Package notes contiene la logica delle note, comune a tutti gli accessi.
package notes

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/LucaMaroglio/ScribIdea/internal/auth"
	"github.com/LucaMaroglio/ScribIdea/internal/store"
)

const (
	MaxTitleChars = 200
	DefaultLimit  = 20
	MaxLimit      = 100

	maxSearchTerms = 20
	autoTitleWords = 8
	autoTitleChars = 60
)

// InputError è un errore dovuto alla richiesta: il testo si può mostrare al
// client, a differenza degli errori interni.
type InputError struct{ msg string }

func (e *InputError) Error() string { return e.msg }

func inputErr(format string, args ...any) error { return &InputError{fmt.Sprintf(format, args...)} }

type Service struct {
	store      store.Store
	maxContent int
	now        func() time.Time
}

func New(s store.Store, maxContentBytes int) *Service {
	return &Service{store: s, maxContent: maxContentBytes, now: store.Now}
}

// Save crea una nota. Se il titolo manca, lo ricava dal testo.
func (s *Service) Save(ctx context.Context, p auth.Principal, title, content string) (store.Note, error) {
	if err := allow(p, auth.ScopeWrite); err != nil {
		return store.Note{}, err
	}
	if err := s.checkContent(content); err != nil {
		return store.Note{}, err
	}
	title = oneLine(title)
	if title == "" {
		title = autoTitle(content)
	}
	if err := checkTitle(title); err != nil {
		return store.Note{}, err
	}
	now := s.now()
	n := store.Note{
		ID: store.NewID(), UserID: p.UserID, Title: title, Content: content,
		Source: p.Client, CreatedAt: now, UpdatedAt: now,
	}
	err := s.store.InTx(ctx, func(q store.Queries) error {
		if err := q.CreateNote(ctx, n); err != nil {
			return err
		}
		return s.audit(ctx, q, p, "note.create", n.ID)
	})
	return n, err
}

func (s *Service) Get(ctx context.Context, p auth.Principal, id string) (store.Note, error) {
	if err := allow(p, auth.ScopeRead); err != nil {
		return store.Note{}, err
	}
	n, err := s.store.GetNote(ctx, p.UserID, id)
	return n, notFound(err, id)
}

// Update modifica i campi non vuoti.
func (s *Service) Update(ctx context.Context, p auth.Principal, id, title, content string) (store.Note, error) {
	if err := allow(p, auth.ScopeWrite); err != nil {
		return store.Note{}, err
	}
	var patch store.NotePatch
	if title = oneLine(title); title != "" {
		if err := checkTitle(title); err != nil {
			return store.Note{}, err
		}
		patch.Title = &title
	}
	if content != "" {
		if err := s.checkContent(content); err != nil {
			return store.Note{}, err
		}
		patch.Content = &content
	}
	if patch.Title == nil && patch.Content == nil {
		return store.Note{}, inputErr("nothing to update: provide content, title or both")
	}
	var n store.Note
	err := s.store.InTx(ctx, func(q store.Queries) error {
		if err := q.UpdateNote(ctx, p.UserID, id, patch, s.now()); err != nil {
			return err
		}
		var err error
		if n, err = q.GetNote(ctx, p.UserID, id); err != nil {
			return err
		}
		return s.audit(ctx, q, p, "note.update", id)
	})
	return n, notFound(err, id)
}

// Delete è una cancellazione logica: la nota resta nel database.
func (s *Service) Delete(ctx context.Context, p auth.Principal, id string) error {
	if err := allow(p, auth.ScopeWrite); err != nil {
		return err
	}
	err := s.store.InTx(ctx, func(q store.Queries) error {
		if err := q.DeleteNote(ctx, p.UserID, id, s.now()); err != nil {
			return err
		}
		return s.audit(ctx, q, p, "note.delete", id)
	})
	return notFound(err, id)
}

type ListOptions struct {
	Limit, Offset int
	// From e To sono date (AAAA-MM-GG, giorno intero nel fuso del server) o
	// istanti RFC 3339. Entrambi gli estremi sono inclusi.
	From, To string
}

func (s *Service) List(ctx context.Context, p auth.Principal, o ListOptions) ([]store.NoteSummary, int, error) {
	if err := allow(p, auth.ScopeRead); err != nil {
		return nil, 0, err
	}
	limit, err := checkLimit(o.Limit)
	if err != nil {
		return nil, 0, err
	}
	if o.Offset < 0 {
		return nil, 0, inputErr("offset cannot be negative")
	}
	f := store.ListFilter{Limit: limit, Offset: o.Offset}
	if f.From, err = parseBound("from", o.From, false); err != nil {
		return nil, 0, err
	}
	if f.To, err = parseBound("to", o.To, true); err != nil {
		return nil, 0, err
	}
	list, total, err := s.store.ListNotes(ctx, p.UserID, f)
	return tidy(list), total, err
}

// Search cerca le note che contengono tutte le parole; se non ce ne sono,
// quelle che ne contengono almeno una.
func (s *Service) Search(ctx context.Context, p auth.Principal, query string, limit int) ([]store.NoteSummary, error) {
	if err := allow(p, auth.ScopeRead); err != nil {
		return nil, err
	}
	limit, err := checkLimit(limit)
	if err != nil {
		return nil, err
	}
	terms := splitTerms(query)
	if len(terms) == 0 {
		return nil, inputErr("the query must contain at least one word")
	}
	sq := store.SearchQuery{Terms: terms, Limit: limit}
	list, err := s.store.SearchNotes(ctx, p.UserID, sq)
	if err == nil && len(list) == 0 && len(terms) > 1 {
		sq.Any = true
		list, err = s.store.SearchNotes(ctx, p.UserID, sq)
	}
	return tidy(list), err
}

func (s *Service) audit(ctx context.Context, q store.Queries, p auth.Principal, action, target string) error {
	return q.AppendAudit(ctx, store.AuditEntry{
		ID: store.NewID(), UserID: p.UserID, Action: action, TargetID: target, Client: p.Client, CreatedAt: s.now(),
	})
}

func (s *Service) checkContent(content string) error {
	switch {
	case strings.TrimSpace(content) == "":
		return inputErr("content cannot be empty")
	case len(content) > s.maxContent:
		return inputErr("content is too long: %d bytes, the maximum is %d", len(content), s.maxContent)
	case !validText(content):
		return inputErr("content contains invalid characters")
	}
	return nil
}

func checkTitle(title string) error {
	if utf8.RuneCountInString(title) > MaxTitleChars {
		return inputErr("title is too long: the maximum is %d characters", MaxTitleChars)
	}
	if !validText(title) {
		return inputErr("title contains invalid characters")
	}
	return nil
}

// validText rifiuta il carattere NUL, che PostgreSQL non accetta nei testi.
func validText(s string) bool { return utf8.ValidString(s) && !strings.ContainsRune(s, 0) }

func checkLimit(limit int) (int, error) {
	switch {
	case limit < 0:
		return 0, inputErr("limit cannot be negative")
	case limit == 0:
		return DefaultLimit, nil
	}
	return min(limit, MaxLimit), nil
}

func allow(p auth.Principal, scope string) error {
	if p.Can(scope) {
		return nil
	}
	if scope == auth.ScopeWrite {
		return inputErr("this token is read-only")
	}
	return inputErr("this token cannot read notes")
}

func notFound(err error, id string) error {
	if errors.Is(err, store.ErrNotFound) {
		return inputErr("note %q not found", id)
	}
	return err
}

// parseBound interpreta un estremo dell'intervallo. Lo Store esclude il limite
// superiore, quindi end lo sposta subito dopo il valore indicato.
func parseBound(name, value string, end bool) (*time.Time, error) {
	if value == "" {
		return nil, nil
	}
	if t, err := time.ParseInLocation(time.DateOnly, value, time.Local); err == nil {
		if end {
			t = t.AddDate(0, 0, 1)
		}
		return &t, nil
	}
	t, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return nil, inputErr("%s must be a date (YYYY-MM-DD) or an RFC 3339 timestamp", name)
	}
	if end {
		t = t.Add(time.Millisecond)
	}
	return &t, nil
}

// splitTerms separa le parole come fa l'indice: lettere, cifre e accenti.
func splitTerms(query string) []string {
	terms := strings.FieldsFunc(query, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r) && !unicode.IsMark(r)
	})
	return terms[:min(len(terms), maxSearchTerms)]
}

func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// autoTitle usa le prime parole della prima riga che contiene testo.
func autoTitle(content string) string {
	for line := range strings.Lines(content) {
		words := strings.Fields(strings.TrimLeft(strings.TrimSpace(line), "#>*-+ \t"))
		if len(words) == 0 {
			continue
		}
		title := strings.Join(words[:min(len(words), autoTitleWords)], " ")
		cut := len(words) > autoTitleWords
		if r := []rune(title); len(r) > autoTitleChars {
			title, cut = strings.TrimSpace(string(r[:autoTitleChars])), true
		}
		if cut {
			title += "…"
		}
		return title
	}
	return "Untitled"
}

// tidy porta gli estratti su una riga sola.
func tidy(list []store.NoteSummary) []store.NoteSummary {
	for i := range list {
		list[i].Excerpt = oneLine(list[i].Excerpt)
	}
	return list
}
