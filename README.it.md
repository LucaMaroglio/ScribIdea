<p align="center">
    <img src="icons/ScribIdea.png" height="200" width="200" alt="ScribIdea"/>
</p>

<div align="center">

[![Release](https://img.shields.io/github/v/release/LucaMaroglio/ScribIdea?style=flat&color=orange)](https://github.com/LucaMaroglio/ScribIdea/releases)
[![Last Commit](https://img.shields.io/github/last-commit/LucaMaroglio/ScribIdea?style=flat&color=green)](https://github.com/LucaMaroglio/ScribIdea/commits/main)
[![Downloads](https://img.shields.io/github/downloads/LucaMaroglio/ScribIdea/total?style=flat&color=yellow)](https://github.com/LucaMaroglio/ScribIdea/releases)
[![License](https://img.shields.io/github/license/LucaMaroglio/ScribIdea?style=flat&color=red)](LICENSE)
</div>

# ScribIdea

*[Read in English](README.md)*

🌐 **Sito:** [scribidea.com](https://scribidea.com/)

**ScribIdea** è un servizio libero, da installare sul proprio computer o
server, che archivia note testuali e le rende disponibili ai modelli AI tramite
il protocollo **MCP** (Model Context Protocol). Si chiede al modello di annotare
qualcosa; in seguito, da qualsiasi client collegato, gli si può chiedere di
cercare, leggere, modificare o cancellare quella nota.

È scritto in Go e consiste in un solo eseguibile con un database **SQLite**
incorporato: non serve installare altro.

> **Stato:** sviluppo iniziale. Il nucleo locale funziona; non esiste ancora un
> pacchetto pronto da installare.

## Funzioni

- sei strumenti MCP: salvare, cercare, elencare, leggere, modificare e
  cancellare note;
- ricerca nel testo che ignora maiuscole e accenti;
- più utenti, ciascuno con accesso solo alle proprie note;
- un token personale per ogni client, anche in sola lettura o con scadenza,
  revocabile in qualsiasi momento; ne viene conservato solo l'hash;
- registro di ogni modifica a note, utenti e token.

Previsti: interfaccia web, registrazione degli utenti, pacchetto `.deb`,
PostgreSQL e MariaDB, Docker Compose.

## Avvio rapido

Per compilare serve [Go](https://go.dev/dl/) 1.26 o successivo.

```bash
git clone https://github.com/LucaMaroglio/ScribIdea.git
cd ScribIdea
make build
cp config.example.yaml config.yaml
```

Creare un utente e un token per il proprio client. Il token viene mostrato una
sola volta:

```bash
./bin/scribidea user add anna --admin
./bin/scribidea token create anna claude-code
```

Avviare il servizio:

```bash
./bin/scribidea serve
```

Collegare Claude Code, sostituendo `<token>`:

```bash
claude mcp add --transport http --scope user scribidea http://127.0.0.1:8080/mcp \
  --header "Authorization: Bearer <token>"
```

Gli altri client MCP richiedono lo stesso indirizzo e la stessa intestazione
`Authorization`.

Comandi, configurazione e strumenti sono descritti nel
[riferimento](docs/it/riferimento.md).

## Sicurezza

Il servizio ascolta su `127.0.0.1` e non fornisce HTTPS. Per raggiungerlo da
altre macchine occorre una VPN o un reverse proxy con HTTPS. Le note non sono
cifrate: vanno protetti il disco e i backup.

## Sviluppo

```bash
make check   # go vet, gofmt e test
make linux   # eseguibili Linux per amd64 e arm64, in dist/
```

## Licenza

ScribIdea è software libero, distribuito con licenza
[GNU GPL 3.0](LICENSE) (`GPL-3.0-only`).

© 2026 Luca Maroglio
