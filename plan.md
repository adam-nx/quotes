# quotes — plan

a small family web app to store funny quotes from the kids. hebrew+english mixed content, works on mobile and desktop, deployed to coolify at **https://quotes.adam-nx.uk/** (lan/tailnet only — no public exposure).

## decisions (from clarifications, 2026-12-17)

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
| api | for curl/scripts + **bulk import**: existing quotes live in big text files that an llm will load through the api. no auth. |
| deployment | coolify app on thinkcentre, behind the existing traefik + letsencrypt (cloudflare dns-01) proxy |

## data model (sqlite)

```sql
speakers  (id, name unique not null, created_at)
quotes    (id, quote_date -- ISO yyyy-mm-dd, entered date, not created_at
           context text null,          -- e.g. "(משחקים רמיקוב)"
           created_at, updated_at)
lines     (id, quote_id → quotes, position, speaker_id → speakers, text)
revisions (id, quote_id → quotes, kind -- create|update|delete
           user, before_json, after_json, changed_at)
```

- **history/diff**: store full json snapshots in `revisions` (create = after only, delete = before only) and render a field-level diff in the ui. storing the full content in the revision log also makes deletes recoverable.
- **date display**: weekday is computed from the stored date and shown lowercase english, e.g. `sunday 12th december 2025` (per the example format in prompt.md).
- **bidi**: page is `lang=en dir=ltr`; every quote text/speaker element gets `dir="auto"` so hebrew and english lines render correctly without fiddling.
- db is a single file at `/data/quotes.db` inside the container, which maps to **`~/Dropbox/quotes/quotes.db`** on the host (see deployment) — so every write is synced to dropbox automatically.
- journal mode: **not wal** — dropbox syncs the db file directly, and wal keeps recent commits in a `-wal` sidecar that could sync out of order and corrupt the cloud copy. the default rollback journal leaves one consistent `.sqlite` file on disk at all times (fine for this write volume).

## pages / ui (all lowercase english copy)

- `/` — quote list, newest first, paginated (older/newer). filter bar combining: speaker dropdown, month/year picker, search box. all htmx (`hx-get` → replaces the list, no full reloads).
- `/quotes/new` and `/quotes/{id}/edit` — date (defaults to today), optional context, dynamic line rows: speaker picker (with inline "add speaker"), text box, "+ line" button.
- `/quotes/{id}` — quote view, rendered like the example:

```
sunday 12th december 2025
(משחקים רמיקוב)
סבא: יש לנו עוד מה להוריד?
לואי: לא
סבא: אז תגיד לתום שתורו.
לואי: תורו תום!
```

  plus change history (user, time, diff) and edit/delete.

## search & filters

- **fuzzy search**: sqlite fts5 with the **trigram** tokenizer over lines + context + speaker names. substring + tolerant to small typos, works for hebrew (any query ≥ 3 chars). queries < 3 chars fall back to plain `like`.
- speaker filter = quotes containing ≥1 line by that speaker; date filter = month/year; both combine with search in one query.

## api (no auth — vpn only)

| method | path | purpose |
|---|---|---|
| `POST` | `/api/quotes` | add **one object or an array** (bulk). body: `{date, context?, lines: [{speaker, text}], user?}`. auto-creates unknown speakers. `?dedupe=true` skips exact content duplicates — makes llm-import retries safe. |
| `GET` | `/api/quotes` | list with `?speaker=&from=&to=&q=` |
| `GET` | `/api/quotes/{id}` | single quote json |
| `PUT` | `/api/quotes/{id}` | update |
| `DELETE` | `/api/quotes/{id}` | delete (revision row keeps the content) |
| `GET` | `/api/speakers` | list speakers — lets an import script match/normalize names |
| `GET` | `/healthz` | health check for coolify |

- `user` field defaults to `adam` when the cookie isn't present.
- **import flow**: an llm gets the big quote files + this api spec → chunks them into json arrays → posts with `?dedupe=true` → we verify with `GET /api/quotes` and fix stragglers via put/delete.

