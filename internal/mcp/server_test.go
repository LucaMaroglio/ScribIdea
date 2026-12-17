// SPDX-FileCopyrightText: 2026 Luca Maroglio
// SPDX-License-Identifier: GPL-3.0-only

package mcp

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/LucaMaroglio/ScribIdea/internal/auth"
	"github.com/LucaMaroglio/ScribIdea/internal/notes"
	"github.com/LucaMaroglio/ScribIdea/internal/store"
	"github.com/LucaMaroglio/ScribIdea/internal/store/sqlite"
)

type fixture struct {
	store store.Store
	auth  *auth.Service
	url   string
}

func setup(t *testing.T) fixture {
	t.Helper()
	st, err := sqlite.Open(filepath.Join(t.TempDir(), "test.db"))
	check(t, err)
	t.Cleanup(func() { st.Close() })
	check(t, st.Migrate(t.Context()))
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	a := auth.New(st, log, auth.ModeApproval)
	srv := httptest.NewServer(NewHandler(a, notes.New(st, 10_000, 0), Options{
		Version: "test", AllowedHosts: []string{"notes.example.com"}, MaxContentBytes: 10_000, Log: log,
	}))
	t.Cleanup(srv.Close)
	return fixture{st, a, srv.URL}
}

func check(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func (f fixture) user(t *testing.T, name string) store.User {
	t.Helper()
	u, err := f.auth.AddUser(t.Context(), auth.CLI, auth.NewUser{Username: name})
	check(t, err)
	return u
}

func (f fixture) token(t *testing.T, in auth.NewToken) (string, store.Token) {
	t.Helper()
	secret, tok, err := f.auth.CreateToken(t.Context(), auth.CLI, in)
	check(t, err)
	return secret, tok
}

type bearer string

func (b bearer) RoundTrip(r *http.Request) (*http.Response, error) {
	r = r.Clone(r.Context())
	r.Header.Set("Authorization", "Bearer "+string(b))
	return http.DefaultTransport.RoundTrip(r)
}

func (f fixture) connect(t *testing.T, secret string) *sdk.ClientSession {
	t.Helper()
	c := sdk.NewClient(&sdk.Implementation{Name: "test", Version: "1"}, nil)
	s, err := c.Connect(t.Context(), &sdk.StreamableClientTransport{
		Endpoint: f.url, HTTPClient: &http.Client{Transport: bearer(secret)},
	}, nil)
	check(t, err)
	t.Cleanup(func() { s.Close() })
	return s
}

// call restituisce il risultato strutturato oppure il testo dell'errore.
func call(t *testing.T, s *sdk.ClientSession, tool string, args map[string]any) (map[string]any, string) {
	t.Helper()
	res, err := s.CallTool(t.Context(), &sdk.CallToolParams{Name: tool, Arguments: args})
	if err != nil {
		return nil, err.Error()
	}
	if res.IsError {
		return nil, res.Content[0].(*sdk.TextContent).Text
	}
	data, err := json.Marshal(res.StructuredContent)
	check(t, err)
	var out map[string]any
	check(t, json.Unmarshal(data, &out))
	return out, ""
}

func must(t *testing.T, s *sdk.ClientSession, tool string, args map[string]any) map[string]any {
	t.Helper()
	out, msg := call(t, s, tool, args)
	if msg != "" {
		t.Fatalf("%s: %s", tool, msg)
	}
	return out
}

// status invia una richiesta HTTP diretta, senza client MCP.
func (f fixture) status(t *testing.T, secret string, edit func(*http.Request)) int {
	t.Helper()
	body := `{"jsonrpc":"2.0","id":1,"method":"tools/list","params":{}}`
	r, err := http.NewRequestWithContext(t.Context(), "POST", f.url, strings.NewReader(body))
	check(t, err)
	r.Header.Set("Content-Type", "application/json")
	r.Header.Set("Accept", "application/json, text/event-stream")
	if secret != "" {
		r.Header.Set("Authorization", "Bearer "+secret)
	}
	if edit != nil {
		edit(r)
	}
	res, err := http.DefaultClient.Do(r)
	check(t, err)
	res.Body.Close()
	return res.StatusCode
}

func TestNoteLifecycle(t *testing.T) {
	f := setup(t)
	f.user(t, "anna")
	secret, _ := f.token(t, auth.NewToken{Username: "anna", Name: "mac"})
	s := f.connect(t, secret)

	saved := must(t, s, "save_note", map[string]any{"content": "La password del Wi-Fi è sul frigo"})
	id := saved["id"].(string)
	if saved["title"] == "" {
		t.Fatal("titolo automatico mancante")
	}
	if found := must(t, s, "search_notes", map[string]any{"query": "frigo"})["notes"].([]any); len(found) != 1 {
		t.Fatalf("trovate %v", found)
	}
	must(t, s, "update_note", map[string]any{"id": id, "content": "Il Wi-Fi è cambiato"})
	got := must(t, s, "get_note", map[string]any{"id": id})
	if got["content"] != "Il Wi-Fi è cambiato" || got["title"] != saved["title"] || got["source"] != "mac" {
		t.Fatalf("%v", got)
	}
	if list := must(t, s, "list_notes", nil); list["total"] != 1.0 {
		t.Fatalf("%v", list)
	}
	must(t, s, "delete_note", map[string]any{"id": id})
	if _, msg := call(t, s, "get_note", map[string]any{"id": id}); !strings.Contains(msg, "not found") {
		t.Fatalf("messaggio %q", msg)
	}
}

func TestUsersAreIsolated(t *testing.T) {
	f := setup(t)
	f.user(t, "anna")
	bruno := f.user(t, "bruno")
	ta, _ := f.token(t, auth.NewToken{Username: "anna", Name: "a"})
	tb, _ := f.token(t, auth.NewToken{Username: "bruno", Name: "b"})
	sa, sb := f.connect(t, ta), f.connect(t, tb)
	id := must(t, sa, "save_note", map[string]any{"content": "segreto di Anna"})["id"]

	for tool, args := range map[string]map[string]any{
		"get_note": {"id": id}, "delete_note": {"id": id}, "update_note": {"id": id, "title": "x"},
	} {
		if _, msg := call(t, sb, tool, args); !strings.Contains(msg, "not found") {
			t.Errorf("%s su una nota altrui: %q", tool, msg)
		}
	}
	if n := must(t, sb, "search_notes", map[string]any{"query": "segreto"})["notes"].([]any); len(n) != 0 {
		t.Errorf("la ricerca restituisce note altrui: %v", n)
	}
	// L'utente non si può indicare fra i parametri.
	if _, msg := call(t, sa, "save_note", map[string]any{"content": "x", "user_id": bruno.ID}); msg == "" {
		t.Error("parametro user_id accettato")
	}
	must(t, sa, "get_note", map[string]any{"id": id})
}

func TestToolsAndAnnotations(t *testing.T) {
	f := setup(t)
	f.user(t, "anna")
	rw, _ := f.token(t, auth.NewToken{Username: "anna", Name: "rw"})
	ro, _ := f.token(t, auth.NewToken{Username: "anna", Name: "ro", ReadOnly: true})

	names := func(secret string) []string {
		res, err := f.connect(t, secret).ListTools(t.Context(), nil)
		check(t, err)
		var out []string
		for _, tool := range res.Tools {
			out = append(out, tool.Name)
			readOnly := slices.Contains([]string{"get_note", "list_notes", "search_notes"}, tool.Name)
			if tool.Annotations.ReadOnlyHint != readOnly {
				t.Errorf("%s: ReadOnlyHint errato", tool.Name)
			}
			if d := tool.Annotations.DestructiveHint; tool.Name == "delete_note" && (d == nil || !*d) {
				t.Error("delete_note non è marcato distruttivo")
			}
		}
		slices.Sort(out)
		return out
	}
	if got := names(rw); !slices.Equal(got, []string{"delete_note", "get_note", "list_notes", "save_note", "search_notes", "update_note"}) {
		t.Errorf("strumenti %v", got)
	}
	if got := names(ro); !slices.Equal(got, []string{"get_note", "list_notes", "search_notes"}) {
		t.Errorf("strumenti in sola lettura %v", got)
	}
	if _, msg := call(t, f.connect(t, ro), "save_note", map[string]any{"content": "x"}); msg == "" {
		t.Error("un token in sola lettura ha salvato una nota")
	}
}

func TestAuthentication(t *testing.T) {
	f := setup(t)
	u := f.user(t, "anna")
	ctx := t.Context()
	want := func(what, secret string, code int) {
		t.Helper()
		if got := f.status(t, secret, nil); got != code {
			t.Errorf("%s: stato %d, atteso %d", what, got, code)
		}
	}
	good, _ := f.token(t, auth.NewToken{Username: "anna", Name: "ok"})
	revoked, tok := f.token(t, auth.NewToken{Username: "anna", Name: "revocato"})
	short, _ := f.token(t, auth.NewToken{Username: "anna", Name: "breve", TTL: time.Millisecond})

	want("token valido", good, 200)
	want("senza token", "", 401)
	want("token inventato", "scribidea_inventato", 401)
	want("prima della revoca", revoked, 200)
	check(t, f.auth.RevokeToken(ctx, auth.CLI, "", tok.ID))
	want("token revocato", revoked, 401)
	time.Sleep(5 * time.Millisecond)
	want("token scaduto", short, 401)
	check(t, f.store.SetUserStatus(ctx, u.ID, store.StatusBlocked))
	want("utente bloccato", good, 401)
	check(t, f.store.SetUserStatus(ctx, u.ID, store.StatusActive))
	want("utente sbloccato", good, 200)
}

func TestHostAndOrigin(t *testing.T) {
	f := setup(t)
	f.user(t, "anna")
	secret, _ := f.token(t, auth.NewToken{Username: "anna", Name: "ok"})
	for _, c := range []struct {
		host, origin string
		want         int
	}{
		{"", "", 200},
		{"localhost:8080", "http://localhost:8080", 200},
		{"[::1]:8080", "", 200},
		{"notes.example.com", "https://notes.example.com", 200},
		{"evil.example", "", 403},
		{"evil.example", "http://evil.example", 403},
		{"", "https://evil.example", 403},
		{"", "null", 403},
	} {
		got := f.status(t, secret, func(r *http.Request) {
			if c.host != "" {
				r.Host = c.host
			}
			if c.origin != "" {
				r.Header.Set("Origin", c.origin)
			}
		})
		if got != c.want {
			t.Errorf("%+v: stato %d", c, got)
		}
	}
}

// Il limite vale per singolo token e non blocca gli altri client.
func TestRateLimit(t *testing.T) {
	f := setup(t)
	f.user(t, "anna")
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := httptest.NewServer(NewHandler(f.auth, notes.New(f.store, 1000, 0), Options{RequestsPerMinute: 2, MaxContentBytes: 1000, Log: log}))
	t.Cleanup(srv.Close)
	f.url = srv.URL
	first, _ := f.token(t, auth.NewToken{Username: "anna", Name: "uno"})
	second, _ := f.token(t, auth.NewToken{Username: "anna", Name: "due"})
	for i, want := range []int{200, 200, 429} {
		if got := f.status(t, first, nil); got != want {
			t.Errorf("richiesta %d: stato %d, atteso %d", i+1, got, want)
		}
	}
	if got := f.status(t, second, nil); got != 200 {
		t.Errorf("altro token: stato %d", got)
	}
}
