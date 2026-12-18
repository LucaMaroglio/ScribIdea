# ScribIdea reference

*[Leggi in italiano](it/riferimento.md)*

## Commands

| Command | Effect |
|---|---|
| `scribidea serve` | Starts the service |
| `scribidea user add <username>` | Creates an active user. Options: `--admin`, `--name`, `--email` |
| `scribidea user list` | Lists users with their status and number of notes |
| `scribidea user password <username>` | Sets the password for the web interface and closes the user's web sessions. Reads it from the terminal or from standard input |
| `scribidea user totp-off <username>` | Turns off two-step verification for a user who has lost both the phone and the recovery codes |
| `scribidea token create <username> <client>` | Creates a token and prints it once. Options: `--read-only`, `--expires 90d` |
| `scribidea token list <username>` | Lists tokens with their id, status and last use |
| `scribidea token revoke <token id>` | Revokes a token, with immediate effect |
| `scribidea backup` | Saves all the data to the backup folder and prints the path of the file |
| `scribidea export <file>` | Writes all the data as JSON lines. Passwords and tokens are included as hashes only, the keys of two-step verification in clear |
| `scribidea import <file>` | Loads an export into a database without users |
| `scribidea version` | Prints the version |

Commands can be used while the service is running. Each of them updates the
database schema if needed.

With the `.deb` package, run the commands as the service user, for example
`sudo -u scribidea scribidea user list`.

## Configuration

The file is the one given with `--config`, otherwise `SCRIBIDEA_CONFIG`,
`./config.yaml` or `/etc/scribidea/config.yaml`, in this order.

