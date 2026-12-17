// SPDX-FileCopyrightText: 2026 Luca Maroglio
// SPDX-License-Identifier: GPL-3.0-only

// Comando scribidea: servizio MCP e comandi di amministrazione.
package main

import (
	"bufio"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"text/tabwriter"
	"time"

	"golang.org/x/term"

	"github.com/LucaMaroglio/ScribIdea/internal/archive"
	"github.com/LucaMaroglio/ScribIdea/internal/auth"
	"github.com/LucaMaroglio/ScribIdea/internal/config"
	"github.com/LucaMaroglio/ScribIdea/internal/mcp"
	"github.com/LucaMaroglio/ScribIdea/internal/notes"
	"github.com/LucaMaroglio/ScribIdea/internal/store"
	"github.com/LucaMaroglio/ScribIdea/internal/store/mariadb"
	"github.com/LucaMaroglio/ScribIdea/internal/store/postgres"
	"github.com/LucaMaroglio/ScribIdea/internal/store/sqlite"
	"github.com/LucaMaroglio/ScribIdea/internal/web"
)

// version è impostata in compilazione dal Makefile.
var version = "dev"

const usage = `ScribIdea - personal notes for AI models, over MCP

Usage:
  scribidea serve
  scribidea user add <username> [--admin] [--name <display name>] [--email <address>]
  scribidea user list
  scribidea user password <username>         reads the password from the terminal or stdin
  scribidea user totp-off <username>         turns off two-step verification
  scribidea token create <username> <client> [--read-only] [--expires <days>d]
  scribidea token list <username>
  scribidea token revoke <token id>
  scribidea backup                           saves all the data to the backup folder
  scribidea export <file>                    writes all the data as JSON lines
  scribidea import <file>                    loads an export into an empty database
  scribidea version

Every command accepts --config <file>. Without it, the file is taken from
SCRIBIDEA_CONFIG, ./config.yaml or /etc/scribidea/config.yaml.
`

// shutdownGrace è il tempo concesso alle richieste in corso all'arresto.
const shutdownGrace = 3 * time.Second

