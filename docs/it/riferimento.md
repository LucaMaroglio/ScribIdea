# Riferimento di ScribIdea

*[Read in English](../reference.md)*

## Comandi

| Comando | Effetto |
|---|---|
| `scribidea serve` | Avvia il servizio |
| `scribidea user add <utente>` | Crea un utente attivo. Opzioni: `--admin`, `--name`, `--email` |
| `scribidea token create <utente> <client>` | Crea un token e lo mostra una sola volta. Opzioni: `--read-only`, `--expires 90d` |
| `scribidea token list <utente>` | Elenca i token con id, stato e ultimo utilizzo |
| `scribidea token revoke <id token>` | Revoca un token, con effetto immediato |
| `scribidea version` | Mostra la versione |

I comandi si possono usare con il servizio in funzione. Ognuno aggiorna, se
necessario, lo schema del database.

## Configurazione

Il file è quello indicato con `--config`, altrimenti `SCRIBIDEA_CONFIG`,
`./config.yaml` o `/etc/scribidea/config.yaml`, in quest'ordine.

| Chiave | Predefinito | Significato |
|---|---|---|
| `server.listen` | `127.0.0.1:8080` | Indirizzo e porta di ascolto |
| `server.allowed_hosts` | vuoto | Nomi host accettati oltre a localhost, senza porta. Dietro un reverse proxy va aggiunto il dominio pubblico |
| `database.driver` | `sqlite` | Per ora solo `sqlite` |
| `database.dsn` | obbligatorio | File del database. I percorsi relativi partono dalla cartella del file di configurazione |
| `notes.max_content_bytes` | `102400` | Dimensione massima di una nota |
| `log.level` | `info` | `debug`, `info`, `warn` o `error` |

Le richieste con `Host` o `Origin` sconosciuti ricevono lo stato 403; quelle
senza un token valido lo stato 401.

## Strumenti MCP

L'endpoint è `/mcp`, con trasporto Streamable HTTP. L'utente si ricava sempre
dal token.

| Strumento | Parametri | Effetto |
|---|---|---|
| `save_note` | `content`, `title` (facoltativo) | Crea una nota. Senza titolo usa le prime parole del testo |
| `search_notes` | `query`, `limit` | Restituisce titoli ed estratti delle note con tutte le parole o, se non ce ne sono, con almeno una |
| `list_notes` | `limit`, `offset`, `from`, `to` | Elenca le note dalla più recente. Le date si riferiscono alla creazione, estremi inclusi |
| `get_note` | `id` | Restituisce il testo completo |
| `update_note` | `id`, `content` e/o `title` | Sostituisce il testo o il titolo. La versione precedente non viene conservata |
| `delete_note` | `id` | Cancella la nota. Resta nel database, ma non esiste ancora un comando per ripristinarla |

`limit` vale 20 se non indicato, al massimo 100. I token in sola lettura vedono
solo `search_notes`, `list_notes` e `get_note`.
