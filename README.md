<p align="center">
    <img src="icons/ScribIdea-LogoLight.svg#gh-light-mode-only" height="220" width="238" alt="ScribIdea"/>
    <img src="icons/ScribIdea-LogoDark.svg#gh-dark-mode-only" height="220" width="238" alt="ScribIdea"/>
</p>

<div align="center">

[![Release](https://img.shields.io/github/v/release/LucaMaroglio/ScribIdea?style=flat&color=orange)](https://github.com/LucaMaroglio/ScribIdea/releases)
[![Last Commit](https://img.shields.io/github/last-commit/LucaMaroglio/ScribIdea?style=flat&color=green)](https://github.com/LucaMaroglio/ScribIdea/commits/main)
[![Downloads](https://img.shields.io/github/downloads/LucaMaroglio/ScribIdea/total?style=flat&color=yellow)](https://github.com/LucaMaroglio/ScribIdea/releases)
[![License](https://img.shields.io/github/license/LucaMaroglio/ScribIdea?style=flat&color=red)](LICENSE)
</div>

# ScribIdea

*[Leggi in italiano](README.it.md)*

🌐 **Website:** [scribidea.com](https://scribidea.com/)

**ScribIdea** is a free, self-hosted service that stores text notes and makes
them available to AI models through the **MCP** protocol (Model Context
Protocol). Ask your model to write something down; later, from any connected
client, ask it to find, read, change or delete that note.

It is written in Go and consists of a single executable with an embedded
**SQLite** database: there is nothing else to install. **PostgreSQL** and
**MariaDB** are available as alternatives.

> **Latest version:** 0.1.0, the first public one:
> [release notes](docs/releases/0.1.0.md).

## Features

- six MCP tools: save, search, list, read, update and delete notes;
- full-text search that ignores case and accents;
- several users, each with access to their own notes only;
- one personal token per client, optionally read-only or with an expiry date,
  revocable at any time; only its hash is stored;
- web interface, in English and Italian, to write, search, copy and export notes,
  restore them from the trash and manage tokens;
- the last 20 versions of each note, restorable from the web interface;
- user registration, open or subject to approval by an administrator;
- optional two-step verification (TOTP) for the web interface;
- log of every change to notes, users and tokens;
- backup while the service is running, export and import;
- SQLite, PostgreSQL or MariaDB, with a way to move the data between them.

## Installation on Debian and Ubuntu

Download the package from the
[releases page](https://github.com/LucaMaroglio/ScribIdea/releases), install it
and create the first administrator:

```bash
curl -fLO "https://github.com/LucaMaroglio/ScribIdea/releases/download/v0.1.0/scribidea_0.1.0_$(dpkg --print-architecture).deb"
sudo apt install "./scribidea_0.1.0_$(dpkg --print-architecture).deb"
sudo -u scribidea scribidea user add anna --admin
sudo -u scribidea scribidea user password anna
```

The package includes a systemd service and uses SQLite; the comments in
`/etc/scribidea/config.yaml` explain how to change database. Open
<http://127.0.0.1:8081> on that machine, then [connect a client](#connect-a-client).

## Containers

[packaging/compose](packaging/compose) contains two Compose files, with
PostgreSQL and with MariaDB. The first lines of each explain how to start it.

## Building from source

Building requires [Go](https://go.dev/dl/) 1.26 or later.

```bash
git clone https://github.com/LucaMaroglio/ScribIdea.git
cd ScribIdea
make build
cp config.example.yaml config.yaml
```

Create the first administrator and start the service:

```bash
./bin/scribidea user add anna --admin
./bin/scribidea user password anna
./bin/scribidea serve
```

## Connect a client

Open <http://127.0.0.1:8081>, sign in and create a token for your client from
the *Tokens* page. The token is shown only once. The same can be done from the
terminal with `scribidea token create anna claude-code`.

Connect Claude Code, replacing `<token>`:

```bash
claude mcp add --transport http --scope user scribidea http://127.0.0.1:8080/mcp \
  --header "Authorization: Bearer <token>"
```

Other MCP clients need the same address and the same `Authorization` header.

Commands, configuration and tools are described in the
[reference](docs/reference.md).

## Security

The service listens on `127.0.0.1` and does not provide HTTPS. To reach it from
other machines use a [reverse proxy with HTTPS](docs/reference.md#reverse-proxy)
or a VPN. Notes are stored unencrypted: protect the disk and the backups.

Administrators can read the notes of other users, but not change them. Every
access is recorded in the log, and the owner sees it on their *Account* page.

## Development

```bash
make check   # go vet, gofmt and tests
make linux   # Linux executables for amd64 and arm64, in dist/
make deb     # .deb packages, in dist/
```

The tests on PostgreSQL and MariaDB are skipped unless these variables point to
a server where the user can create schemas or databases:

```bash
export SCRIBIDEA_TEST_POSTGRES='postgres://postgres:password@127.0.0.1:5432/postgres'
export SCRIBIDEA_TEST_MARIADB='root:password@tcp(127.0.0.1:3306)/'
```

## License

ScribIdea is free software, released under the
[GNU GPL 3.0](LICENSE) (`GPL-3.0-only`).

© 2026 Luca Maroglio
