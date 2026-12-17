package store

// search: fts5 trigram search plus speaker/date filters. Queries of 3+
// characters run as fts5 MATCH (substring + tolerant to small typos, works
// for hebrew and english); shorter ones fall back to plain LIKE.

import (
	"strings"
	"unicode/utf8"
)

// Filter narrows the quote list. All fields optional; they combine.
type Filter struct {
	Speaker string // exact speaker name: quotes with ≥1 line by them
	From    string // inclusive ISO date lower bound (yyyy-mm-dd)
	To      string // inclusive ISO date upper bound (yyyy-mm-dd)
	Query   string // free text search
}

// trigrams returns the distinct 3-character substrings of s, in order.
func trigrams(s string) []string {
	r := []rune(s)
	seen := make(map[string]bool, len(r))
	var out []string
	for i := 0; i+3 <= len(r); i++ {
		t := string(r[i : i+3])
		if !seen[t] {
			seen[t] = true
			out = append(out, t)
		}
	}
	return out
}

// ftsPhrase quotes a string as an fts5 phrase, doubling embedded quotes.
func ftsPhrase(s string) string {
	return `"` + strings.ReplaceAll(s, `"`, `""`) + `"`
}

// matchQuery builds the fts5 MATCH expression for a query of 3+ characters:
// the whole phrase first, then every trigram OR'd in. The full phrase is a
// rare term, so exact substring matches rank highest via bm25 — while the
// OR'd trigrams are what make the search tolerant to small typos (a typo
// usually leaves most trigrams of the query intact).
func matchQuery(q string) string {
	terms := []string{ftsPhrase(q)}
	for _, t := range trigrams(q) {
		terms = append(terms, ftsPhrase(t))
	}
	return strings.Join(terms, " OR ")
}

// likePattern escapes a 1–2 character query into a LIKE pattern. Matched
// with ESCAPE '\' so user input can't smuggle in % or _ wildcards.
func likePattern(q string) string {
	r := strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)
	return "%" + r.Replace(q) + "%"
}

// listSQL builds the base list/count query for a filter. With a search
// query of 3+ chars it joins the fts match and orders best match first
// (bm25), otherwise newest first. cols is the select list; paging is only
// added when limit is non-nil (list, not count).
func listSQL(f Filter, cols string, limit, offset *int) (string, []any) {
	var sb strings.Builder
	var args []any
	sb.WriteString("SELECT ")
	sb.WriteString(cols)
	sb.WriteString(" FROM quotes q")
	if f.Query != "" && utf8.RuneCountInString(f.Query) >= 3 {
		sb.WriteString(` JOIN (SELECT quote_id, bm25(quotes_fts) AS rank
			FROM quotes_fts WHERE quotes_fts MATCH ?) m ON m.quote_id = q.id`)
		args = append(args, matchQuery(f.Query))
	}
	sb.WriteString(" WHERE 1=1")
	if f.Speaker != "" {
		sb.WriteString(` AND q.id IN (
			SELECT l.quote_id FROM lines l JOIN speakers sp ON sp.id = l.speaker_id
			WHERE sp.name = ?)`)
		args = append(args, f.Speaker)
	}
	if f.From != "" {
		sb.WriteString(" AND q.quote_date >= ?")
		args = append(args, f.From)
	}
	if f.To != "" {
		sb.WriteString(" AND q.quote_date <= ?")
		args = append(args, f.To)
	}
	if f.Query != "" && utf8.RuneCountInString(f.Query) < 3 {
		sb.WriteString(` AND q.id IN (
			SELECT quote_id FROM quotes_fts WHERE body LIKE ? ESCAPE '\')`)
		args = append(args, likePattern(f.Query))
	}
	if f.Query != "" && utf8.RuneCountInString(f.Query) >= 3 {
		sb.WriteString(" ORDER BY m.rank, q.quote_date DESC, q.id DESC")
	} else {
		sb.WriteString(" ORDER BY q.quote_date DESC, q.id DESC")
	}
	if limit != nil {
		sb.WriteString(" LIMIT ? OFFSET ?")
		args = append(args, *limit, *offset)
	}
	return sb.String(), args
}

// ListQuotes returns a page of quotes matching the filter, newest first
// (best match first when searching). Lines are fetched in a second query so
// pagination counts quotes, not rows.
func (s *Store) ListQuotes(f Filter, limit, offset int) ([]Quote, error) {
	query, args := listSQL(f, "id, quote_date, COALESCE(context, '')", &limit, &offset)
	rows, err := s.db.Query(query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var quotes []Quote
	for rows.Next() {
		var q Quote
		if err := rows.Scan(&q.ID, &q.Date, &q.Context); err != nil {
			return nil, err
		}
		quotes = append(quotes, q)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if len(quotes) == 0 {
		return quotes, nil
	}

	ids := make([]string, len(quotes))
	lineArgs := make([]any, len(quotes))
	for i, q := range quotes {
		ids[i] = "?"
		lineArgs[i] = q.ID
	}
	lineRows, err := s.db.Query(
		`SELECT l.quote_id, l.position, sp.name, l.text
		 FROM lines l JOIN speakers sp ON sp.id = l.speaker_id
		 WHERE l.quote_id IN (`+strings.Join(ids, ",")+`)
		 ORDER BY l.quote_id, l.position`, lineArgs...)
	if err != nil {
		return nil, err
	}
	defer lineRows.Close()
	byID := make(map[int64]*Quote, len(quotes))
	for i := range quotes {
		byID[quotes[i].ID] = &quotes[i]
	}
	for lineRows.Next() {
		var quoteID int64
		var l Line
		if err := lineRows.Scan(&quoteID, &l.Position, &l.Speaker, &l.Text); err != nil {
			return nil, err
		}
		q := byID[quoteID]
		q.Lines = append(q.Lines, l)
	}
	return quotes, lineRows.Err()
}

// CountQuotes returns how many quotes match the filter (for pagination).
func (s *Store) CountQuotes(f Filter) (int, error) {
	query, args := listSQL(f, "COUNT(*)", nil, nil)
	var n int
	if err := s.db.QueryRow(query, args...).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}

// ListMonths returns the months that have quotes, as "yyyy-mm", newest
// first — the options for the month filter dropdown.
func (s *Store) ListMonths() ([]string, error) {
	rows, err := s.db.Query(
		`SELECT DISTINCT substr(quote_date, 1, 7) FROM quotes ORDER BY 1 DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var m string
		if err := rows.Scan(&m); err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}
