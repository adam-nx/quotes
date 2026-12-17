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
- db runs in wal mode; single file at `/data/quotes.db` inside the container.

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
static/                   — style.css, htmx.min.js (go:embed)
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
   - persistent storage: host bind `/home/adam/quotes-data` → `/data` (db at `/data/quotes.db`) — adam-owned host path so the future dropbox backup needs no sudo
   - domain `https://quotes.adam-nx.uk`, letsencrypt resolver
4. **verify** (separately, per the stack manual): dns from host + router (watch for fritz!box rebind protection — add an exception like the existing hostnames if nxdomain), cert is valid for the exact name (not `TRAEFIK DEFAULT CERT`), `/healthz` 200, api roundtrip via curl.

## build order

1. scaffold: go module, store + schema + migrations, seed users/speakers
2. web: list, add, edit, delete (htmx) + basic css
3. filters + fts5 search
4. revisions + history/diff view
5. json api + dedupe + `/healthz`
6. dockerfile, test locally
7. coolify deploy + dns/cert verification
8. import existing quotes through the api (llm-assisted)

## testing / acceptance

- go unit tests for the store: crud, fts search (hebrew + english + typo), dedupe, revisions
- curl checklist: single + bulk create, get/put/delete, search, filters, dedupe skip
- eyeball mobile + desktop rendering (adam + natalie)

## out of scope for now

- backups (adam will wire dropbox to the host path later)
- authentication (vpn-only is the access boundary)
- attachments, multiple libraries, anything flashy

## open items

1. **git remote for coolify** — options: private github repo + coolify deploy key (recommended; repo has no secrets anyway), or public repo. no `gh` cli is installed on this host, so either you create the repo, or i push to a remote you point me at.
2. **cloudflare dns records** — need to be added by adam (the traefik dns-01 token can't create records).
3. fritz!box rebind exception for the new hostname — only if resolution fails from the lan.
