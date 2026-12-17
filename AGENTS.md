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
Dockerfile
AGENTS.md  plan.md  README.md
```

## toolchain & commands (this host)

- go lives at `~/sdk/go/bin` (go 1.27.5) and is **not on the default path**:
  prefix commands with `export PATH=$HOME/sdk/go/bin:$PATH`.
- build: `go build ./...` · tests: `go test ./... -count=1` · fmt check:
  `gofmt -l .` · vet: `go vet ./...`.

## running locally & cleanup discipline

- **dev server port: 8099** — `8080` is already taken on this host by another
  service (bit us during the step-5 smoke test). always run dev/smoke servers
  on `PORT=8099`, and **kill the server + remove its temp db before ending a
  session** — leftover servers on this host caused port collisions before
  (`go run` leaves a child binary behind, kill that too).
- run locally: `QUOTES_DB=/tmp/opencode/quotes-dev.db PORT=8099 go run ./cmd/quotes`
  (db file defaults to `./quotes.db`).
- smoke: `curl -s localhost:8099/healthz`, create via form post to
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
  (content_hash + index). new schema changes get a new numbered migration —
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
  (`internal/web/templates/{layout,shared,list,quote,form}.html`), one set
  per page + `shared.html` partials (`lines`, `linerow`).
- htmx patterns: pager links `hx-get="/?page=N" hx-target="#quotes-list"
  hx-swap="outerHTML" hx-push-url="true"`; filter form `hx-get` +
  `hx-trigger="submit"`. server renders only the `listfragment` when
  `HX-Request: true`, full page otherwise — and everything works without
  htmx too (plain form get). 20 quotes/page.
- pages: `/` (list, newest first, paginated, filter bar), `/quotes/new`,
  `/quotes/{id}` (quote rendered like the prompt.md example + change history
  + edit/delete), `/quotes/{id}/edit`.
- filter bar (`list.html`): speaker dropdown, month dropdown (label
  `december 2025`), search box. pager links are built server-side with the
  current filters via `pageURL(page, params)`.
- **line rows in the form**: numbered fields `speaker_N`, `speaker_new_N`,
  `text_N`; `static/app.js` clones the last row for "+ add line" and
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
- static assets live under `/static/…` (`/static/htmx.min.js`,
  `/static/style.css`, `/static/app.js`) — easy to curl the bare filenames by
  mistake and get a 404.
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

## testing

- go unit tests for the store: crud, fts search (hebrew + english + typo),
  dedupe (incl. backfill-on-reopen, update re-hash), revisions/diff, delete
  keeps revision.
- web tests (`internal/web/web_test.go`, httptest + in-memory store): empty
  state, list rendering incl. hebrew, create flow with inline new-speaker,
  validation error keeps input, update+delete, htmx fragment, pagination
  links, 404s, healthz, user cookie.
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
  sudo script. local image test pattern:
  `docker build -t quotes:local .` → `docker run -d --name quotes-smoke
  -p 8099:8080 -v /tmp/opencode/quotes-docker-test:/data quotes:local` →
  curl `localhost:8099` (host port) → `docker rm -f quotes-smoke` + remove
  the test dir.
- `Dockerfile`: multi-stage. build stage `golang:1.26-alpine` (go.mod
  requires go 1.26), `CGO_ENABLED=0 go build -trimpath -ldflags="-s -w"` →
  static stripped binary ~14 mb. runtime stage `alpine:3.21`, non-root user
  **uid 1000** (matches host adam so the dropbox bind at `/data` is
  writable), `QUOTES_DB=/data/quotes.db`, `EXPOSE 8080`, busybox-wget
  `HEALTHCHECK` → `/healthz`.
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

- **port 8080 is taken** on this host — dev/smoke servers run on **8099**;
  kill them + remove temp dbs before ending a session.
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