## repo layout

```
cmd/quotes/main.go        — server, routes
internal/store/           — open/migrate db, all queries, fts, dedupe hash
internal/web/             — handlers, templates (go:embed)
static/                   — embed.go, style.css, app.js, htmx.min.js (go:embed)
Dockerfile
plan.md  README.md
```

## deployment (coolify on thinkcentre)

following the existing pattern used by jellyfin/shelfmark/books (trusted https at `*.adam-nx.uk`, traefik terminates tls, app speaks plain http):

1. **git remote** (open item — see below) so coolify can pull the repo.
2. **cloudflare dns (adam adds these in the dashboard, dns-only, not proxied):**
   - `quotes.adam-nx.uk` CNAME → `quotes.home.adam-nx.uk`
   - `quotes.home.adam-nx.uk` A → `192.168.1.159`
   - once the record exists, traefik's existing letsencrypt dns-01 resolver issues the cert for the exact hostname.
3. **coolify** (via the connected coolify integration): create a new application from the git repo, dockerfile build:
   - multi-stage: `golang:1.24-alpine` build (cgo disabled) → final image ~15–20 mb
   - listens on `$PORT` (default 8080)
   - persistent storage: host bind `/home/adam/Dropbox/quotes` → `/data` (db at `/data/quotes.db`, i.e. `~/Dropbox/quotes/quotes.db` on the host). dropbox is already installed and syncing `~/Dropbox` on this host, so the db is backed up with zero extra tooling. note: a symlink from the host path into `~/Dropbox` won't work — symlinks inside a bind mount resolve in the container's filesystem, where `~/Dropbox` doesn't exist — so we bind the dropbox folder itself.
   - domain `https://quotes.adam-nx.uk`, letsencrypt resolver
4. **verify** (separately, per the stack manual): dns from host + router (watch for fritz!box rebind protection — add an exception like the existing hostnames if nxdomain), cert is valid for the exact name (not `TRAEFIK DEFAULT CERT`), `/healthz` 200, api roundtrip via curl.

## build order

1. [x] scaffold: go module, store + schema + migrations, seed users/speakers
2. [x] web: list, add, edit, delete (htmx) + basic css
3. [x] filters + fts5 search
4. [x] revisions + history/diff view
5. [x] json api + dedupe + `/healthz` (`/healthz` already exists from step 2)
6. [x] dockerfile, test locally
7. [x] coolify deploy + dns/cert verification
8. [x] import existing quotes through the api (llm-assisted)

## testing / acceptance

- go unit tests for the store: crud, fts search (hebrew + english + typo), dedupe, revisions
- curl checklist: single + bulk create, get/put/delete, search, filters, dedupe skip
- eyeball mobile + desktop rendering (adam + natalie)

## out of scope for now

- ~~backups~~ — dropbox now installed and syncing on the host; the db lives directly in `~/Dropbox/quotes` (see deployment), so it's backed up as part of the persistent storage bind. restic-style history/versioning not needed for now — dropbox keeps its own file history.
- authentication (vpn-only is the access boundary)
- attachments, multiple libraries, anything flashy

## open items

