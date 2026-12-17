-- +goose Up
-- COLLATE "C": ordine per codice dei caratteri, uguale su ogni server.
CREATE TABLE users (
    id            TEXT COLLATE "C" PRIMARY KEY,
    username      TEXT COLLATE "C" NOT NULL UNIQUE,
    display_name  TEXT NOT NULL DEFAULT '',
    email         TEXT NOT NULL DEFAULT '',
    role          TEXT NOT NULL CHECK (role IN ('admin', 'user')),
    status        TEXT NOT NULL CHECK (status IN ('pending', 'active', 'blocked')),
    password_hash TEXT NOT NULL DEFAULT '',
    created_at    TIMESTAMPTZ(3) NOT NULL,
    approved_at   TIMESTAMPTZ(3),
    deleted_at    TIMESTAMPTZ(3)
);

CREATE TABLE api_tokens (
    id           TEXT COLLATE "C" PRIMARY KEY,
    user_id      TEXT COLLATE "C" NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    name         TEXT NOT NULL,
    token_hash   TEXT COLLATE "C" NOT NULL UNIQUE,
    scopes       TEXT NOT NULL,
    created_at   TIMESTAMPTZ(3) NOT NULL,
    expires_at   TIMESTAMPTZ(3),
    last_used_at TIMESTAMPTZ(3),
    revoked      BOOLEAN NOT NULL DEFAULT FALSE
);
CREATE INDEX api_tokens_user ON api_tokens (user_id);

-- search è scritta dal servizio, con le parole già normalizzate.
CREATE TABLE notes (
    id         TEXT COLLATE "C" PRIMARY KEY,
    user_id    TEXT COLLATE "C" NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    title      TEXT NOT NULL,
    content    TEXT NOT NULL,
    source     TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ(3) NOT NULL,
    updated_at TIMESTAMPTZ(3) NOT NULL,
    deleted_at TIMESTAMPTZ(3),
    search     TSVECTOR NOT NULL
);
CREATE INDEX notes_user_created ON notes (user_id, created_at);
CREATE INDEX notes_search ON notes USING GIN (search);

-- Versioni precedenti delle note; written_at è la data di quella versione.
CREATE TABLE note_revisions (
    id         TEXT COLLATE "C" PRIMARY KEY,
    note_id    TEXT COLLATE "C" NOT NULL REFERENCES notes (id) ON DELETE CASCADE,
    title      TEXT NOT NULL,
    content    TEXT NOT NULL,
    written_at TIMESTAMPTZ(3) NOT NULL
);
CREATE INDEX note_revisions_note ON note_revisions (note_id, id);

-- Nessuna chiave esterna: il registro sopravvive all'eliminazione dell'utente.
CREATE TABLE audit_log (
    id         TEXT COLLATE "C" PRIMARY KEY,
    user_id    TEXT COLLATE "C" NOT NULL,
    actor_id   TEXT COLLATE "C" NOT NULL DEFAULT '',
    action     TEXT NOT NULL,
    target_id  TEXT NOT NULL DEFAULT '',
    client     TEXT NOT NULL DEFAULT '',
    created_at TIMESTAMPTZ(3) NOT NULL
);
CREATE INDEX audit_log_user ON audit_log (user_id, created_at);
CREATE INDEX audit_log_created ON audit_log (created_at);

CREATE TABLE web_sessions (
    token_hash TEXT COLLATE "C" PRIMARY KEY,
    user_id    TEXT COLLATE "C" NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at TIMESTAMPTZ(3) NOT NULL,
    expires_at TIMESTAMPTZ(3) NOT NULL
);
CREATE INDEX web_sessions_user ON web_sessions (user_id);

CREATE TABLE settings (
    name  TEXT COLLATE "C" PRIMARY KEY,
    value TEXT NOT NULL
);

-- Ogni transazione blocca questa riga: le scritture avvengono una alla volta,
-- come in SQLite.
CREATE TABLE tx_lock (id INTEGER PRIMARY KEY);
INSERT INTO tx_lock VALUES (1);

-- +goose Down
DROP TABLE tx_lock;
DROP TABLE settings;
DROP TABLE web_sessions;
DROP TABLE audit_log;
DROP TABLE note_revisions;
DROP TABLE notes;
DROP TABLE api_tokens;
DROP TABLE users;
