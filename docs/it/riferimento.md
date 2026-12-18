# Riferimento di ScribIdea

*[Read in English](../reference.md)*

## Comandi

| Comando | Effetto |
|---|---|
| `scribidea serve` | Avvia il servizio |
| `scribidea user add <utente>` | Crea un utente attivo. Opzioni: `--admin`, `--name`, `--email` |
| `scribidea user list` | Elenca gli utenti con stato e numero di note |
| `scribidea user password <utente>` | Imposta la password per l'interfaccia web e chiude le sessioni web dell'utente. La legge dal terminale o dallo standard input |
| `scribidea user totp-off <utente>` | Disattiva la verifica in due passaggi di chi ha perso sia il telefono sia i codici di recupero |
| `scribidea token create <utente> <client>` | Crea un token e lo mostra una sola volta. Opzioni: `--read-only`, `--expires 90d` |
| `scribidea token list <utente>` | Elenca i token con id, stato e ultimo utilizzo |
| `scribidea token revoke <id token>` | Revoca un token, con effetto immediato |
| `scribidea backup` | Salva tutti i dati nella cartella dei backup e mostra il percorso del file |
| `scribidea export <file>` | Scrive tutti i dati in righe JSON. Password e token sono presenti solo come hash, le chiavi della verifica in due passaggi in chiaro |
| `scribidea import <file>` | Carica un'esportazione in un database senza utenti |
| `scribidea version` | Mostra la versione |

I comandi si possono usare con il servizio in funzione. Ognuno aggiorna, se
necessario, lo schema del database.

Con il pacchetto `.deb` i comandi vanno eseguiti come utente del servizio, per
esempio `sudo -u scribidea scribidea user list`.

## Configurazione

Il file è quello indicato con `--config`, altrimenti `SCRIBIDEA_CONFIG`,
`./config.yaml` o `/etc/scribidea/config.yaml`, in quest'ordine.

