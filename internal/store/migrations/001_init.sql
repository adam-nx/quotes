-- initial schema: speakers, quotes, lines, revisions

CREATE TABLE speakers (
    id         INTEGER PRIMARY KEY,
    name       TEXT NOT NULL UNIQUE,
    created_at TEXT NOT NULL
);

CREATE TABLE quotes (
    id         INTEGER PRIMARY KEY,
    quote_date TEXT NOT NULL,             -- ISO yyyy-mm-dd (the date it was said)
    context    TEXT,                      -- e.g. "(משחקים רמיקוב)"
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL
);

CREATE INDEX idx_quotes_date ON quotes (quote_date);

CREATE TABLE lines (
    id         INTEGER PRIMARY KEY,
    quote_id   INTEGER NOT NULL REFERENCES quotes (id) ON DELETE CASCADE,
    position   INTEGER NOT NULL,
    speaker_id INTEGER NOT NULL REFERENCES speakers (id),
    text       TEXT NOT NULL,
    UNIQUE (quote_id, position)
);

CREATE INDEX idx_lines_quote ON lines (quote_id);

-- history/diff log. quote_id has no FK on purpose: revisions must survive
-- quote deletion (that is what makes deletes recoverable).
CREATE TABLE revisions (
    id          INTEGER PRIMARY KEY,
    quote_id    INTEGER,
    kind        TEXT NOT NULL CHECK (kind IN ('create', 'update', 'delete')),
    user        TEXT NOT NULL,
    before_json TEXT,                     -- null on create
    after_json  TEXT,                     -- null on delete
    changed_at  TEXT NOT NULL
);

CREATE INDEX idx_revisions_quote ON revisions (quote_id, changed_at);
