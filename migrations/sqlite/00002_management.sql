-- +goose Up
ALTER TABLE users ADD COLUMN deleted_at TEXT;

-- user_id è l'utente interessato, actor_id chi ha eseguito l'operazione
-- (vuoto per i comandi da terminale).
ALTER TABLE audit_log ADD COLUMN actor_id TEXT NOT NULL DEFAULT '';
UPDATE audit_log SET actor_id = user_id WHERE action LIKE 'note.%';
CREATE INDEX audit_log_created ON audit_log (created_at);

CREATE TABLE web_sessions (
    token_hash TEXT PRIMARY KEY,
    user_id    TEXT NOT NULL REFERENCES users (id) ON DELETE CASCADE,
    created_at TEXT NOT NULL,
    expires_at TEXT NOT NULL
);
CREATE INDEX web_sessions_user ON web_sessions (user_id);

CREATE TABLE settings (
    name  TEXT PRIMARY KEY,
    value TEXT NOT NULL
);

-- Versioni precedenti delle note; written_at è la data di quella versione.
CREATE TABLE note_revisions (
    id         TEXT PRIMARY KEY,
    note_id    TEXT NOT NULL REFERENCES notes (id) ON DELETE CASCADE,
    title      TEXT NOT NULL,
    content    TEXT NOT NULL,
    written_at TEXT NOT NULL
);
CREATE INDEX note_revisions_note ON note_revisions (note_id, id);

-- +goose Down
DROP TABLE note_revisions;
DROP TABLE settings;
DROP TABLE web_sessions;
DROP INDEX audit_log_created;
ALTER TABLE audit_log DROP COLUMN actor_id;
ALTER TABLE users DROP COLUMN deleted_at;