1. ~~git remote for coolify~~ — **done**: `origin` = `git@github.com:adam-nx/quotes.git` (ssh), pushed 2026-12-17.
2. ~~cloudflare dns records~~ — **done**: `quotes.adam-nx.uk` CNAME → `quotes.home.adam-nx.uk`, **dns-only** (first attempt was proxied/orange — had to be switched). `*.home.adam-nx.uk` wildcard covers the rest.
3. ~~fritz!box rebind exception~~ — **not needed**: the transient NXDOMAIN was stale negative cache (proved by the old cloudflare zone serial in the fritz!box's cached SOA), which expires on its own; jellyfin-style filtering is not in play.
4. ~~coolify repo access + server uuid~~ — **done**: repo made public, app created in the coolify ui (the api token can't place new resources on the coolify host server — admin-only — and can't create projects).

## status / working notes

updated 2026-12-17 — steps 1–8 done, all committed and pushed to `github.com/adam-nx/quotes`; deployed at **https://quotes.adam-nx.uk/** (lan/tailnet only).

### toolchain & commands (this host)

- go lives at `~/sdk/go/bin` (go 1.27.5) and is **not on the default path**: prefix commands with `export PATH=$HOME/sdk/go/bin:$PATH`.
- build: `go build ./...` · tests: `go test ./... -count=1` · fmt check: `gofmt -l .` · vet: `go vet ./...`.
- **dev server port: 8099** — `8080` is already taken on this host by another service (bit us during the step-5 smoke test). always run dev/smoke servers on `PORT=8099`, and **kill the server + remove its temp db before ending a session** — leftover servers on this host caused port collisions before.
- run locally: `QUOTES_DB=/tmp/opencode/quotes-dev.db PORT=8099 go run ./cmd/quotes` (db file defaults to `./quotes.db`).
- smoke: `curl -s localhost:8099/healthz`, create via form post to `/quotes/new`, watch the redirect to `/quotes/{id}`.
- **cleanup when work is done**: kill any dev/smoke servers left running from this session (`ps aux | grep quotes`, `ss -tlnp` for the port — `go run` leaves a child binary behind, kill that too) and remove their temp dbs/binaries under `/tmp/opencode` (stale `quotes-*` files from earlier steps were cleared 2026-12-17; keep it that way).
- **docker is root-only on this host** — adam is not in the `docker` group and sudo needs a password, so agents can't run `docker` directly. local image testing pattern (adam runs, or wraps in a sudo script): `docker build -t quotes:local .` → `docker run -d --name quotes-smoke -p 8099:8080 -v /tmp/opencode/quotes-docker-test:/data quotes:local` → curl `localhost:8099` (host port) → `docker rm -f quotes-smoke` + remove the test dir.

### step 1 — store (done)

- `internal/store/`: sqlite via `modernc.org/sqlite` (pure go, cgo disabled), embedded sql migrations tracked in `PRAGMA user_version`, seed speakers סבא/לואי/תום.
- full crud + revisions implemented and unit-tested (`store_test.go`), incl. delete-keeps-revision.
- **fixed after plan update**: `store.Open` originally set `journal_mode(WAL)`; per the not-wal decision above it now leaves the default rollback journal so dropbox only ever syncs one consistent `.sqlite` file.

### step 3 — filters + fts5 search (done)

- migration `002_fts.sql`: `quotes_fts` fts5 virtual table, **trigram** tokenizer, one row per quote (`quote_id UNINDEXED`, `body` = context + speaker names + line texts). includes a backfill `INSERT … SELECT group_concat(…)` for pre-existing rows — verified by rewinding a copy of a real db to v1 and reopening (22/22 rows indexed, old content searchable).
- index maintained in-transaction by the store: `syncFTS` rewrites the row on create/update, delete removes it — tested so old text stops matching immediately.
- search (`internal/store/search.go`): query ≥ 3 chars → `MATCH` with the full quoted phrase **or**'d with every trigram of the query. the phrase term is rare so exact substring matches rank first (bm25); the trigram ORs make it tolerant to small typos (hebrew and english both). < 3 chars → `LIKE '%…%' ESCAPE '\'` on the fts body (wildcards literal).
- `store.Filter{Speaker, From, To, Query}` + `ListQuotes(f, limit, offset)` / `CountQuotes(f)`: all filters combine in one query; search results order by bm25 rank (best match first), otherwise newest first. `ListMonths()` returns distinct `yyyy-mm` for the dropdown.
- ui: filter bar above the list (`list.html`) — speaker dropdown, month dropdown (label `december 2025`), search box; `hx-get` + `hx-trigger="submit"` swaps `#quotes-list` (works without htmx too — plain form get). pager links are built server-side with the current filters (`/?page=1&speaker=…&q=…`). empty state distinguishes "no quotes yet" from "no quotes match" + a clear-filters button.
- gotcha worth remembering: the word "older" is a substring of "placeholder" — the pagination test now matches on the link text (`older →` / `← newer`) instead of bare words.

### step 2 — web (done)

- routes use the go 1.22+ method+pattern routing (`"GET /{$}"`, `"GET /quotes/{id}"`, …) in `internal/web`; `cmd/quotes/main.go` just wires store + web.
- templates parsed once at startup from `go:embed` (`internal/web/templates/{layout,shared,list,quote,form}.html`), one set per page + `shared.html` partials (`lines`, `linerow`).
- htmx pagination: pager links `hx-get="/?page=N" hx-target="#quotes-list" hx-swap="outerHTML" hx-push-url="true"`; server renders only the `listfragment` when `HX-Request: true`, full page otherwise. 20 quotes/page.
- **line rows**: numbered form fields `speaker_N`, `speaker_new_N`, `text_N`; `static/app.js` clones the last row for "+ add line" and renumbers after add/remove so fields stay contiguous. the "+ new speaker…" select option posts value `__new__` and the typed name in `speaker_new_N`; unknown speakers are auto-created by the store.
- validation errors re-render the form as 422 with the error on top and **the typed input preserved** (read back from the posted form).
- date display: `dateFmt` template func → `friday 12th december 2025` (lowercase weekday/month, computed from the stored date, ordinal suffix).
- bidi: page is `lang=en dir=ltr`; every speaker/text/context element carries `dir="auto"`.
- "who's adding?" picker in the navbar → cookie `user` (1y, samesite=lax), `app.js` sets it and reloads; server falls back to `adam` for missing/unknown values and stamps it on every revision.
- `static/`: `embed.go` (go:embed), `style.css` (warm neutrals, system-ui, mobile-first single column), `app.js`, vendored `htmx.min.js` **v2.0.4** (unpkg) — no cdn at runtime.
- web tests (`internal/web/web_test.go`, httptest + in-memory store): empty state, list rendering incl. hebrew, create flow with inline new-speaker, validation error keeps input, update+delete, htmx fragment, pagination links, 404s, healthz, user cookie.
- curl smoke test done: create → 303 → quote page renders like the prompt.md example; delete → 303 → `/`; static assets serve with correct content types.

### step 4 — revisions + history/diff view (done)

- `store.Snapshot` (exported, was the unexported `snapshotJSON`) is the full before/after content stored in `revisions`; `ListRevisions(quoteID)` returns history newest first (`changed_at DESC, id DESC` — the id tiebreak matters because revisions created in the same second share a timestamp).
- `store.DiffSnapshots(before, after)` computes the field-level diff: `date` + `context` compared directly (empty→value = added, value→empty = removed), lines compared positionally (1-based labels `line 1`, `line 2`…, rendered as `speaker: text`); returns nil when either side is missing (create/delete revisions) and empty when nothing changed.
- quote page (`/quotes/{id}`): collapsible `<details class="history">` under the quote — one row per revision with user, kind ("added this quote" / "edited this quote"), time (`2 jan 2006, 15:04 utc`), and the diff: `<del>` before → `<ins>` after, both `dir="auto"`, dates rendered with the same `dateFmt` as the quote header. create revisions show just the meta line; delete revisions can't appear (the quote 404s) but stay recoverable from the db.
- css: warm palette diffs — struck text on soft red, added text on soft sage, revision rows separated by hairlines.
- tests: `TestListRevisions` (order, users, snapshot round-trip), `diff_test.go` (changed/added/removed/identical/missing-side), web `TestQuotePageHistory` (create as natalie + edit as adam via cookie, assert diff markup).
- curl smoke: create → edit → `/quotes/1` shows "adam edited this quote" with the three-change diff above "natalie added this quote".

### step 5 — json api + dedupe (done)

- handlers in `internal/web/api.go`, routes next to the ui ones: `GET /api/speakers`, `GET|POST /api/quotes`, `GET|PUT|DELETE /api/quotes/{id}` (`/healthz` existed since step 2). all responses json; errors are `{"error": "…"}` with a real status (400 bad json/params, 422 validation, 404, 500).
- `POST /api/quotes` accepts **one object or an array**. all items are validated before anything is written — one bad item fails the whole request with its index (`quotes[1]: date is required`) and nothing half-lands (retested: total unchanged after a failed chunk). response `{"created": […], "skipped": […]}` — 201 when anything was created, 200 when everything was skipped. unknown speakers auto-created; `user` field wins when it names a real user, else the `user` cookie, else adam.
- **dedupe**: migration `003_dedupe.sql` adds `quotes.content_hash` (sha256 over the normalized snapshot json — date + context + lines, whitespace trimmed, positions renumbered) + index. `store.FindDuplicate` is the lookup; create/update both (re)write the hash so it can't drift. rows from before the column get backfilled on every open (idempotent, indexed no-op) — tested by wiping hashes on a file db and reopening. `?dedupe=true` skips exact duplicates (also catches repeats *within* one chunk, since earlier creates are visible to later lookups); without the flag duplicates are allowed.
- `GET /api/quotes?speaker=&from=&to=&q=&limit=&offset=` → `{total, limit, offset, quotes}` (limit default 50, capped 200; from/to validated as yyyy-mm-dd; bad params → 400, not silently ignored). search hits the same fts5 trigram index as the ui, so `q=רמיקוב` works from curl too.
- store: `Validate` exported (same rules as the write path) so the api can answer 422 before writing.
- tests: `internal/store/dedupe_test.go` (duplicate / padded-whitespace / changed text / changed date+context, update re-hash, backfill-on-reopen), `internal/web/api_test.go` (single + bulk create, dedupe skip incl. mixed chunk, validation + chunk atomicity, list/filters/paging/bad params, speakers, put/delete/404s, user resolution body→cookie→adam).
- curl smoke test done (port 8099 — 8080 was taken): single create → 201, bulk create → 201, same bulk with `?dedupe=true` → 200 all skipped, list + search (`q=רמיקוב`) + speaker + date filters, get/put/delete/404, `/api/speakers`, validation → 422. server killed, temp db removed.

### step 6 — dockerfile + local docker test (done)

- `Dockerfile`: multi-stage. build stage `golang:1.26-alpine` (bumped from the 1.24 sketched above — go.mod requires go 1.26), `CGO_ENABLED=0 go build -trimpath -ldflags="-s -w"` → static stripped binary, ~14 mb. runtime stage `alpine:3.21`, non-root user **uid 1000** (matches host adam, so the dropbox bind at `/data` is writable), `QUOTES_DB=/data/quotes.db`, `EXPOSE 8080`, container `HEALTHCHECK` (busybox wget → `/healthz`).
- `.dockerignore` keeps `.git`, local dbs and logs out of the build context.
- verified three ways: (1) same-flags static binary built on the host and smoke-tested on port 8099 (healthz, api create/search/filters/delete, ui pages, static assets, dedupe skip); (2) real `docker build` + `docker run` by adam (docker on this host is root-only — adam isn't in the docker group): image healthy, api create 201, hebrew fts search hit, quote page renders, `quotes.db` appears in the host bind owned `1000:1000`, clean logs; (3) adam's second run via `sudo ./test.sh` confirmed the db **persists across container removals** when the bind dir is reused (quote ids 1–3 accumulated) and the container healthcheck reports `healthy`.
- static assets live under `/static/…` (`/static/htmx.min.js`, `/static/style.css`, `/static/app.js`) — easy to curl the bare filenames by mistake and get a 404.
- gotcha: pasting a multiline `curl -d '…json…'` into a terminal puts raw newlines inside json strings → `{"error":"invalid quote: invalid character '\n' in string literal"}`. paste artifact, not an app bug — keep json bodies on one line when testing by hand.
- cleanup done: smoke container removed, host port 8099 free, test db dir deleted.

### step 7 — coolify deploy + dns/cert verification (done)

- app: **quotes**, uuid `2gkvigdxu4hffdbx8acuhxsh`, project Arr (production), server `localhost` (`wtsx1zcfwfdlaczojjtfsppt`), public repo `adam-nx/quotes`, branch master, build pack dockerfile, port 8080, domain `https://quotes.adam-nx.uk`.
- the coolify mcp token **can update existing resources on the localhost server but not create new ones** ("only an admin can place resources…") and can't create projects; `manage_project` is unauthorized. adam created the app shell in the ui, but the wizard's defaults came out wrong (`git_branch=main`, `build_pack=railpack`, `ports_exposes=3000`) — all fixed via `manage_application action=update` (`git_branch=master`, `build_pack=dockerfile`, `ports_exposes=8080`, `domains=https://quotes.adam-nx.uk`, `name=quotes`). the ui "could not read the repository" error during creation was cosmetic — anonymous clone access was fine all along.
- persistent storage via `manage_storage action=create` with **`type: "file"`** (not persistent volume) + `fs_path: /home/adam/Dropbox/quotes`, `mount_path: /data`, `is_directory: true`; note `type: "file"` rejects a `name` field.
- first deploy (ef3cc35): built in **47 s**, healthy. verification: `/healthz` 200, `GET /api/quotes` valid json, http→https 302, letsencrypt cert **CN=quotes.adam-nx.uk** (dns-01, issued even while local dns was still stale — it doesn't need the a record to answer), and `~/Dropbox/quotes/quotes.db` created in the bind, owned `1000:1000`.
- dns path gotchas for next time: (1) only one record was needed thanks to the `*.home.adam-nx.uk` wildcard; (2) the first record adam added was **cloudflare-proxied (orange)** — resolves to 104.x/172.x edge IPs, unroutable to a lan origin and wrong for the private-access boundary; must be **dns-only (grey)**; (3) the fritz!box served stale **negative cache** for ~30 min (cloudflare SOA minimum = 1800) — proved by comparing zone serials in the cached SOA — so local resolution lagged public dns. none of these were app problems.

### step 8 — import existing quotes (done)

- sources: `~/Dropbox/quotes/File 17-12-2026, 15 51 11.txt` (louis) + `Tom.zip` → `Tom/Tom.md` (tom). milestone/firsts lists at the top of both files were **skipped** (not quotes); only conversational entries imported.
- decisions: speaker variants merged (Tom→תום, Louis→לואי, Adam/אדם→אבא, Lauren/לורן/אמא/Mummy/narrator→אמא, new speakers auto-created: סבתא, יסמין). date typos fixed heuristically (dd/mm/yyyy → ISO; `27/10/2027`→2026-10-27, `/07/2024`→2024-07-01).
- parsing: multiline/english lines in Tom.md (content outside the rtl divs) and speaker addressees folded into line text (`(לאבא) …`); narrator notes/stage directions kept as parenthesized lines; word-lists ("מילים מצחיקות של לואי") imported as their own quotes with the list as a line. narrative-only anecdotes kept with the story in `context` and the key phrase extracted as the child's line.
- imported **209 quotes** (125 tom + 84 louis) in 30-item chunks to `POST /api/quotes?dedupe=true`; verified: total 209, re-post idempotent (all skipped), hebrew fts finds nikud-differing text (רמיקוב→רמיקוּבּ), speaker+date filters work. import json kept nowhere — content lives in the db; sources remain in `~/Dropbox/quotes`.

### notes for later steps

- step 7 (coolify): dockerfile build works as-is; app listens on `$PORT` (coolify sets it), persistent bind `/home/adam/Dropbox/quotes` → `/data`.