| Chiave | Predefinito | Significato |
|---|---|---|
| `server.listen` | `127.0.0.1:8080` | Indirizzo e porta di ascolto |
| `server.allowed_hosts` | vuoto | Nomi host accettati oltre a localhost, senza porta. Dietro un reverse proxy va aggiunto il dominio pubblico |
| `server.behind_proxy` | `false` | Da impostare a `true` dietro un reverse proxy HTTPS: l'indirizzo del client si ricava da `X-Forwarded-For` e il cookie di sessione viaggia solo su HTTPS |
| `server.requests_per_minute` | `120` | Limite per ogni token; 0 per nessun limite. Oltre, stato 429 |
| `web.enabled` | `true` | Attiva l'interfaccia web |
| `web.listen` | `127.0.0.1:8081` | Indirizzo e porta dell'interfaccia web |
| `registration.mode` | `approval` | `approval` (su approvazione) o `open` (aperta). Valore iniziale: prevale la scelta fatta nell'interfaccia web |
| `database.driver` | `sqlite` | `sqlite`, `postgres` o `mariadb` |
| `database.dsn` | obbligatorio | File del database o connessione: vedi [Database](#database) |
| `notes.max_content_bytes` | `102400` | Dimensione massima di una nota |
| `notes.max_per_user` | `10000` | Numero massimo di note per utente, cestino compreso; 0 per nessun limite |
| `backup.dir` | `backups` | Cartella dei backup. I percorsi relativi partono dalla cartella del file di configurazione |
| `log.level` | `info` | `debug`, `info`, `warn` o `error` |

Le richieste con `Host` o `Origin` sconosciuti ricevono lo stato 403; quelle
senza un token valido lo stato 401.

## Database

| Driver | `database.dsn` |
|---|---|
| `sqlite` | Percorso del file. I percorsi relativi partono dalla cartella del file di configurazione |
| `postgres` | `postgres://utente:password@host:5432/database` |
| `mariadb` | `utente:password@tcp(host:3306)/database` |

Il database deve esistere e l'utente deve potervi creare tabelle. Le variabili
d'ambiente `SCRIBIDEA_DATABASE_DRIVER` e `SCRIBIDEA_DATABASE_DSN` prevalgono sul
file, così la password può restarne fuori. Provato con PostgreSQL 17 e MariaDB
10.11, 11.4 e 11.8; MySQL non è supportato.

I commenti nel file di configurazione mostrano come creare il database e
sostituire SQLite.

La ricerca dà gli stessi risultati sui tre database, ma non sempre nello stesso
ordine.

Per passare da un database a un altro:

1. arrestare il servizio;
2. eseguire `scribidea export dati.jsonl`;
3. indicare nella configurazione il nuovo driver e la connessione;
4. eseguire `scribidea import dati.jsonl` e riavviare il servizio.

Si conservano utenti, password, token, note, versioni e registro. Le sessioni web
no: gli utenti devono accedere di nuovo.

## Reverse proxy

Il servizio non fornisce HTTPS: per pubblicarlo su internet occorre un reverse
proxy, lasciando le due porte su `127.0.0.1`. Per esempio, con
[Caddy](https://caddyserver.com/), che ottiene da solo i certificati:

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

I client si collegano a `https://mcp.example.com/mcp`; gli utenti aprono
`https://console.example.com`. Altri proxy devono conservare l'intestazione
`Host` originale e indicare l'indirizzo del client in `X-Forwarded-For`.

## Interfaccia web

Ogni utente gestisce le proprie note, il cestino, i token, la password e la
verifica in due passaggi. Gli amministratori hanno anche queste pagine:

- **Stato**: versione, numero di utenti e note, ultime chiamate MCP, modalità di
  registrazione e backup;
- **Utenti**: creare, approvare, bloccare, eliminare e ripristinare utenti,
  cambiarne il ruolo, reimpostare password, disattivare la verifica in due
  passaggi, revocare token e leggere le note;
- **Registro**: tutte le operazioni registrate.

Nell'elenco ogni nota si può copiare negli appunti, esportare in un file `.txt` con
il titolo come nome, oppure spostare nel cestino. *Copia* richiede JavaScript e un
indirizzo con HTTPS o `localhost`: altrimenti il pulsante non compare.

Il ruolo si cambia dalla pagina dell'utente e ha effetto subito. Un
amministratore non può cambiare il proprio: ne resta così sempre almeno uno.

Il blocco di un utente interrompe subito le sue sessioni web e i suoi token.
L'eliminazione di un utente si può annullare, finché non lo si elimina per
sempre insieme alle sue note.

L'interfaccia è in italiano o in inglese, secondo la lingua del browser. Le
sessioni durano 7 giorni. L'accesso è limitato a 10 tentativi ogni 10 minuti per
ciascun indirizzo, la registrazione a 5 ogni ora.

### Verifica in due passaggi

È facoltativa: ogni utente può attivarla dalla pagina *Account*. Da quel momento,
dopo la password, l'accesso richiede un codice di 6 cifre prodotto da un'app di
autenticazione (TOTP, lo standard usato da Google Authenticator, Aegis, 2FAS e
altre). I client MCP non cambiano: continuano a usare i propri token.

All'attivazione vengono mostrati una sola volta 10 codici di recupero; ognuno
sostituisce l'app una volta. Senza telefono e senza codici, un altro
amministratore può disattivare la verifica dalla pagina dell'utente, oppure si
può usare da terminale `scribidea user totp-off`.

I codici dipendono dall'ora: l'orologio del server deve essere corretto. I codici
errati sono limitati a circa 10 ogni 30 minuti per utente e finiscono nel
registro, perché indicano che qualcuno conosce la password. Il database, i backup
e le esportazioni contengono le chiavi che generano i codici: vanno protetti.

## Backup e ripristino

Con SQLite il backup è una copia del database; con PostgreSQL e MariaDB è
un'esportazione, da caricare con `scribidea import` in un database vuoto.

Per ripristinare un backup di SQLite: arrestare il servizio, rimuovere il file del
database insieme ai file `-wal` e `-shm` accanto a esso, se presenti, e copiare
il backup al suo posto. La copia deve appartenere all'utente che esegue il
servizio. I backup vecchi non vengono eliminati automaticamente.

Con il pacchetto `.deb` dati e backup sono in `/var/lib/scribidea` e la
configurazione è `/etc/scribidea/config.yaml`. La rimozione del pacchetto, anche
con `purge`, non elimina le note.

## Strumenti MCP

L'endpoint è `/mcp`, con trasporto Streamable HTTP. L'utente si ricava sempre
dal token.

| Strumento | Parametri | Effetto |
|---|---|---|
| `save_note` | `content`, `title` (facoltativo) | Crea una nota. Senza titolo usa le prime parole del testo |
| `search_notes` | `query`, `limit` | Restituisce titoli ed estratti delle note con tutte le parole o, se non ce ne sono, con almeno una |
| `list_notes` | `limit`, `offset`, `from`, `to` | Elenca le note dalla più recente. Le date si riferiscono alla creazione, estremi inclusi |
| `get_note` | `id` | Restituisce il testo completo |
| `update_note` | `id`, `content` e/o `title` | Sostituisce il testo o il titolo. Le ultime 20 versioni si possono ripristinare dall'interfaccia web |
| `delete_note` | `id` | Sposta la nota nel cestino, da cui si può ripristinare nell'interfaccia web |

`limit` vale 20 se non indicato, al massimo 100. I token in sola lettura vedono
solo `search_notes`, `list_notes` e `get_note`.
