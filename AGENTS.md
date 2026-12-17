# quotes — agents guide

a small family web app to store funny quotes from the kids (tom + louis).
hebrew+english mixed content, works on mobile and desktop, deployed to
coolify at **https://quotes.adam-nx.uk/** (lan/tailnet only — no public
exposure). this file is the operating manual for anyone (human or agent)
working on the repo: durable facts, internals and gotchas collected while
building and running the app. **new work is planned in `plan.md`.**

## baseline decisions (all implemented)

| topic | decision |
|---|---|
| backend | **go** — stdlib `net/http` (go 1.22+ pattern routing), `html/template` |
| sqlite driver | `modernc.org/sqlite` — pure go, no cgo → static binary, fts5 included |
| frontend | htmx, vendored locally and embedded (no cdn dependency at runtime) |
| css | hand-rolled, small, system-ui fonts, warm neutral palette, mobile-first single column |
| markdown | **goldmark** (gfm) — renders the embedded `qa-report.md` for `/qa`; html escaped, no raw html pass-through |
| quote structure | structured: date + optional context (the `(משחקים רמיקוב)` line) + ordered lines of (speaker, text) |
| speakers | pick from existing list; add-a-new-speaker inline (auto-created by the api too) |
| auth | none — domain is inside the private vpn. no passwords. |
| users | fixed list: **adam**, **natalie**. a "who's adding?" picker in the navbar, persisted in a cookie, stamped on every change |
| change history | every create/update/delete records user + timestamp + before/after content |
| api | for curl/scripts + bulk import. no auth (vpn-only is the boundary). |
| deployment | coolify app on thinkcentre, behind the existing traefik + letsencrypt (cloudflare dns-01) proxy |

## repo layout

```
cmd/quotes/main.go        — server, routes
internal/store/           — open/migrate db, all queries, fts, dedupe hash
internal/web/             — handlers, templates (go:embed)
static/                   — embed.go, style.css, app.js, htmx.min.js (go:embed)
qareport.go               — root package: //go:embed of qa-report.md (embed patterns
                           can't reach above their file's dir, so only the root
                           package can embed a root-level doc)
Dockerfile
AGENTS.md  plan.md  README.md
```

## toolchain & commands (this host)

- go lives at `~/sdk/go/bin` (go 1.27.5) and is **not on the default path**:
  prefix commands with `export PATH=$HOME/sdk/go/bin:$PATH`.
- build: `go build ./...` · tests: `go test ./... -count=1` · fmt check:
  `gofmt -l .` · vet: `go vet ./...`.

## running locally & cleanup discipline

- **dev server port: pick a free one in a high range** — never a fixed
  port. `8080` is taken on this host by another service, and the old fixed
  choice (`8099`) bit us twice: a leftover server collided during a smoke
  test, and with several agents on the repo another agent's live dev
  server held `8099` while the flagged-index smoke ran — the seeds went
  into **their** db and its id-1 quote had to be restored by hand. so:
  1. pick a random port in **8123–8999**: `shuf -i 8123-8999 -n 1`
  2. verify it's free: `ss -ltnp | grep <port>` — empty output means free
  3. run with `PORT=<port>` and a fresh db (`/tmp/opencode/quotes-*.db`)
  and always **kill the server + remove its temp db before ending a
  session** (`go run` leaves a child binary behind, kill that too).
  before curling a dev port, verify the responder is *yours*
  (`ls -l /proc/<pid>/exe`), and never kill a dev pid you didn't verify
  by exe path.
- run locally: `QUOTES_DB=/tmp/opencode/quotes-dev.db PORT=<picked> go run ./cmd/quotes`
  (db file defaults to `./quotes.db`).
- smoke: `curl -s localhost:<picked>/healthz`, create via form post to
  `/quotes/new`, watch the redirect to `/quotes/{id}`.
- keep `/tmp/opencode` clean of stale `quotes-*` files, temp dbs and binaries.

## data model & db files

```sql
speakers  (id, name unique not null, created_at)
quotes    (id, quote_date -- ISO yyyy-mm-dd, the date it was said
           context text null,          -- e.g. "(משחקים רמיקוב)"
           content_hash,               -- sha256 over normalized snapshot json
           created_at, updated_at)
lines     (id, quote_id → quotes, position, speaker_id → speakers, text)
revisions (id, quote_id → quotes, kind -- create|update|delete
           user, before_json, after_json, changed_at)
milestones(id, kid -- CHECK 'tom'|'louis', date -- ISO yyyy-mm-dd
           approx -- int flag: "~" dates → ~-prefixed dateFmt, text, created_at)
           -- from the source-file headers, one-time import (plan.md item 2)
```

- **db location**: single sqlite file at `/data/quotes.db` inside the
  container = **`~/Dropbox/quotes/quotes.db`** on the host (persistent
  storage bind, see deployment). dropbox is installed and syncing on this
  host, so every write is backed up with zero extra tooling — that is the
  backup story; restic-style history not needed, dropbox keeps its own file
  history.
- **journal mode: not wal** — dropbox syncs the db file directly, and a wal
  sidecar could sync out of order and corrupt the cloud copy. default rollback
  journal leaves one consistent `.sqlite` file on disk at all times (fine
  for this write volume). `store.Open` originally set `journal_mode(WAL)`
  and was fixed — keep it that way.
- migrations: embedded sql in `internal/store/migrations/`, tracked in
  `PRAGMA user_version`, run on every open. `001_init.sql` (schema, seed
  speakers סבא/לואי/תום), `002_fts.sql` (fts5), `003_dedupe.sql`
  (content_hash + index), `004_milestones.sql` (milestones table + index).
  new schema changes get a new numbered migration —
  idempotent, with a backfill for pre-existing rows if needed.
