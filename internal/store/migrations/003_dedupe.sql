-- dedupe support: quotes carry a content_hash (sha256 over the normalized
-- snapshot json — date + context + lines) so POST /api/quotes?dedupe=true
-- can skip exact content duplicates, making llm-import retries safe.
-- the hash is computed in go; rows written before this column existed
-- (created as '') are backfilled on every open (a fast no-op afterwards).

ALTER TABLE quotes ADD COLUMN content_hash TEXT NOT NULL DEFAULT '';

CREATE INDEX idx_quotes_content_hash ON quotes (content_hash);