-- +goose Up
-- utf8mb4_nopad_bin: confronto esatto, senza ignorare maiuscole, accenti o
-- spazi finali, come negli altri database.
CREATE TABLE users (
    id            VARCHAR(64) PRIMARY KEY,
    username      VARCHAR(64) NOT NULL UNIQUE,
    display_name  TEXT NOT NULL,
    email         TEXT NOT NULL,
    role          VARCHAR(16) NOT NULL CHECK (role IN ('admin', 'user')),
    status        VARCHAR(16) NOT NULL CHECK (status IN ('pending', 'active', 'blocked')),
    password_hash TEXT NOT NULL,
    created_at    DATETIME(3) NOT NULL,
    approved_at   DATETIME(3),
    deleted_at    DATETIME(3)
) ENGINE = InnoDB DEFAULT CHARSET = utf8mb4 COLLATE = utf8mb4_nopad_bin;

CREATE TABLE api_tokens (
    id           VARCHAR(64) PRIMARY KEY,
    user_id      VARCHAR(64) NOT NULL,
    name         TEXT NOT NULL,
    token_hash   VARCHAR(128) NOT NULL UNIQUE,
    scopes       TEXT NOT NULL,
    created_at   DATETIME(3) NOT NULL,
    expires_at   DATETIME(3),
    last_used_at DATETIME(3),
    revoked      BOOLEAN NOT NULL DEFAULT FALSE,
    FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE
) ENGINE = InnoDB DEFAULT CHARSET = utf8mb4 COLLATE = utf8mb4_nopad_bin;

-- search è scritta dal servizio, con le parole già normalizzate.
CREATE TABLE notes (
    id         VARCHAR(64) PRIMARY KEY,
    user_id    VARCHAR(64) NOT NULL,
    title      TEXT NOT NULL,
    content    LONGTEXT NOT NULL,
    source     TEXT NOT NULL,
    created_at DATETIME(3) NOT NULL,
    updated_at DATETIME(3) NOT NULL,
    deleted_at DATETIME(3),
    search     LONGTEXT NOT NULL,
    INDEX notes_user_created (user_id, created_at),
    FULLTEXT INDEX notes_search (search),
    FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE
) ENGINE = InnoDB DEFAULT CHARSET = utf8mb4 COLLATE = utf8mb4_nopad_bin;

-- Versioni precedenti delle note; written_at è la data di quella versione.
CREATE TABLE note_revisions (
    id         VARCHAR(64) PRIMARY KEY,
    note_id    VARCHAR(64) NOT NULL,
    title      TEXT NOT NULL,
    content    LONGTEXT NOT NULL,
    written_at DATETIME(3) NOT NULL,
    INDEX note_revisions_note (note_id, id),
    FOREIGN KEY (note_id) REFERENCES notes (id) ON DELETE CASCADE
) ENGINE = InnoDB DEFAULT CHARSET = utf8mb4 COLLATE = utf8mb4_nopad_bin;

-- Nessuna chiave esterna: il registro sopravvive all'eliminazione dell'utente.
CREATE TABLE audit_log (
    id         VARCHAR(64) PRIMARY KEY,
    user_id    VARCHAR(64) NOT NULL,
    actor_id   VARCHAR(64) NOT NULL,
    action     VARCHAR(64) NOT NULL,
    target_id  TEXT NOT NULL,
    client     TEXT NOT NULL,
    created_at DATETIME(3) NOT NULL,
    INDEX audit_log_user (user_id, created_at),
    INDEX audit_log_created (created_at)
) ENGINE = InnoDB DEFAULT CHARSET = utf8mb4 COLLATE = utf8mb4_nopad_bin;

CREATE TABLE web_sessions (
    token_hash VARCHAR(128) PRIMARY KEY,
    user_id    VARCHAR(64) NOT NULL,
    created_at DATETIME(3) NOT NULL,
    expires_at DATETIME(3) NOT NULL,
    FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE
) ENGINE = InnoDB DEFAULT CHARSET = utf8mb4 COLLATE = utf8mb4_nopad_bin;

CREATE TABLE settings (
    name  VARCHAR(128) PRIMARY KEY,
    value TEXT NOT NULL
) ENGINE = InnoDB DEFAULT CHARSET = utf8mb4 COLLATE = utf8mb4_nopad_bin;

-- Ogni transazione blocca questa riga: le scritture avvengono una alla volta,
-- come in SQLite.
CREATE TABLE tx_lock (id INTEGER PRIMARY KEY) ENGINE = InnoDB;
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