- **history/diff**: store full json snapshots in `revisions` (create = after
  only, delete = before only) and render a field-level diff in the ui. storing
  full content also makes deletes recoverable. `quote_id` in revisions has no
  FK on purpose — revisions must survive quote deletion.
- **date display**: weekday computed from the stored date, lowercase english:
  `sunday 12th december 2025` (the `dateFmt` template func; ordinal suffixes
  1st/2nd/3rd, 11th–13th exceptions).

## store internals

- sqlite via `modernc.org/sqlite`, cgo disabled → static binary.
- fts (`002_fts.sql`): `quotes_fts` fts5 virtual table, **trigram** tokenizer,
  one row per quote (`quote_id UNINDEXED`, `body` = context + speaker names +
  line texts). maintained in-transaction by `syncFTS` (create/update rewrites
  the row, delete removes it) — old text stops matching immediately.
- search (`internal/store/search.go`): query ≥ 3 chars → fts `MATCH` with the
  full quoted phrase **or**'d with every trigram of the query. the phrase term
  is rare so exact substring matches rank first (bm25); the trigram ors make
  it tolerant to small typos (hebrew and english both). < 3 chars → plain
  `LIKE '%…%' ESCAPE '\'` on the fts body (wildcards literal).
- `store.Filter{Speaker, From, To, Query}` + `ListQuotes(f, limit, offset)` /
  `CountQuotes(f)`: all filters combine in one query. search results order by
  bm25 rank, otherwise newest first. `ListMonths()` returns distinct
  `yyyy-mm` for the dropdown.
- **dedupe** (`003_dedupe.sql`): `quotes.content_hash` = sha256 over the
  normalized snapshot json (date + context + lines, whitespace trimmed,
  positions renumbered). `FindDuplicate` is the lookup; create/update both
  (re)write the hash so it can't drift. rows from before the column get
  backfilled on every open (idempotent, indexed no-op).
- **milestones** (`004_milestones.sql`, `internal/store/milestones.go`):
  `CreateMilestone(kid, date, approx, text)` validates kid ∈ {tom, louis}
  (english lowercase — not the hebrew speaker names), yyyy-mm-dd date,
  non-empty text; created_at is stamped in go. `ListMilestones()` returns
  all ordered by kid, date, id (louis before tom alphabetically — the web
  layer filters per kid itself, so the store's kid order doesn't matter). no revisions/dedupe/fts for milestones:
  add/edit ui posts straight through the store (`GetMilestone`/`UpdateMilestone`:
  load-or-404, same validation as create, created_at untouched — kid changes
  allowed at the store level but not offered by the ui); delete stays
  db/store-only (no ui, no route), and nothing records the acting user.
- **milestones import (2026-12-17, done)**: 60 rows in prod (28 louis +
  32 tom), one per source line, imported with a throwaway
  `CreateMilestone` runner (not kept in the repo — `internal/` can't be
  imported from outside the module, so it lived in a temp dir inside the
  repo and was deleted). re-imports skip by kid+date+text (idempotent).
  birth lines are each kid's first entry, time + weight kept in the text:
  louis "born at 13:16, 2.726kg" (2022-06-24), tom "born 6:14, 3.042kg"
  (2019-04-23) — **tom is the older kid**; plan.md quoted the birth lines
  in an order that reads as swapped, the files rule.
  source quirks kept verbatim: louis planks entry dated `13/03/2024` in
  the file → imported **2023-03-13** (sits between 13/01/2023 and
  18/03/2023); `~`-dates → `approx=1` (louis 2023-03-20, tom 2020-03-28);
  tom's "Firrst step after standing up from the floor" typo kept as-is;
  Tom.md's markdown trailing double-spaces collapsed; curly quotes and
  hebrew gershayim (״אבא״) preserved.
- **quote of the day** (`internal/store/quotes.go`): `DailyQuote(seed)`
  returns the deterministic pick for a seed string (the web layer passes
  today's host-tz ISO date): **fnv-1a 64-bit hash of the seed mod the total
  quote count → the quote at `LIMIT 1 OFFSET n` ordered by id**. stable
  within a day, changes at midnight, never random per load; `ErrNotFound`
  on an empty store. ids can have gaps after deletes, so the offset query
  is real (`ORDER BY id LIMIT 1 OFFSET n`), not `id = n+1`.
- **random quote** (`RandomQuote()`, next to DailyQuote in
  `internal/store/quotes.go`): crypto/rand index over the total quote
  count, resolved with the same gap-safe `ORDER BY id LIMIT 1 OFFSET n`
  query; `ErrNotFound` on an empty store.
- `Validate` is exported (same rules as the write path) so the api can answer
  422 before writing.
- `store.Snapshot` is the full before/after content stored in revisions;
  `ListRevisions(quoteID)` returns history newest first
  (`changed_at DESC, id DESC` — the id tiebreak matters, revisions created in
  the same second share a timestamp). `DiffSnapshots(before, after)` computes
  the field-level diff: date + context compared directly, lines compared
  positionally (1-based labels `line 1`, …, rendered `speaker: text`).

## web ui internals

- routes use the go 1.22+ method+pattern routing (`"GET /{$}"`,
  `"GET /quotes/{id}"`, …) in `internal/web`; `cmd/quotes/main.go` just wires
  store + web.
- templates parsed once at startup from `go:embed`
  (`internal/web/templates/{layout,shared,list,quote,form,milestones,milestones-kid,landing,random}.html`),
  one set per page + `shared.html` partials (`lines`, `linerow`).
- htmx patterns: pager links `hx-get="/quotes?page=N" hx-target="#quotes-list"
  hx-swap="outerHTML show:#quotes-list:top" hx-push-url="true"`; filter form `hx-get` +
  `hx-trigger="submit"` + the same `show:` modifier. server renders only the
  `listfragment` when `HX-Request: true`, full page otherwise — and everything
  works without htmx too (plain form get). 20 quotes/page.
- **htmx swap modifier (pager viewport)**: every pager link + the filter form
  in `internal/web/templates/list.html` use
  `hx-swap="outerHTML show:#quotes-list:top"` — after the outerHTML swap the
  fresh list's top is scrolled into view (htmx 2.0.4 resolves the selector in
  the new content). chosen over `show:window:top` because `.topbar` is **not
  sticky** (in-flow, no overlay), so showing `#quotes-list` lands exactly at
  the top of the fresh page without re-scrolling past the page head +
  filters. instant by default — no `smooth` modifier anywhere. tests assert
  the exact `hx-swap` string via the `showTopSwap` const in `web_test.go`.
