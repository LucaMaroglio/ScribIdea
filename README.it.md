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

*[Read in English](README.md)*

🌐 **Sito:** [scribidea.com](https://scribidea.com/)

**ScribIdea** è un servizio libero, da installare sul proprio computer o
server, che archivia note testuali e le rende disponibili ai modelli AI tramite
il protocollo **MCP** (Model Context Protocol). Si chiede al modello di annotare
qualcosa; in seguito, da qualsiasi client collegato, gli si può chiedere di
cercare, leggere, modificare o cancellare quella nota.

È scritto in Go e consiste in un solo eseguibile con un database **SQLite**
incorporato: non serve installare altro. In alternativa si possono usare
**PostgreSQL** e **MariaDB**.

> **Stato:** sviluppo iniziale. Il servizio MCP e l'interfaccia web funzionano;
> non esiste ancora una versione pubblicata.

## Funzioni

- sei strumenti MCP: salvare, cercare, elencare, leggere, modificare e
  cancellare note;
- ricerca nel testo che ignora maiuscole e accenti;
- più utenti, ciascuno con accesso solo alle proprie note;
- un token personale per ogni client, anche in sola lettura o con scadenza,
  revocabile in qualsiasi momento; ne viene conservato solo l'hash;
- interfaccia web, in inglese e italiano, per scrivere e cercare note,
  ripristinarle dal cestino e gestire i token;
- le ultime 20 versioni di ogni nota, ripristinabili dall'interfaccia web;
- registrazione degli utenti, aperta o con approvazione di un amministratore;
- verifica in due passaggi (TOTP) facoltativa per l'interfaccia web;
- registro di ogni modifica a note, utenti e token;
- backup con il servizio in funzione, esportazione e importazione;
- SQLite, PostgreSQL o MariaDB, con la possibilità di spostare i dati dall'uno
  all'altro.

## Avvio rapido

Per compilare serve [Go](https://go.dev/dl/) 1.26 o successivo.

```bash
git clone https://github.com/LucaMaroglio/ScribIdea.git
cd ScribIdea
make build
cp config.example.yaml config.yaml
```

Creare il primo amministratore e avviare il servizio:

```bash
./bin/scribidea user add anna --admin
./bin/scribidea user password anna
./bin/scribidea serve
```

Aprire <http://127.0.0.1:8081>, accedere e creare un token per il proprio client
dalla pagina *Token*. Il token viene mostrato una sola volta. In alternativa, da
terminale: `./bin/scribidea token create anna claude-code`.

Collegare Claude Code, sostituendo `<token>`:

```bash
claude mcp add --transport http --scope user scribidea http://127.0.0.1:8080/mcp \
  --header "Authorization: Bearer <token>"
```

Gli altri client MCP richiedono lo stesso indirizzo e la stessa intestazione
`Authorization`.

Su Debian e Ubuntu si può creare un pacchetto con `make deb` e installare da
`dist/` il file per la propria architettura. Contiene anche il servizio systemd
e usa SQLite; i commenti in `/etc/scribidea/config.yaml` spiegano come cambiare
database.

In [packaging/compose](packaging/compose) ci sono due file Compose, con
PostgreSQL e con MariaDB. Le prime righe di ciascuno spiegano come avviarlo.

Comandi, configurazione e strumenti sono descritti nel
[riferimento](docs/it/riferimento.md).

## Sicurezza

Il servizio ascolta su `127.0.0.1` e non fornisce HTTPS. Per raggiungerlo da
altre macchine occorre un
[reverse proxy con HTTPS](docs/it/riferimento.md#reverse-proxy) o una VPN. Le
note non sono cifrate: vanno protetti il disco e i backup.

Gli amministratori possono leggere le note degli altri utenti, ma non
modificarle. Ogni consultazione viene scritta nel registro e l'interessato la
vede nella propria pagina *Account*.

## Sviluppo

```bash
make check   # go vet, gofmt e test
make linux   # eseguibili Linux per amd64 e arm64, in dist/
make deb     # pacchetti .deb, in dist/
```

I test su PostgreSQL e MariaDB vengono saltati, se queste variabili non indicano
un server in cui l'utente può creare schemi o database:

```bash
export SCRIBIDEA_TEST_POSTGRES='postgres://postgres:password@127.0.0.1:5432/postgres'
export SCRIBIDEA_TEST_MARIADB='root:password@tcp(127.0.0.1:3306)/'
```

## Licenza

ScribIdea è software libero, distribuito con licenza
[GNU GPL 3.0](LICENSE) (`GPL-3.0-only`).

© 2026 Luca Maroglio
