-- milestones: the "first words / first steps" lists from the tops of the
-- original source files (the quote import skipped them on purpose).
-- filled by a one-time import; new milestones are added db-first for now.
-- approx marks "~" dates, rendered "around …" in the ui.

CREATE TABLE milestones (
    id         INTEGER PRIMARY KEY,
    kid        TEXT NOT NULL CHECK (kid IN ('tom', 'louis')),
    date       TEXT NOT NULL,                   -- ISO yyyy-mm-dd
    approx     INTEGER NOT NULL DEFAULT 0,      -- "~" dates → "around …"
    text       TEXT NOT NULL,
    created_at TEXT NOT NULL
);

CREATE INDEX idx_milestones_kid_date ON milestones (kid, date);