- **nav menu** (phase 3): the topbar is brand + one `<details class="menu">`
  dropdown + the global **`+ add quote` button** + the user picker — no JS
  needed to open the menu (details/summary,
  keyboard-focusable ☰ summary with a visually-hidden "menu" label via the
  `.vh` utility); `app.js` closes an open menu on outside click (delegated
  document listener; navigation is a full load so it self-closes anyway).
  `.menu-links` (absolute-positioned dropdown card, same css vars) holds
  **home, all quotes, tom, louis, milestones, random, qa report, + add quote**. the
  topbar stays in-flow/not sticky (the pager `show:#quotes-list:top` swap
  modifier depends on it) — `space-between` was dropped, and (2026-12-17)
  the `margin-left: auto` moved from the picker to **`.topbar-add`** (the
  add button), so the button + picker group at the right end together.
  the button is a `.btn primary` link to `/quotes/new` rendered by the
  layout, so it shows on **every page**; the word "quote" sits in a
  `.topbar-add-word` span that hides below **420px**
  (`@media (max-width: 420px)`), so narrow phones read "+ add" and the bar
  never overflows or wraps (`white-space: nowrap` on the button).
- pages: `/` (**landing** — quote of the day, see below), `/quotes` (the full
  list, newest first, paginated, filter bar), `/tom` + `/louis` (preset lists —
  same view filtered to quotes with ≥1 line by תום / לואי, mixed
  conversations included), `/quotes/new`, `/quotes/{id}` (quote rendered like
  the prompt.md example + change history + edit), `/quotes/{id}/edit`,
  `/milestones` (chooser) + `/milestones/{kid}` (per-kid milestones, see
  below), `/milestones/{kid}/new` + `/milestones/{id}/edit` (milestone
  add/edit forms, see below), `/random` (a rolled quote, see below), `/qa` (the qa report, see below).
  **delete is api-only (2026-12-17)**: the web ui has no delete button and no
  `POST /quotes/{id}/delete` route — the quote page's `.actions` holds just
  the edit link (`.btn.danger` css removed with it). deletion still exists
  via `DELETE /api/quotes/{id}`, and old delete revisions keep rendering in
  the history list (`kindLabel` still maps `delete`).
- **landing page** (`GET /{$}`, `internal/web/landing.go` + `landing.html`
  template set): **quote of the day** = `store.DailyQuote(seed)` with seed =
  today's ISO date in the **host tz** (the `web.clock` var — tests pin it).
  the pick is deterministic: **fnv-1a (64-bit) of the seed mod the total quote
  count → `LIMIT 1 OFFSET n` ordered by id** — stable across reloads within a
  day, changes at midnight, never random per load. empty store → empty landing
  with an add link. the quote card links to `/quotes/{id}`; (2026-12-17,
  "less is more" — was a `.landing-links` row of `.btn` cards below the card)
  one quiet centered line of muted links (`<p class="landing-nav muted">`,
  css `.landing-nav`: centered, 0.9rem, muted color, accent on hover) sits
  **at the very top of the page, above the h1** (adam moved it up from below
  the card, 2026-12-17):
  **tom · louis · milestones · all quotes · random** — plain links, no button
  styling, and the `+ add quote` entry is the topbar's now. the line renders
  on the empty landing too, so every page stays reachable from `/`. **`/` with
  any query params redirects (301, permanent — the list is never coming back
  to `/`) to the same params on `/quotes`**; bare `/` (no params) is the
  landing.
- **random page** (`GET /random`, `internal/web/random.go` + `random.html`
  set): `handleRandom` mirrors `handleLanding` — `store.RandomQuote()` renders
  like the landing pick (heClass, copybtn, `data-id`, link to the quote
  page) inside a `#random-quote` wrapper. **"another →"** is a primary button
  with `hx-get="/random" hx-target="#random-quote" hx-swap="outerHTML"` —
  **it sits alone in a `.random-controls` div above the card** (2026-12-17,
  was below it, and a muted plain `/random` no-js link sat beside it until
  adam removed it the same day — one control, htmx-only): the
  card's height varies per roll, so below-card controls landed at a
  different height on every htmx swap. the "open this quote →" `.back` link
  stays **below** the card — its target changes per roll, it's per-quote
  content, not a control. everything still sits inside the wrapper so the
  swapped fragment stays re-rollable. `HX-Request` → `randomfragment` only
  (heading stays put), full page otherwise. empty store → the landing's
  empty state, no re-roll controls. linked from the nav menu + the "random
  quote" landing quick card.
