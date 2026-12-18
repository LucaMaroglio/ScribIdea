# Contributing to ScribIdea

*[Leggi in italiano](docs/it/contribuire.md)*

You can write issues and pull requests in English or Italian.

## Reporting problems

- **Bugs and ideas:** open an [issue](https://github.com/LucaMaroglio/ScribIdea/issues/new/choose).
- **Security problems:** report them privately, as explained in [SECURITY.md](SECURITY.md).

Remove tokens, passwords and the text of your notes from logs and examples.

## Changing the code

Before a large change open an issue, to agree on the approach. Then:

1. create a branch from `main`;
2. add or update the tests for what you change;
3. run `make check`, which must pass: go vet, gofmt and tests;
4. open a pull request that explains the reason for the change.

The [README](README.md#development) explains how to run the tests on PostgreSQL
and MariaDB too: do it when you change anything about the database.

## Conventions

- No CGO: ScribIdea stays a single executable.
- Only `cmd/scribidea` knows the database implementations; the rest uses
  `store.Store`. Each database must pass the tests in `internal/store/storetest`.
- Methods on notes always require the user, who comes from the token and never
  from the parameters.
- Published migrations are not changed: add a new one.
- Tokens and the text of notes never go into the log.
- Messages of the program are in English; the web interface also has the Italian
  translation, in `internal/web/i18n.go`.
- Comments and commit messages in the project are in Italian; English is fine in
  contributions.
- Documents exist in English and Italian: update both, or say in the pull request
  that a translation is needed.

## License

Contributions are released under the [GNU GPL 3.0](LICENSE) (`GPL-3.0-only`),
like the rest of the project. Each Go file starts with the SPDX header.
