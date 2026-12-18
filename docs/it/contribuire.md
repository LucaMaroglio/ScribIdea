# Contribuire a ScribIdea

*[Read in English](../../CONTRIBUTING.md)*

Issue e pull request si possono scrivere in italiano o in inglese.

## Segnalare problemi

- **Errori e idee:** aprire una [issue](https://github.com/LucaMaroglio/ScribIdea/issues/new/choose).
- **Problemi di sicurezza:** segnalarli in privato, come spiegato in
  [SECURITY.md](../../SECURITY.md#sicurezza).

Togliere da log ed esempi token, password e testo delle note.

## Modificare il codice

Prima di una modifica estesa aprire una issue, per concordare l'approccio. Poi:

1. creare un branch da `main`;
2. aggiungere o aggiornare i test per ciò che si modifica;
3. eseguire `make check`, che deve riuscire: go vet, gofmt e test;
4. aprire una pull request che spieghi il motivo della modifica.

Il [README](../../README.it.md#sviluppo) spiega come eseguire i test anche su
PostgreSQL e MariaDB: è necessario quando si modifica qualcosa che riguarda il
database.

## Convenzioni

- Nessun CGO: ScribIdea resta un solo eseguibile.
- Solo `cmd/scribidea` conosce le implementazioni dei database; il resto usa
  `store.Store`. Ogni database deve superare i test di `internal/store/storetest`.
- I metodi sulle note richiedono sempre l'utente, che si ricava dal token e mai dai
  parametri.
- Le migrazioni pubblicate non si modificano: se ne aggiunge una nuova.
- Token e testo delle note non finiscono mai nel log.
- I messaggi del programma sono in inglese; l'interfaccia web ha anche la traduzione
  italiana, in `internal/web/i18n.go`.
- Commenti e messaggi di commit del progetto sono in italiano; nei contributi va
  bene anche l'inglese.
- I documenti esistono in inglese e in italiano: aggiornarli entrambi, oppure
  indicare nella pull request che serve una traduzione.

## Licenza

I contributi sono distribuiti con licenza [GNU GPL 3.0](../../LICENSE)
(`GPL-3.0-only`), come il resto del progetto. Ogni file Go inizia con
l'intestazione SPDX.