// errUsage segnala un comando scritto in modo errato.
var errUsage = errors.New("invalid command")

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	err := run(ctx, os.Args[1:], os.Stdout, os.Stderr)
	switch {
	case err == nil:
	case errors.Is(err, errUsage):
		fmt.Fprintf(os.Stderr, "scribidea: %v\n\n%s", err, usage)
		os.Exit(2)
	default:
		fmt.Fprintln(os.Stderr, "scribidea:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) error {
	if len(args) == 0 {
		return fmt.Errorf("%w: missing command", errUsage)
	}
	name, rest := args[0], args[1:]
	if (name == "user" || name == "token") && len(rest) > 0 {
		name, rest = name+" "+rest[0], rest[1:]
	}
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	cfgPath := fs.String("config", "", "")

	switch name {
	case "help", "-h", "--help":
		fmt.Fprint(stdout, usage)
		return nil
	case "version", "--version":
		fmt.Fprintln(stdout, "scribidea", version)
		return nil

	case "serve":
		if _, err := parse(fs, rest, 0); err != nil {
			return err
		}
		return withStore(ctx, *cfgPath, stderr, func(e env) error { return serve(ctx, e) })

	case "user add":
		admin := fs.Bool("admin", false, "")
		display := fs.String("name", "", "")
		email := fs.String("email", "", "")
		pos, err := parse(fs, rest, 1)
		if err != nil {
			return err
		}
		return withStore(ctx, *cfgPath, stderr, func(e env) error {
			u, err := e.auth.AddUser(ctx, auth.CLI, auth.NewUser{Username: pos[0], DisplayName: *display, Email: *email, Admin: *admin})
			if err != nil {
				return err
			}
			fmt.Fprintf(stdout, "User %s created (%s)\n", u.Username, u.Role)
			fmt.Fprintf(stderr, "To use the web interface set a password: scribidea user password %s\n", u.Username)
			return nil
		})

	case "user list":
		if _, err := parse(fs, rest, 0); err != nil {
			return err
		}
		return withStore(ctx, *cfgPath, stderr, func(e env) error {
			list, err := e.auth.Users(ctx)
			if err != nil {
				return err
			}
			return printUsers(stdout, list)
		})

	case "user password":
		pos, err := parse(fs, rest, 1)
		if err != nil {
			return err
		}
		return withStore(ctx, *cfgPath, stderr, func(e env) error {
			u, err := e.store.UserByUsername(ctx, strings.ToLower(pos[0]))
			if errors.Is(err, store.ErrNotFound) {
				return fmt.Errorf("user %q not found", pos[0])
			}
			if err != nil {
				return err
			}
			password, err := readPassword(stderr)
			if err != nil {
				return err
			}
			if err := e.auth.SetPassword(ctx, auth.CLI, u.ID, password); err != nil {
				return err
			}
			fmt.Fprintf(stdout, "Password of %s changed\n", u.Username)
			return nil
		})

	case "user totp-off":
		pos, err := parse(fs, rest, 1)
		if err != nil {
			return err
		}
		return withStore(ctx, *cfgPath, stderr, func(e env) error {
			u, err := e.store.UserByUsername(ctx, strings.ToLower(pos[0]))
			if errors.Is(err, store.ErrNotFound) {
				return fmt.Errorf("user %q not found", pos[0])
			}
			if err != nil {
				return err
			}
			if err := e.auth.ResetTOTP(ctx, auth.CLI, u.ID); err != nil {
				return err
			}
			fmt.Fprintf(stdout, "Two-step verification of %s turned off\n", u.Username)
			return nil
		})

	case "backup":
		if _, err := parse(fs, rest, 0); err != nil {
			return err
		}
		return withStore(ctx, *cfgPath, stderr, func(e env) error {
			path, err := archive.Backup(ctx, e.store, e.cfg.Backup.Dir)
			if err != nil {
				return err
			}
			fmt.Fprintln(stdout, path)
			return nil
		})

	case "export":
		pos, err := parse(fs, rest, 1)
		if err != nil {
			return err
		}
		return withStore(ctx, *cfgPath, stderr, func(e env) error { return archive.ExportFile(ctx, e.store, pos[0]) })

	case "import":
		pos, err := parse(fs, rest, 1)
		if err != nil {
			return err
		}
		return withStore(ctx, *cfgPath, stderr, func(e env) error {
			f, err := os.Open(pos[0])
			if err != nil {
				return err
			}
			defer f.Close()
			n, err := archive.Import(ctx, e.store, f)
			if err != nil {
				return err
			}
			fmt.Fprintf(stdout, "%d items imported\n", n)
			return nil
		})

	case "token create":
		readOnly := fs.Bool("read-only", false, "")
		expires := fs.String("expires", "", "")
		pos, err := parse(fs, rest, 2)
		if err != nil {
			return err
		}
		ttl, err := parseDays(*expires)
		if err != nil {
			return err
		}
		return withStore(ctx, *cfgPath, stderr, func(e env) error {
			secret, t, err := e.auth.CreateToken(ctx, auth.CLI, auth.NewToken{Username: pos[0], Name: pos[1], ReadOnly: *readOnly, TTL: ttl})
			if err != nil {
				return err
			}
			// Solo il token va su stdout, così si può usare negli script.
			fmt.Fprintf(stderr, "Token %s created. Copy it now, it cannot be shown again:\n", t.ID)
			fmt.Fprintln(stdout, secret)
			return nil
		})

	case "token list":
		pos, err := parse(fs, rest, 1)
		if err != nil {
			return err
		}
		return withStore(ctx, *cfgPath, stderr, func(e env) error {
			list, err := e.auth.ListTokens(ctx, pos[0])
			if err != nil {
				return err
			}
			return printTokens(stdout, list)
		})

	case "token revoke":
		pos, err := parse(fs, rest, 1)
		if err != nil {
			return err
		}
		return withStore(ctx, *cfgPath, stderr, func(e env) error {
			if err := e.auth.RevokeToken(ctx, auth.CLI, "", pos[0]); err != nil {
				return err
			}
			fmt.Fprintf(stdout, "Token %s revoked\n", pos[0])
			return nil
		})
	}
	return fmt.Errorf("%w: %q", errUsage, name)
}

// readPassword chiede la password due volte senza mostrarla; se l'ingresso non
// è un terminale ne legge la prima riga.
func readPassword(stderr io.Writer) (string, error) {
	fd := int(os.Stdin.Fd())
	if !term.IsTerminal(fd) {
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && !errors.Is(err, io.EOF) {
			return "", err
		}
		return strings.TrimRight(line, "\r\n"), nil
	}
	var typed [2]string
	for i, prompt := range []string{"New password: ", "Repeat the password: "} {
		fmt.Fprint(stderr, prompt)
		b, err := term.ReadPassword(fd)
		fmt.Fprintln(stderr)
		if err != nil {
			return "", err
		}
		typed[i] = string(b)
	}
	if typed[0] != typed[1] {
		return "", errors.New("the two passwords are different")
	}
	return typed[0], nil
}

// parse accetta le opzioni anche dopo gli argomenti, a differenza del package
// flag, e controlla il numero di argomenti.
func parse(fs *flag.FlagSet, args []string, want int) ([]string, error) {
	var pos []string
	for {
		if err := fs.Parse(args); err != nil {
			return nil, fmt.Errorf("%w: %v", errUsage, err)
		}
		if fs.NArg() == 0 {
			break
		}
		pos = append(pos, fs.Arg(0))
		args = fs.Args()[1:]
	}
	if len(pos) != want {
		return nil, fmt.Errorf("%w: %s takes %d argument(s), got %d", errUsage, fs.Name(), want, len(pos))
	}
	return pos, nil
}

func parseDays(s string) (time.Duration, error) {
	if s == "" {
		return 0, nil
	}
	days, err := strconv.Atoi(strings.TrimSuffix(s, "d"))
	if err != nil || days <= 0 || days > 36500 {
		return 0, fmt.Errorf("%w: --expires must be a number of days, for example 90d", errUsage)
	}
	return time.Duration(days) * 24 * time.Hour, nil
}

type env struct {
	cfg   *config.Config
	store store.Store
	auth  *auth.Service
	log   *slog.Logger
}

// withStore carica la configurazione, apre il database aggiornandone lo schema
// ed esegue fn.
func withStore(ctx context.Context, cfgPath string, stderr io.Writer, fn func(env) error) error {
	path, err := config.Find(cfgPath)
	if err != nil {
		return err
	}
	cfg, err := config.Load(path)
	if err != nil {
		return err
	}
	var level slog.Level
	if err := level.UnmarshalText([]byte(cfg.Log.Level)); err != nil {
		return err
	}
	log := slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: level}))

	st, err := openStore(cfg.Database)
	if err != nil {
		return err
	}
	defer st.Close()
	if err := st.Migrate(ctx); err != nil {
		return fmt.Errorf("database migration: %w", err)
	}
	return fn(env{cfg: cfg, store: st, auth: auth.New(st, log, cfg.Registration.Mode), log: log})
}