- **qa report page** (`GET /qa`, `internal/web/qa.go` + `qa.html` set):
  renders the repo's `qa-report.md` (the db-vs-sources audit) as html with
  **goldmark/gfm**, embedded via the **root package `qareport.go`** and
  rendered per request (tiny doc). the md's own `# …` title line is dropped
  (`dropTitle`, the page has its own h1) and every **quote-id mention —
  `id 182`, `ids 15, 16, 59`, chains like `id 126+127` — is linkified to
  `/quotes/{id}/edit`** (`linkifyQuoteIDs`, regex over the md source; the
  bare chain numbers link individually). above the report sit two lists.
  the **flagged index** (`#flagged`): every quote id the report mentions
  (`flaggedQuoteIDs` — same mention shapes as the linkifier, but
  `ids 1–125`-style range starts excluded; unique, ascending) as a
  compact row — `#id` → quote page, date, first-line snippet (100
  runes), an "edited" marker when the picker holds its versions, and an
  edit btn; ids that no longer resolve to a live quote are skipped. then
  the **version picker**: every quote with an `update` revision
  (`store.RevisedQuoteIDs()`, ordered by id; deleted-but-edited ids are
  returned but skipped via GetQuote ErrNotFound) gets a group of version
  cards — the current quote plus every **distinct** revision snapshot
  (newest first, deduped by the canonical snapshot json key, so an edit's
  After ≡ the next-newer edit's Before shows once), each card labeled
  (current / "before {user}'s edit · {time}") and linking to
  **`/quotes/{id}/edit?rev={rid}&side=before|after`**. `handleEdit` accepts
  those params and pre-fills the form from the stored snapshot instead of
  the live quote, with a `.note` hint ("editing the version from … — saving
  will make it the current version"); bad/unknown rev or side → 404.
  version cards use the `.quote` card css (+ `heClass`/`heDir`) in a
  1-col grid, 2-col ≥700px. the report body is styled under `.report`
  (gfm tables/heads/code, lowercase-english ui copy). the report itself is
  written in **simplified technical english** (short sentences, one topic
  per sentence, simple active verbs) — keep the `id N` / `ids N, N` /
  `id N+N` mention shapes when editing it, those carry the edit links.
  **formatTime gotcha (fixed)**: its layout said `"2 jan 2006, 15:04"` —
  lowercase `jan` is *not* a Go time layout token, it's literal text, so
  every revision timestamp rendered "… jan 2026 …" regardless of month.
  layouts are `"2 Jan 2006, 15:04"` lowercased after formatting.
- **kid pages** (`/tom`, `/louis`): `handleList(basePath, speaker)` is an
  http.HandlerFunc closure taking a base path + fixed speaker — `/quotes` is
  `handleList("/quotes", "")`, the all-quotes list (the landing lives at `/`).
  the preset is just a fixed `store.Filter{Speaker}`
  set from the path (the `?speaker=` query param is ignored on kid pages);
  `pageURL(path, page, params)` keeps the path in pager urls
  (`/tom?page=2&q=…`), the filter form `action`/`hx-get` is
  `Filters.BasePath` so filtering a kid page stays on it, and the fixed
  speaker never appears as a url param. the speaker dropdown is hidden via
  `{{if not .Filters.FixedSpeaker}}` in `list.html` (month + search stay);
  `FixedSpeaker` also keeps the preset out of `Filters.Active` (empty state +
  "clear filters" only react to month/q, and the clear link points at
  `BasePath` = the kid path). kid pages render `<h1>{{.Kid}}</h1>` (from
  `listView.Kid`, set when fixed) plus a "milestones →" link to
  `/milestones/tom` / `/milestones/louis` in the page head (`.page-head-title` wrapper
  in style.css). htmx fragment behavior identical (`HX-Request` →
  listfragment only).
- **page head spacing**: `.page-head` (the h1 row — kid pages add their
  "milestones →" link inside `.page-head-title`; the "+ add quote" button
  that used to sit at its right end moved to the topbar on 2026-12-17,
  duplicates dropped), rendered only by `list.html` → `/quotes`, `/tom`,
  `/louis`, carries `margin-bottom: 1rem` — without it the head sat flush
  against the `.filters` form beneath it. quote + milestones pages don't
  render `.page-head` and are unaffected.
- **milestones pages** (`internal/web/milestones.go`): **split per kid**
  (2026-12-17, was one page with two sections). `GET /milestones` is a
  **chooser** — one card per kid (name, "born …" line, count + age today)
  linking to that kid's page. `GET /milestones/{kid}` (tom/louis; anything
  else 404s) is the real page: chronological ascending from the birth
  line, every entry with an **age chip** — "newborn" (<2w), "3w", "7m",
  "2y", "2y 4m" — computed by `ageAt` from the **`kidBirth` constants**
  (tom 2019-04-23, louis 2022-06-24 — not derived from the earliest row,
  so the chips survive edits), "~" prefix on approx dates. **one layout:
  timeline** (`milestones-kid.html` set) — a vertical line of moments
  with filled birth dot + bold birth line. a cards + a journal variant
  existed for a review phase (switchable via `?v=`); timeline won and
  the others + the switcher were removed — a leftover `?v=` on old links
  is simply ignored now. the connecting line is **drawn per item**
  (`.tl-item::after`, from its dot down to the next item's dot, hidden
  on `:last-child`) — a single line on the whole `<ol>` would run past
  the final milestone. **the box-sizing reset covers pseudo-elements**
  (`*, *::before, *::after { box-sizing: border-box }` — `*` alone doesn't
  match pseudo-elements): the dot's 11px + 2px border adds up to 11px
  total, keeping the `::after` line's `left: 4.5px` centered on the dot.
  the reset originally missed pseudo-elements — the dot rendered 15px wide
  (center 7.5px) and the line hung 2px left of its centerline; fixed
  2026-12-17. exact dates via `dateFmt`; `approx=1` dates render the
  **same full date with a `~` prefix** ("~monday 20th march 2023" — same
  `dateFmt`, prefixed; was "around march 2023" via a now-removed
  `dateFmtMonth` month-only form, 2026-12-17). text elements carry
  `dir="auto"`; hebrew entries get `heClass` + `heDir` **on the `li`**
  with css keeping dates left (`.tl-item.he` rules). kid quote pages
  (/tom, /louis) link "milestones →" to their own milestones page; back
  links: kid pages "← milestones · all quotes", the chooser "← all
  quotes". the kid page's `.page-head` also carries a **"+ add milestone"**
  primary button (same markup pattern the "+ add quote" button used when it
  lived in `list.html` — the quote add button is in the topbar now) and
  every timeline entry ends its `.tl-meta` row with a muted **"edit" link**
  (`.tl-edit`, inside the `dir="ltr"` meta row so it never rides the rtl
  flip).
- **milestone add/edit forms** (`internal/web/milestones_form.go` +
  `milestones-form.html` template set — one set serves both, the way
  form.html serves quote new+edit). routes: `GET/POST /milestones/{kid}/new`
  (kid from the path, `kidBirth` is the validator, unknown kid → 404) and
  `GET/POST /milestones/{id}/edit` (id from the path — follows the quote
  convention `/quotes/{id}/edit`, **not** `/milestones/edit/{id}`: that
  shape overlaps `{kid}/new` on `/milestones/edit/new` with no specificity
  winner and panics the go 1.22 mux). fields: date (`type="date"`, today
  pre-filled on the blank form), approx checkbox ("~ approximate date"),
  text textarea. validation failure re-renders as **422 with the error on
  top + typed input preserved** (the quote-form pattern); success redirects
  to `/milestones/{kid}`. the edit form pre-fills from `GetMilestone`, and
  the kid comes from the loaded row (the ui never moves a milestone between
  kids). **no delete**: milestone deletion exists only at the store/db
  level, and **no revisions** — nothing records who edited or what changed.
- **tap-to-view + copy button** (step 8, retargeted 2026-12-17 — was
  tap-to-`/edit`): quote cards on the list, kid pages and landing carry
  **`data-id`** and open **`/quotes/{id}`** (the quote view) when tapped
  — `static/app.js` has a delegated **document-level** click handler on
  `.quote[data-id]` (document level so htmx-swapped list fragments get it
  too); it **bails on clicks inside `a`/`button`** and on **non-collapsed
  text selections** (`window.getSelection().isCollapsed`). the quote page
  card and milestone cards have **no `data-id`** — no tap there
  (`.quote[data-id]` also gives tappable cards `cursor: pointer` in css
  without touching milestones).
- **copy payload travels in a `data-copy` attribute rendered server-side**:
  the `copybtn` partial in `shared.html` is an icon-only svg button
  (**`aria-label="copy quote"` + `title`**, no text) rendered once per card
  (listfragment, landing) and on the quote page; its `data-copy` holds the
  shareable plain text from the **`plainFmt` template func →
  `formatPlain(v any)`** in `web.go`: `dateFmt` date line, then context (as
  stored) if present, then `speaker: ` + text per line — the same shape as
  the quote page. html/template escapes quotes but **leaves newlines raw**
  inside the quoted attribute and the browser decodes it back verbatim, so
  hebrew + nikud survive without js reconstructing formatting.
- **clipboard + toast**: `app.js` copies via `navigator.clipboard.writeText`
  with a **hidden-textarea `execCommand('copy')` fallback** (needed on the
  plain-http lan origin where the async clipboard api is unavailable /
  insecure-context). one **`#toast` div in `layout.html`
  (`aria-live="polite"`, `hidden`)** says "copied ✓" — `textContent` swap +
  2s auto-hide timer that **re-clicks refresh** (single element reused).
- filter bar (`list.html`): speaker dropdown (hidden on kid pages — see
  above), month dropdown (label `december 2025`), search box. pager links are
  built server-side with the current filters via `pageURL(path, page, params)`.
- **line rows in the form**: numbered fields `speaker_N`, `speaker_new_N`,
  `text_N` — **N is 0-indexed** (`speaker_0`, `text_0`, …; the template's
  `{{.Idx}}` starts at 0), easy to get wrong when hand-curling the form
  post: starting at `speaker_1` silently posts zero lines → 422.
  `static/app.js` clones the last row for "+ add line" and
  renumbers after add/remove so fields stay contiguous. the "+ new speaker…"
  select option posts value `__new__` plus the typed name in `speaker_new_N`;
  unknown speakers are auto-created by the store.
- validation errors re-render the form as **422** with the error on top and
  the typed input preserved (read back from the posted form).
- "who's adding?" picker in the navbar → cookie `user` (1y, samesite=lax),
  `app.js` sets it and reloads; server falls back to `adam` for missing or
  unknown values and stamps it on every revision.
- **bidi**: page is `lang=en dir=ltr`; every quote text/speaker/context
  element carries `dir="auto"` so hebrew and english lines render correctly.
- **hebrew right-alignment** (`internal/web/hebrew.go`): server-side —
  the `heClass` template func scans the quote's context + all line texts
  (speaker names excluded — they're all hebrew, so counting them would
  flip every card) and returns `" he"` when **any hebrew letter appears
  at all** (`unicode.Is(unicode.Hebrew, …)` = `\p{Hebrew}`;
  digits/punct/space ignored, so "13:16, 2.726" → not hebrew). the
  threshold is "any", not "majority" (2026-12-17, was majority): a single
  hebrew word inside otherwise-english content still needs the rtl base
  direction or the card renders jumbled. the class lands on the card in
  all quote templates — `list.html`, `landing.html`, `quote.html`,
  `random.html` — and on the milestone entry in the milestones timeline:
  `<article class="quote{{heClass .}}"{{heDir .}}>` (quote page:
  `class="quote single{{heClass .Quote}}"{{heDir .Quote}}`; both funcs
  accept store.Quote, *store.Quote and store.Milestone). css: one rule,
  `.quote.he { text-align: right }` in style.css — block-level, inherits
  to date/context/lines, whatsapp-style. alignment and bidi are separate:
  `dir="auto"` per element stays, so a hebrew card with an english line
  renders that line's bidi correctly while the block is right-aligned.
  **`heDir` adds the base direction** (plan-bidi): `text-align: right`
  alone cannot reorder inline runs, so he cards kept ltr run order and the
  speaker landed *left* of its text — the mirror image of the whatsapp
  convention. `heDir` runs the same any-hebrew rule and returns
  ` dir="rtl" lang="he"` for he cards, `""` otherwise (`lang="he"` rides
  along for screen-reader pronunciation + font choice); it is registered
  in web.go via `template.HTMLAttr` because html/template rejects a plain
  string in attribute position (ZgotmplZ). the card-level check beats the
  spec's per-line first-strong here: **every speaker name is hebrew**
  (תום, לואי, אבא, …), so per-line `dir="auto"` would flip every line,
  english text lines included. per-element `dir="auto"` isolation is
  untouched, and an english line inside a he card still renders its bidi
  correctly. **dates stay left** (phase 3): the physical
  `.quote.he .date { text-align: left }` rule overrides the block
  alignment (and survives the rtl base direction) — the date heading is
  lowercase english metadata, so it sits in the same place on every card
  and only the content (context + lines) reads right-aligned. `.quote
  .date` also carries `padding-right: 2rem` clearance so the heading can
  never run under the absolutely-positioned corner copy button (harmless
  on milestone cards, which have no copy button).
  the history/diff view (`<details class="history">`) is untouched.
  all 60 milestone source texts are english, so the milestones pages currently
  show 0 `he` entries — the class + attrs show up only if hebrew milestones are
  ever added db-first (the milestones `heDir` spots cover them for free).
- static assets live under `/static/…` (`/static/htmx.min.js`,
  `/static/style.css`, `/static/app.js`, `/static/favicon.svg`) — easy to
  curl the bare filenames by mistake and get a 404.
- **favicon** (2026-12-17, v2 same day): hand-rolled `static/favicon.svg` —
  **terracotta (`#c2603e`) rounded tile (rx 18) with a cream (`#fffdf8`)
  speech-bubble line glyph** (outlined bubble + tail + two text lines,
  stroke-width 4, round caps). matches the **landing app's icon family**
  (https://adam-nx.uk/ — its `home.svg` formula is a filled rounded tile +
  stroke glyph, and its `quotes.svg` accent is the same terracotta). v1 was
  a filled bubble + quote commas on a cream tile; adam picked the tile
  variant from an options page. served by the plain static file server (no
  route, no `.ico` — the layout's
  `<link rel="icon" href="/static/favicon.svg" type="image/svg+xml">`
  points browsers at it on every page). it rides the `static` dir into the
  docker build (already in the COPY list) and the embed list in
  `static/embed.go`. `TestFavicon` asserts the link on every page + the
  asset serving as `image/svg+xml`.
- ui copy is lowercase english throughout.

## json api (no auth — vpn only)

| method | path | purpose |
|---|---|---|
| `POST` | `/api/quotes` | add **one object or an array** (bulk). body: `{date, context?, lines: [{speaker, text}], user?}`. auto-creates unknown speakers. `?dedupe=true` skips exact content duplicates (also catches repeats within one chunk). all items validated before anything is written — one bad item fails the whole request with its index (`quotes[1]: date is required`) and nothing half-lands. response `{"created": […], "skipped": […]}` — 201 when anything was created, 200 when everything was skipped. |
| `GET` | `/api/quotes` | list with `?speaker=&from=&to=&q=&limit=&offset=` → `{total, limit, offset, quotes}`. limit default 50, capped 200. from/to validated as yyyy-mm-dd; bad params → 400, not silently ignored. |
| `GET` | `/api/quotes/{id}` | single quote json |
| `PUT` | `/api/quotes/{id}` | update |
| `DELETE` | `/api/quotes/{id}` | delete (revision row keeps the content) |
| `GET` | `/api/speakers` | list speakers (lets import scripts match/normalize names) |
| `GET` | `/healthz` | health check for coolify |

- `user` resolution on writes: body field when it names a real user → else the
  `user` cookie → else `adam`.
- **import flow**: an llm gets the big quote files + this api spec → chunks
  them into json arrays → posts with `?dedupe=true` → verify with
  `GET /api/quotes` and fix stragglers via put/delete.

## source data & import history

- sources in `~/Dropbox/quotes/`: `File 17-12-2026, 15 51 11.txt` (louis) and
  `Tom.zip` → `Tom/Tom.md` (tom).
- **milestone/firsts lists at the top of both files were skipped** during the
  quote import (not quotes) — they are the source for milestone work; only
  conversational entries were imported.
- speaker variants merged: Tom→תום, Louis→לואי, Adam/אדם→אבא,
  Lauren/לורן/אמא/Mummy/narrator→אמא; new speakers auto-created: סבתא, יסמין.
- date typos fixed heuristically (dd/mm/yyyy → ISO; `27/10/2027`→2026-10-27,
  `/07/2024`→2024-07-01).
- parsing decisions: english lines in Tom.md (content outside the rtl divs)
  and speaker addressees folded into line text (`(לאבא) …`); narrator
  notes/stage directions kept as parenthesized lines; word-lists
  ("מילים מצחיקות של לואי") imported as their own quotes with the list as a
  line; narrative-only anecdotes kept with the story in `context` and the key
  phrase extracted as the child's line.
- **209 quotes** (125 tom + 84 louis) imported in 30-item chunks to
  `POST /api/quotes?dedupe=true`; verified: total 209, re-post idempotent
  (all skipped), hebrew fts finds nikud-differing text (רמיקוב→רמיקוּבּ),
  speaker+date filters work. import json kept nowhere — content lives in the
  db; sources remain in `~/Dropbox/quotes`.
- **qa audit (2026-12-17, done — `qa-report.md`)**: db vs sources reconciled
  end to end — 209 source entries ↔ 209 quotes (tom: 124 date-headers, the
  14/02/2023 block split into 2 quotes; louis: 80 headers + 3 word-list
  quotes + the second, undated 31/10/2025 halloween block), 0 missing /
  0 extra / no duplicate contents. one divergence fixed via
  `PUT /api/quotes/182`: the import dropped the stage direction
  `(אדם עושה פרצופים של לא יכול לדבר)` — restored as an אבא line folded
  to the speaker (same pattern as id 15's `(מתחילה לזמזם…)`). verbatim
  diffs vs the sources are deliberate normalizations, itemized in the
  report: source typo fixes (id 97 `someone someone`, id 147 stray leading
  comma, id 199 `מתחת החדר אוכל`→`מתחת לחדר האוכל`, id 94 `את הcore`→
  `את ה core`), key-phrase pronoun rewrites (ids 9, 54, 164), ellipsis
  divider lines dropped (ids 124, 176), word-lists joined onto one line.
  gotchas found in the sources: tom's `22/2/2023`+`27/2/2023` single-digit
  months; louis's second 31/10/2025 halloween entry has no date header;
  the `06/11/2026` entry sits after `01/12/2026` in the file — the app
  sorts by date, so file order ≠ page order (this is likely what made the
  db "not line up" for natalie, plus milestones having no ui yet).

## testing

- go unit tests for the store: crud, fts search (hebrew + english + typo),
  dedupe (incl. backfill-on-reopen, update re-hash), revisions/diff, delete
  keeps revision, **revised-quote ids** (`revisions_test.go` — update
  revisions only, deleted-but-edited ids still returned), **random quote**
  (real picks + lines, ≥2 distinct across 50 rolls, ErrNotFound on empty),
  **milestone get/update** (`milestones_test.go` — Get found/not-found,
  update changes fields + created_at untouched + approx flips both ways,
  validation errors write nothing).
- web tests (`internal/web/web_test.go`, httptest + in-memory store): empty
  state, list rendering incl. hebrew, create flow with inline new-speaker,
  validation error keeps input, update+delete, htmx fragment, pagination
  links, 404s, healthz, user cookie, kid-page prefilter/path-keeping,
  milestones chooser + per-kid pages (timeline, age chips, he handling, 404s), **milestone
  add/edit forms** (`TestMilestone*` — new form both kids + bad-kid 404,
  create incl. approx → ~-prefixed date + ~chip, 422 keeps input, edit pre-fill +
  update + created_at untouched, unknown id 404s, kid-page add button +
  edit links, 3-segment route coexistence), **nav menu** (`TestNavMenu` — menu markup + every link
  asserted on all six pages) + **topbar add button**
  (`TestTopbarAddQuoteOnEveryPage` — the `+ add quote` `.topbar-add` primary
  button renders on every page, before the picker, and the list page-heads
  carry no duplicate), **landing** (pick deterministic via the
  `web.clock` pin — same day same quote, ≥2 distinct picks across a fixed
  365-day range; muted links line `TestLandingMutedLinksLine` — all five
  hrefs, no `.landing-links`, no `.btn` cards in the content; empty state) **and the `/?…` → 301 `/quotes?…`
  redirect**, **random page** (`TestRandomPage*` — renders/rolls seeded
  quotes ≥2 distinct, htmx fragment, empty state, re-roll button wiring).
- qa page tests (`internal/web/qa_test.go`): the report renders with ids
  linkified to edit pages (incl. the `126+127` chain) + its own title line
  dropped, the version picker shows current + pre-edit cards with their edit
  urls, deleted quotes are skipped, and `?rev=&side=` pre-fills the form
  from the right snapshot (before/after/plain/bad → 404s).
- api tests (`internal/web/api_test.go`): single + bulk create, dedupe skip
  incl. mixed chunk, validation + chunk atomicity, list/filters/paging/bad
  params, speakers, put/delete/404s, user resolution body→cookie→adam.
- curl smoke checklist per change: pages render, single + bulk create,
  get/put/delete, search (`q=רמיקוב`), speaker + date filters, dedupe skip,
  static assets with correct content types, `/healthz` 200.
- acceptance is eyeballing mobile + desktop rendering (adam + natalie).

## docker (this host)

- **docker is root-only** — adam is not in the `docker` group and sudo needs a
  password, so agents can't run `docker` directly. adam runs it, or wraps a
  sudo script. local image test pattern (host port: pick a free high-range
  one, same as dev servers — see "running locally"):
  `docker build -t quotes:local .` → `docker run -d --name quotes-smoke
  -p <picked>:8080 -v /tmp/opencode/quotes-docker-test:/data quotes:local` →
  curl `localhost:<picked>` (host port) → `docker rm -f quotes-smoke` + remove
  the test dir.
- `Dockerfile`: multi-stage. build stage `golang:1.26-alpine` (go.mod
  requires go 1.26), `CGO_ENABLED=0 go build -trimpath -ldflags="-s -w"` →
  static stripped binary ~14 mb. runtime stage `alpine:3.21`, non-root user
  **uid 1000** (matches host adam so the dropbox bind at `/data` is
  writable), `QUOTES_DB=/data/quotes.db`, `EXPOSE 8080`, busybox-wget
  `HEALTHCHECK` → `/healthz`. **the build stage COPYs only `cmd`, `internal`,
  `static` + the root package files (`qareport.go qa-report.md .`) — a new
  root-level file that the build needs must be added to the COPY list, the
  first qa deploy failed in ~16s with exactly that** (the mcp token can't
  read deploy logs — `get_deployment` log summaries need `read:sensitive` —
  so reproduce locally: copy the same file set into a temp dir and run the
  same `CGO_ENABLED=0 GOOS=linux go build …` the Dockerfile runs).
- `.dockerignore` keeps `.git`, local dbs and logs out of the build context.
- verified: same-flags static binary on the host; real build+run (image
  healthy, db appears in the bind owned `1000:1000`); db persists across
  container removals when the bind dir is reused.

## deployment (coolify on thinkcentre)

- app: **quotes**, uuid `2gkvigdxu4hffdbx8acuhxsh`, project Arr (production),
  server `localhost` (`wtsx1zcfwfdlaczojjtfsppt`), public repo
  `adam-nx/quotes` (`origin` = `git@github.com:adam-nx/quotes.git`, ssh),
  branch **master**, build pack **dockerfile**, port 8080, domain
  `https://quotes.adam-nx.uk`. first deploy built in 47s, healthy.
- the coolify mcp token **can update existing resources on the localhost
  server but cannot create new ones** ("only an admin can place resources…")
  and cannot create projects (`manage_project` unauthorized). new resources
  get created by adam in the ui; agents then fix them up via
  `manage_application action=update` — the creation wizard's defaults came
  out wrong (`git_branch=main`, `build_pack=railpack`,
  `ports_exposes=3000`). the ui "could not read the repository" error during
  creation was cosmetic — anonymous clone access was fine.
- persistent storage via `manage_storage action=create` with **`type: "file"`**
  (not persistent volume) + `fs_path: /home/adam/Dropbox/quotes`,
  `mount_path: /data`, `is_directory: true`; note `type: "file"` rejects a
  `name` field. **a symlink from the host path into `~/Dropbox` won't work** —
  symlinks inside a bind mount resolve in the container's filesystem, where
  `~/Dropbox` doesn't exist — bind the dropbox folder itself.
- deployment target uses `$PORT` (coolify sets it); app listens on it.
- verification checklist for deploys: `/healthz` 200, `GET /api/quotes` valid
  json, http→https 302, letsencrypt cert valid for the exact hostname (not
  `TRAEFIK DEFAULT CERT` — dns-01 means it issues even while local dns is
  stale), db file present in the bind.

### dns specifics (cloudflare + fritz!box)

- records (cloudflare dashboard, adam adds them):
  `quotes.adam-nx.uk` CNAME → `quotes.home.adam-nx.uk`;
  `*.home.adam-nx.uk` wildcard A covers the rest.
- **must be dns-only (grey cloud), never proxied (orange)** — proxied resolves
  to 104.x/172.x edge IPs, unroutable to a lan origin and wrong for the
  private-access boundary. the first record added was proxied and had to be
  switched.
- fritz!box can serve a **stale negative cache** (~30 min, cloudflare SOA
  minimum = 1800) for new names — proved by comparing zone serials in the
  cached SOA. transient NXDOMAIN after adding a record is not an app problem;
  nxdomain filtering/rebind protection was not in play.

## gotchas (quick list)

- **port 8080 is taken** on this host, and with several agents around a
  fixed dev port collides — **pick a free high-range port** (8123–8999,
  check `ss` first); kill your server + remove temp dbs before ending a
  session.
- **`store.Open("")` → in-memory db, not a file** — the `./quotes.db`
  default lives in `cmd/quotes/main.go` (which reads `QUOTES_DB`), not in
  the store. a throwaway helper program that does
  `store.Open(os.Getenv("QUOTES_DB"))` with the var unset **silently
  succeeds against a memory db** — rows print as created, then vanish:
  exactly what bit the step-10 smoke (milestones "imported", page still
  empty). always pass an explicit path (`/tmp/opencode/…`) in throwaway
  runners; nothing ever lands in a stray repo-root `quotes.db`.
- **grep/smoke artifacts on rendered pages**: the `data-copy` attribute
  spans multiple lines (raw newlines are legal inside a quoted html
  attribute, by design — see copy button), so single-line
  `grep -oE 'data-copy="[^"]*"'` never matches; strip newlines first
  (`tr '\n' ' '`) or grep for `aria-label="copy quote"`. likewise `grep -c`
  counts matching *lines*, not occurrences — the data-copy payload
  duplicates every line's text, so counts come out ×2 per card.
- **seeding milestones for smoke tests** (no api yet): same throwaway
  pattern as the import — temp `main.go` in a dir inside the repo (imports
  `quotes/internal/store` fine, same module), `CreateMilestone(kid, date,
  approx, text)`, run with `QUOTES_DB` pointed at the dev db, delete the
  dir afterwards.
- **a host process named `quotes` is the prod container** (coolify runs it
  as uid 1000, exe `/usr/local/bin/quotes`, cwd = the dropbox bind) — broad
  `pkill`/`pgrep` patterns like `pkill -x quotes` kill **prod** (docker
  restarts it, but that's downtime). kill a dev server by its exact pid or
  its `/tmp/go-build…/exe/quotes` path, never by the bare name; `pkill -f`
  patterns can also match the shell running them (kills your own command).
- `go` is not on the default path (`~/sdk/go/bin`).
- pasting multiline `curl -d '…json…'` into a terminal puts raw newlines
  inside json strings → `{"error":"invalid character '\n' in string literal"}`.
  paste artifact, not an app bug — keep json bodies on one line when testing
  by hand.
- the word "older" is a substring of "placeholder" — the pagination test
  matches on the link text (`older →` / `← newer`) instead of bare words.
- static assets are under `/static/…` — curling bare filenames 404s.
- sqlite journal mode must stay **non-wal** (dropbox sync of the db file).
- docker needs adam/sudo on this host (root-only).
- hebrew search works through the fts5 trigram index; nikud differences are
  tolerated (רמיקוב ↔ רמיקוּבּ).