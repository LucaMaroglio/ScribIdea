// SPDX-FileCopyrightText: 2026 Luca Maroglio
// SPDX-License-Identifier: GPL-3.0-only

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestCommands(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(cfg, []byte("database: {dsn: test.db}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := func(args ...string) (string, error) {
		var out bytes.Buffer
		err := run(t.Context(), append(args, "--config", cfg), &out, io.Discard)
		return out.String(), err
	}
	ok := func(args ...string) string {
		t.Helper()
		out, err := cmd(args...)
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		return out
	}
	fail := func(want string, args ...string) {
		t.Helper()
		if _, err := cmd(args...); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%v: errore %v, atteso %q", args, err, want)
		}
	}

	// Le opzioni valgono anche dopo gli argomenti.
	if out := ok("user", "add", "Anna", "--admin"); !strings.Contains(out, "anna created (admin)") {
		t.Errorf("uscita %q", out)
	}
	fail("already exists", "user", "add", "anna")
	fail("invalid username", "user", "add", "con spazi")
	fail("not found", "token", "create", "bruno", "mac")
	fail("number of days", "token", "create", "anna", "mac", "--expires", "presto")

	secret := strings.TrimSpace(ok("token", "create", "anna", "mac", "--read-only", "--expires", "90d"))
	if !strings.HasPrefix(secret, "scribidea_") || strings.ContainsAny(secret, " \n") {
		t.Errorf("stdout deve contenere solo il token: %q", secret)
	}
	list := ok("token", "list", "anna")
	if strings.Contains(list, secret) || !strings.Contains(list, "read-only") {
		t.Errorf("elenco %q", list)
	}
	id := strings.Fields(strings.Split(list, "\n")[1])[0]
	ok("token", "revoke", id)
	if list := ok("token", "list", "anna"); !strings.Contains(list, "revoked") {
		t.Errorf("elenco %q", list)
	}
	fail("not found", "token", "revoke", "x")

	if out := ok("user", "list"); !strings.Contains(out, "anna") || !strings.Contains(out, "not set") {
		t.Errorf("elenco utenti %q", out)
	}
	fail("not found", "user", "totp-off", "bruno")
	fail("is not on", "user", "totp-off", "anna")
	if _, err := os.Stat(strings.TrimSpace(ok("backup"))); err != nil {
		t.Error(err)
	}
	file := filepath.Join(t.TempDir(), "dati.jsonl")
	ok("export", file)
	fail("exists", "export", file)
	fail("already contains users", "import", file)

	for _, args := range [][]string{{"boh"}, {"user"}, {"user", "add"}, {"serve", "extra"}, {"user", "add", "x", "--boh"}} {
		if _, err := cmd(args...); !errors.Is(err, errUsage) {
			t.Errorf("%v: errore %v", args, err)
		}
	}
}

// Una richiesta rimasta aperta non deve bloccare l'arresto né farlo fallire.
func TestServeStopsWithOpenRequest(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	cfg := filepath.Join(t.TempDir(), "config.yaml")
	text := fmt.Sprintf("server: {listen: %q}\nweb: {listen: \"127.0.0.1:0\"}\ndatabase: {dsn: test.db}\n", addr)
	if err := os.WriteFile(cfg, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	for _, args := range [][]string{{"user", "add", "anna"}, {"token", "create", "anna", "mac"}} {
		out.Reset()
		if err := run(t.Context(), append(args, "--config", cfg), &out, io.Discard); err != nil {
			t.Fatal(err)
		}
	}

	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	done := make(chan error, 1)
	go func() { done <- run(ctx, []string{"serve", "--config", cfg}, io.Discard, io.Discard) }()

	var conn net.Conn
	for range 100 {
		if conn, err = net.Dial("tcp", addr); err == nil {
			break
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close()
	// Il corpo annunciato non arriva mai: la richiesta resta in corso.
	fmt.Fprintf(conn, "POST /mcp HTTP/1.1\r\nHost: %s\r\nAuthorization: Bearer %s\r\nContent-Type: application/json\r\n"+
		"Accept: application/json, text/event-stream\r\nContent-Length: 100\r\n\r\n{", addr, strings.TrimSpace(out.String()))
	time.Sleep(200 * time.Millisecond)

	stop()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("arresto con errore: %v", err)
		}
	case <-time.After(shutdownGrace + 5*time.Second):
		t.Fatal("il servizio non si arresta")
	}
}