| Key | Default | Meaning |
|---|---|---|
| `server.listen` | `127.0.0.1:8080` | Listening address and port |
| `server.allowed_hosts` | empty | Host names accepted besides localhost, without port. Behind a reverse proxy, add the public domain |
| `server.behind_proxy` | `false` | Set to `true` behind an HTTPS reverse proxy: the client address comes from `X-Forwarded-For` and the session cookie is sent over HTTPS only |
| `server.requests_per_minute` | `120` | Limit for each token; 0 means no limit. Beyond it, status 429 |
| `web.enabled` | `true` | Enables the web interface |
| `web.listen` | `127.0.0.1:8081` | Address and port of the web interface |
| `registration.mode` | `approval` | `approval` or `open`. Initial value: the choice made in the web interface prevails |
| `database.driver` | `sqlite` | `sqlite`, `postgres` or `mariadb` |
| `database.dsn` | required | Database file or connection: see [Databases](#databases) |
| `notes.max_content_bytes` | `102400` | Maximum size of a note |
| `notes.max_per_user` | `10000` | Maximum number of notes for each user, trash included; 0 means no limit |
| `backup.dir` | `backups` | Backup folder. Relative paths start from the folder of the configuration file |
| `log.level` | `info` | `debug`, `info`, `warn` or `error` |

Requests with an unknown `Host` or `Origin` get status 403; requests without a
valid token get status 401.

## Databases

| Driver | `database.dsn` |
|---|---|
| `sqlite` | Path of the file. Relative paths start from the folder of the configuration file |
| `postgres` | `postgres://user:password@host:5432/database` |
| `mariadb` | `user:password@tcp(host:3306)/database` |

The database must exist and the user must be able to create tables in it. The
environment variables `SCRIBIDEA_DATABASE_DRIVER` and `SCRIBIDEA_DATABASE_DSN`
prevail over the file, so the password can be kept out of it. Tested with
PostgreSQL 17 and MariaDB 10.11, 11.4 and 11.8; MySQL is not supported.

The comments in the configuration file show how to create the database and
replace SQLite.

Search gives the same results on the three databases, but not always in the same
order.

To move from one database to another:

1. stop the service;
2. run `scribidea export data.jsonl`;
3. set the new driver and connection in the configuration;
4. run `scribidea import data.jsonl` and start the service again.

Users, passwords, tokens, notes, versions and log are kept. Web sessions are
not: users must sign in again.

## Reverse proxy

The service does not provide HTTPS: to publish it on the internet, put a reverse
proxy in front of it and leave the two ports on `127.0.0.1`. For example, with
[Caddy](https://caddyserver.com/), which obtains the certificates by itself:

```caddyfile
mcp.example.com {
	reverse_proxy 127.0.0.1:8080
}

console.example.com {
	reverse_proxy 127.0.0.1:8081
}
```

```yaml
server:
  allowed_hosts: [mcp.example.com, console.example.com]
  behind_proxy: true
```

Clients connect to `https://mcp.example.com/mcp`; users open
`https://console.example.com`. Other proxies must keep the original `Host` and
set the client address in `X-Forwarded-For`.

## Web interface

Each user manages their own notes, trash, tokens, password and two-step
verification. Administrators
also have these pages:

- **Status**: version, number of users and notes, latest MCP calls, registration
  mode and backups;
- **Users**: create, approve, block, delete and restore users, change their role,
  reset passwords, turn off two-step verification, revoke tokens and read notes;
- **Log**: all recorded operations.

In the list, each note can be copied to the clipboard, exported as a `.txt` file
named after its title, or moved to the trash. *Copy* needs JavaScript and an
address with HTTPS or `localhost`: otherwise the button is not shown.

The role is changed from the page of the user and takes effect at once.
Administrators cannot change their own role, so at least one always remains.

Blocking a user immediately stops their web sessions and tokens. Deleting a user
can be undone, until the user is deleted forever together with their notes.

The interface is in Italian or English, depending on the browser language.
Sessions last 7 days. Sign-in is limited to 10 attempts every 10 minutes for
each address, registration to 5 every hour.

### Two-step verification

It is optional: each user can turn it on from the *Account* page. Signing in then
requires, after the password, a 6-digit code from an authenticator app (TOTP, the
standard used by Google Authenticator, Aegis, 2FAS and others). MCP clients are
not affected: they keep using their tokens.

When it is turned on, 10 recovery codes are shown once; each of them replaces the
app one time. Without phone and codes, another administrator can turn off the
verification from the page of the user, or `scribidea user totp-off` can do it
from the terminal.

Codes depend on the time: the clock of the server must be right. Wrong codes are
limited to about 10 every 30 minutes for each user and are written in the log,
because they mean that someone knows the password. The database, its backups and
exports contain the keys that generate the codes: protect them.

## Backup and restore

With SQLite a backup is a copy of the database; with PostgreSQL and MariaDB it is
an export, to be loaded with `scribidea import` into an empty database.

To restore an SQLite backup, stop the service, remove the database file together with
the `-wal` and `-shm` files next to it, if present, and copy the backup in its
place. The copy must belong to the user that runs the service. Old backups are
not deleted automatically.

With the `.deb` package, data and backups are in `/var/lib/scribidea` and the
configuration is `/etc/scribidea/config.yaml`. Removing the package, even with
`purge`, does not delete the notes.

## MCP tools

The endpoint is `/mcp`, with the Streamable HTTP transport. The user is always
taken from the token.

| Tool | Parameters | Effect |
|---|---|---|
| `save_note` | `content`, `title` (optional) | Creates a note. Without a title, the first words of the text are used |
| `search_notes` | `query`, `limit` | Returns titles and excerpts of the notes with all the words or, if there are none, with at least one |
| `list_notes` | `limit`, `offset`, `from`, `to` | Lists notes, newest first. Dates refer to creation and are inclusive |
| `get_note` | `id` | Returns the full text |
| `update_note` | `id`, `content` and/or `title` | Replaces the text or the title. The last 20 versions can be restored from the web interface |
| `delete_note` | `id` | Moves the note to the trash, from which it can be restored in the web interface |

`limit` is 20 by default and at most 100. Read-only tokens only see
`search_notes`, `list_notes` and `get_note`.
