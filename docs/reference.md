# ScribIdea reference

*[Leggi in italiano](it/riferimento.md)*

## Commands

| Command | Effect |
|---|---|
| `scribidea serve` | Starts the service |
| `scribidea user add <username>` | Creates an active user. Options: `--admin`, `--name`, `--email` |
| `scribidea token create <username> <client>` | Creates a token and prints it once. Options: `--read-only`, `--expires 90d` |
| `scribidea token list <username>` | Lists tokens with their id, status and last use |
| `scribidea token revoke <token id>` | Revokes a token, with immediate effect |
| `scribidea version` | Prints the version |

Commands can be used while the service is running. Each of them updates the
database schema if needed.

## Configuration

The file is the one given with `--config`, otherwise `SCRIBIDEA_CONFIG`,
`./config.yaml` or `/etc/scribidea/config.yaml`, in this order.

| Key | Default | Meaning |
|---|---|---|
| `server.listen` | `127.0.0.1:8080` | Listening address and port |
| `server.allowed_hosts` | empty | Host names accepted besides localhost, without port. Behind a reverse proxy, add the public domain |
| `database.driver` | `sqlite` | Only `sqlite` for now |
| `database.dsn` | required | Database file. Relative paths start from the folder of the configuration file |
| `notes.max_content_bytes` | `102400` | Maximum size of a note |
| `log.level` | `info` | `debug`, `info`, `warn` or `error` |

Requests with an unknown `Host` or `Origin` get status 403; requests without a
valid token get status 401.

## MCP tools

The endpoint is `/mcp`, with the Streamable HTTP transport. The user is always
taken from the token.

| Tool | Parameters | Effect |
|---|---|---|
| `save_note` | `content`, `title` (optional) | Creates a note. Without a title, the first words of the text are used |
| `search_notes` | `query`, `limit` | Returns titles and excerpts of the notes with all the words or, if there are none, with at least one |
| `list_notes` | `limit`, `offset`, `from`, `to` | Lists notes, newest first. Dates refer to creation and are inclusive |
| `get_note` | `id` | Returns the full text |
| `update_note` | `id`, `content` and/or `title` | Replaces the text or the title. The previous version is not kept |
| `delete_note` | `id` | Deletes the note. It stays in the database, but there is no command to restore it yet |

`limit` is 20 by default and at most 100. Read-only tokens only see
`search_notes`, `list_notes` and `get_note`.
