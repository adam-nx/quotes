-- fts5 search index: one row per quote, trigram-tokenized so both substring
-- and small-typo matching work for hebrew and english (any query ≥ 3 chars).
-- the store keeps it in sync on create/update/delete (see internal/store).

CREATE VIRTUAL TABLE quotes_fts USING fts5(body, quote_id UNINDEXED, tokenize='trigram');

-- backfill quotes that already exist: context + speaker names + line texts.
INSERT INTO quotes_fts (quote_id, body)
SELECT q.id,
       COALESCE(q.context, '') || ' ' || COALESCE((
           SELECT group_concat(sp.name || ' ' || l.text, ' ')
           FROM lines l JOIN speakers sp ON sp.id = l.speaker_id
           WHERE l.quote_id = q.id
       ), '')
FROM quotes q;