// openStore è l'unico punto che conosce le implementazioni dei database.
func openStore(c config.Database) (store.Store, error) {
	switch c.Driver {
	case "sqlite":
		if err := checkOwner(c.DSN); err != nil {
			return nil, err
		}
		return sqlite.Open(c.DSN)
	case "postgres":
		return postgres.Open(c.DSN)
	case "mariadb":
		return mariadb.Open(c.DSN)
	}
	return nil, fmt.Errorf("unsupported database driver %q", c.Driver)
}

// endpoint è un server HTTP in ascolto su un proprio indirizzo.
type endpoint struct {
	name, address string
	handler       http.Handler
}

func serve(ctx context.Context, e env) error {
	calls := &mcp.CallLog{}
	svc := notes.New(e.store, e.cfg.Notes.MaxContentBytes, e.cfg.Notes.MaxPerUser)
	mux := http.NewServeMux()
	mux.Handle("/mcp", mcp.NewHandler(e.auth, svc, mcp.Options{
		Version: version, AllowedHosts: e.cfg.Server.AllowedHosts, MaxContentBytes: e.cfg.Notes.MaxContentBytes,
		RequestsPerMinute: e.cfg.Server.RequestsPerMinute, Calls: calls, Log: e.log,
	}))
	endpoints := []endpoint{{"MCP", e.cfg.Server.Listen, mux}}
	if e.cfg.Web.Enabled {
		h, err := web.NewHandler(e.store, e.auth, svc, web.Options{
			Version: version, Driver: e.cfg.Database.Driver, BackupDir: e.cfg.Backup.Dir,
			AllowedHosts: e.cfg.Server.AllowedHosts, BehindProxy: e.cfg.Server.BehindProxy,
			MaxContentBytes: e.cfg.Notes.MaxContentBytes, Calls: calls, Log: e.log,
		})
		if err != nil {
			return err
		}
		endpoints = append(endpoints, endpoint{"web", e.cfg.Web.Listen, h})
	}

	e.log.Info("ScribIdea starting", "version", version, "database", e.cfg.Database.Driver)
	var servers []*http.Server
	done := make(chan error, len(endpoints))
	// Un errore di avvio chiude anche i server già partiti.
	defer func() {
		for _, srv := range servers {
			srv.Close()
		}
	}()
	for _, ep := range endpoints {
		ln, err := net.Listen("tcp", ep.address)
		if err != nil {
			return err
		}
		if a, ok := ln.Addr().(*net.TCPAddr); ok && !a.IP.IsLoopback() && !e.cfg.Server.BehindProxy {
			e.log.Warn("listening beyond localhost without HTTPS: use a VPN or a reverse proxy", "address", a.String())
		}
		srv := &http.Server{
			Handler:           ep.handler,
			ReadHeaderTimeout: 10 * time.Second,
			ReadTimeout:       30 * time.Second,
			IdleTimeout:       2 * time.Minute,
			ErrorLog:          slog.NewLogLogger(e.log.Handler(), slog.LevelWarn),
		}
		servers = append(servers, srv)
		go func() { done <- srv.Serve(ln) }()
		e.log.Info("listening", "service", ep.name, "address", ln.Addr().String())
	}
	select {
	case err := <-done:
		return err
	case <-ctx.Done():
	}
	e.log.Info("ScribIdea stopping")
	stopCtx, cancel := context.WithTimeout(context.Background(), shutdownGrace)
	defer cancel()
	for _, srv := range servers {
		// Un client può tenere aperto un flusso senza limiti di tempo: scaduta
		// l'attesa, le connessioni rimaste si chiudono e l'arresto è regolare.
		if err := srv.Shutdown(stopCtx); err != nil && !errors.Is(err, context.DeadlineExceeded) {
			return err
		}
	}
	return nil
}

