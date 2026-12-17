// SPDX-FileCopyrightText: 2026 Luca Maroglio
// SPDX-License-Identifier: GPL-3.0-only

package mcp

import (
	"context"
	"errors"
	"log/slog"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/LucaMaroglio/ScribIdea/internal/auth"
	"github.com/LucaMaroglio/ScribIdea/internal/notes"
	"github.com/LucaMaroglio/ScribIdea/internal/store"
)

type tools struct {
	svc   *notes.Service
	log   *slog.Logger
	calls *CallLog
}

type saveInput struct {
	Content string `json:"content" jsonschema:"full text of the note"`
	Title   string `json:"title,omitempty" jsonschema:"short descriptive title, in the language of the note; if omitted it is taken from the first words of the text"`
}

type savedOutput struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	UpdatedAt string `json:"updated_at"`
}

type searchInput struct {
	Query string `json:"query" jsonschema:"words to look for; a few distinctive words work better than a sentence"`
	Limit int    `json:"limit,omitempty" jsonschema:"maximum number of results, default 20, at most 100"`
}

type listInput struct {
	Limit  int    `json:"limit,omitempty" jsonschema:"maximum number of notes, default 20, at most 100"`
	Offset int    `json:"offset,omitempty" jsonschema:"number of notes to skip, to read the following pages"`
	From   string `json:"from,omitempty" jsonschema:"first creation date to include, YYYY-MM-DD or RFC 3339"`
	To     string `json:"to,omitempty" jsonschema:"last creation date to include, YYYY-MM-DD or RFC 3339"`
}

type idInput struct {
	ID string `json:"id" jsonschema:"note id"`
}

type updateInput struct {
	ID      string `json:"id" jsonschema:"note id"`
	Content string `json:"content,omitempty" jsonschema:"complete new text, replacing the current one; omit to keep it"`
	Title   string `json:"title,omitempty" jsonschema:"new title; omit to keep the current one"`
}

type summary struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Excerpt   string `json:"excerpt"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

type searchOutput struct {
	Notes []summary `json:"notes"`
}

type listOutput struct {
	Notes []summary `json:"notes"`
	Total int       `json:"total" jsonschema:"number of notes in the selected period, including those not returned"`
}

type noteOutput struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Content   string `json:"content"`
	Source    string `json:"source" jsonschema:"client that created the note"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

type deleteOutput struct {
	ID      string `json:"id"`
	Deleted bool   `json:"deleted"`
}

func (t tools) save(ctx context.Context, req *sdk.CallToolRequest, in saveInput) (*sdk.CallToolResult, savedOutput, error) {
	n, err := t.svc.Save(ctx, principal(req), in.Title, in.Content)
	return nil, saved(n), t.done(req, "save_note", err)
}

func (t tools) search(ctx context.Context, req *sdk.CallToolRequest, in searchInput) (*sdk.CallToolResult, searchOutput, error) {
	list, err := t.svc.Search(ctx, principal(req), in.Query, in.Limit)
	return nil, searchOutput{summaries(list)}, t.done(req, "search_notes", err)
}

func (t tools) list(ctx context.Context, req *sdk.CallToolRequest, in listInput) (*sdk.CallToolResult, listOutput, error) {
	list, total, err := t.svc.List(ctx, principal(req), notes.ListOptions{Limit: in.Limit, Offset: in.Offset, From: in.From, To: in.To})
	return nil, listOutput{summaries(list), total}, t.done(req, "list_notes", err)
}

func (t tools) get(ctx context.Context, req *sdk.CallToolRequest, in idInput) (*sdk.CallToolResult, noteOutput, error) {
	n, err := t.svc.Get(ctx, principal(req), in.ID)
	return nil, noteOutput{n.ID, n.Title, n.Content, n.Source, formatTime(n.CreatedAt), formatTime(n.UpdatedAt)}, t.done(req, "get_note", err)
}

func (t tools) update(ctx context.Context, req *sdk.CallToolRequest, in updateInput) (*sdk.CallToolResult, savedOutput, error) {
	n, err := t.svc.Update(ctx, principal(req), in.ID, in.Title, in.Content)
	return nil, saved(n), t.done(req, "update_note", err)
}

func (t tools) delete(ctx context.Context, req *sdk.CallToolRequest, in idInput) (*sdk.CallToolResult, deleteOutput, error) {
	err := t.svc.Delete(ctx, principal(req), in.ID)
	return nil, deleteOutput{in.ID, err == nil}, t.done(req, "delete_note", err)
}

// principal ricava l'identità solo dal token. Senza token restituisce
// un'identità priva di permessi, che il servizio note rifiuta.
func principal(req *sdk.CallToolRequest) auth.Principal {
	if req.Extra == nil || req.Extra.TokenInfo == nil {
		return auth.Principal{}
	}
	ti := req.Extra.TokenInfo
	client, _ := ti.Extra[clientKey].(string)
	return auth.Principal{UserID: ti.UserID, Client: client, Scopes: ti.Scopes}
}

// done annota la chiamata e prepara l'errore per il client: lascia passare
// quelli dovuti alla richiesta e nasconde i dettagli di quelli interni, che
// finiscono nel log.
func (t tools) done(req *sdk.CallToolRequest, tool string, err error) error {
	p := principal(req)
	t.calls.add(Call{Time: time.Now(), UserID: p.UserID, Client: p.Client, Tool: tool, OK: err == nil})
	var in *notes.InputError
	if err == nil || errors.As(err, &in) {
		return err
	}
	t.log.Error("tool failed", "tool", tool, "error", err)
	return errors.New("internal error, see the server log")
}

func saved(n store.Note) savedOutput {
	return savedOutput{n.ID, n.Title, formatTime(n.UpdatedAt)}
}

func summaries(list []store.NoteSummary) []summary {
	out := make([]summary, 0, len(list)) // mai null nel JSON
	for _, n := range list {
		out = append(out, summary{n.ID, n.Title, n.Excerpt, formatTime(n.CreatedAt), formatTime(n.UpdatedAt)})
	}
	return out
}