func printUsers(out io.Writer, list []store.UserInfo) error {
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "USERNAME\tROLE\tSTATUS\tNOTES\tWEB PASSWORD\tCREATED")
	for _, u := range list {
		status, password := string(u.Status), "not set"
		if u.DeletedAt != nil {
			status = "deleted"
		}
		if u.PasswordHash != "" {
			password = "set"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%d\t%s\t%s\n", u.Username, u.Role, status, u.Notes, password, date(&u.CreatedAt))
	}
	return w.Flush()
}

func printTokens(out io.Writer, list []store.Token) error {
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', 0)
	fmt.Fprintln(w, "ID\tCLIENT\tSTATUS\tACCESS\tCREATED\tEXPIRES\tLAST USED")
	for _, t := range list {
		status, access := "active", "read-only"
		if t.ExpiresAt != nil && !time.Now().Before(*t.ExpiresAt) {
			status = "expired"
		}
		if t.Revoked {
			status = "revoked"
		}
		if slices.Contains(t.Scopes, auth.ScopeWrite) {
			access = "read-write"
		}
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\t%s\t%s\n", t.ID, t.Name, status, access,
			date(&t.CreatedAt), date(t.ExpiresAt), date(t.LastUsedAt))
	}
	return w.Flush()
}

func date(t *time.Time) string {
	if t == nil {
		return "-"
	}
	return t.Local().Format("2006-01-02 15:04")
}
