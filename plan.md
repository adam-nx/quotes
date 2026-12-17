# quotes — plan, phase 2

phase 1 (app, import, deploy) is done and live at **https://quotes.adam-nx.uk/** —
the durable manual for working on this repo lives in **agents.md**. this file
plans the next round: kid-centric navigation, the milestone lists from the
original source files, a friendlier landing page, and mobile reading/sharing
polish.

## decisions (from clarifications, 2026-12-17)

| topic | decision |
|---|---|
| landing | `/` becomes the quote-of-the-day landing page; the full list moves to `/quotes` |
| milestones storage | new `milestones` table (migration `004_milestones.sql`) + one-time import from the source files in `~/Dropbox/quotes/`; new milestones are added db-first for now |
| kid pages | `/tom` and `/louis` are preset views of the existing list (speaker filter baked in) — no separate data path |
| milestones page | one `/milestones` page with a section per kid (anchor per kid, linked from their pages) |
| alignment | decided server-side per quote: hebrew-dominant content → right-aligned card; `dir="auto"` per element stays for bidi |
| daily pick | deterministic per calendar day (hash of the date over the quote count) — stable across reloads, changes at midnight |
| tap action | tapping a quote card opens the **edit quote flow**; copying moves to a small icon-only button |
| qa | llm-assisted diff of the live api contents vs the original source files, fixes via the api |

## items

### 1. tom & louis pages

- routes `GET /tom`, `GET /louis` render the current list filtered to quotes
  containing ≥1 line by that speaker (same semantics as the speaker filter —
  mixed conversations with אמא/אבא/סבא show up too).
- refactor: `handleList` takes a base path + fixed speaker so the filter form
  action and pager urls keep the kid path (`/tom?page=2&month=…&q=…`) —
  `pageURL` gains a path argument.
- on kid pages the speaker dropdown is hidden (implied); month + search
  filters stay. htmx fragment behavior unchanged.
- navbar gains: tom, louis, milestones, all quotes. "+ add quote" stays.
- acceptance: `/tom` only quotes with a tom line; pager + filters keep the
  path; `/quotes?speaker=תום` still works.

### 2. milestones pages

- migration `004_milestones.sql`:

  ```sql
  CREATE TABLE milestones (
      id         INTEGER PRIMARY KEY,
      kid        TEXT NOT NULL CHECK (kid IN ('tom', 'louis')),
      date       TEXT NOT NULL,                   -- ISO yyyy-mm-dd
      approx     INTEGER NOT NULL DEFAULT 0,      -- "~" dates → "around …"
      text       TEXT NOT NULL,
      created_at TEXT NOT NULL
  );
  CREATE INDEX idx_milestones_kid_date ON milestones (kid, date);
  ```

- store: `ListMilestones()` (ordered by kid, date) + `CreateMilestone` for the
  import and future additions; unit tests like the rest of the store.
- **import (one-time)** from the source lists (same files the quote import
  skipped): louis = top of `File 17-12-2026, 15 51 11.txt` (birth line +
  milestone list), tom = top of `Tom.zip` → `Tom/Tom.md`.
  - dates normalized like the quote import (dd/mm/yyyy → ISO). known source
    typo: louis's `13/03/2024` planks entry sits between 13/01/2023 and
    18/03/2023 → **2023-03-13**.
  - `~`-prefixed dates (e.g. `~20/03/2023`) → `approx=1`, rendered
    "around march 2023".
  - birth lines ("born 06:14, 23/04/2019, 3.042kg" / "born 13:16,
    24/06/2022, 2.726kg") become each kid's first entry, time + weight kept
    in the text.
  - run into a dev db first, eyeball against the sources, then into the prod
    db (`~/Dropbox/quotes/quotes.db` — via the api/store on the live app or a
    local open of the file).
- page `GET /milestones`: two sections (tom, louis), each opened by the birth
  line then chronological; entries rendered like quote cards (`dateFmt`, +
  "around" prefix when approx, `dir="auto"` on text). linked from navbar +
  kid pages.
- acceptance: every source milestone present for both kids, dates correct
  incl. the typo fixup, approx dates read "around …".

### 3. landing page (quote of the day)

- `GET /{$}` becomes the landing: **quote of the day** — deterministic pick,
  seed = today's ISO date (host tz) hashed over the total quote count →
  `LIMIT 1 OFFSET n` by id. stable across reloads, changes at midnight, not
  random per load.
- new template set `landing.html`: the daily quote rendered like the quote
  page (link to `/quotes/{id}`), then simple links/cards: tom, louis,
  milestones, all quotes, + add quote.
- list handler moves to `GET /quotes` unchanged (filters, pager, htmx).
  old list urls — `/` with query params (`/?speaker=…&q=…`, bookmarks) —
  redirect to the same params on `/quotes`. bare `/` = landing.
- api untouched.
- acceptance: pick stable within the day, differs across days; `/quotes`
  behaves exactly as `/` did; every page reachable from the landing.

### 4. stable viewport when paging

- symptom: clicking "older →" / "← newer" swaps `#quotes-list` outerHTML;
  the browser keeps the old scroll offset, so you land near the bottom of the
  fresh (shorter/longer) page — feels like a jump.
- fix: htmx swap modifiers `hx-swap="outerHTML show:#quotes-list:top"` on the
  pager links (and the filter form's swap) so the top of the fresh list is
  scrolled into view after the swap. reproduce on the dev server first
  (8099), pick `show:#quotes-list:top` vs `show:window:top` by what behaves
  best with the sticky-ish topbar, keep it instant (no smooth).
- acceptance: pager click → viewport at top of the new list, no bottom jump;
  filter submits behave too; checked on mobile + desktop.

### 5. tap a quote → edit flow · copy button

- **tapping a quote card (list + kid pages + landing) opens the edit quote
  flow** — navigate to `/quotes/{id}/edit` (changed from the earlier
  copy-on-tap idea): the natural move while reading is "spot a mistake →
  fix it", exactly natalie's workflow.
- `static/app.js`: delegated click on `.quote`, quote id taken from the card;
  ignore clicks on `a` / `button` and any active text selection. the date
  link still goes to the quote view.
- **copy moves to a small icon-only button** on each card + the quote page:
  an inline svg copy glyph, no text, `aria-label="copy quote"`.
  it copies a shareable plain-text rendering, same format as the quote page —

  ```
  sunday 12th december 2025
  (משחקים רמיקוב)
  סבא: יש לנו עוד מה להוריד?
  לואי: לא
  ```

- clipboard via `navigator.clipboard.writeText` with an
  `execCommand('copy')` fallback for the plain-http lan origin; little
  "copied ✓" toast (`aria-live`), auto-hides.
- acceptance: tap opens edit; the icon button copies the full quote incl.
  hebrew; toast shows; links and edit/delete still work.

### 6. hebrew right-alignment

- today: `dir="auto"` per element handles bidi, but the block is left-aligned
  (ltr container) — hebrew quotes read better right-aligned.
- server-side detection: a quote is hebrew when the majority of its line text
  (+ context) matches `\p{Hebrew}` (Go regexp) → add class `he` on the
  `<article>`. css: `.quote.he { text-align: right }` (applies to date,
  context, lines — matching how whatsapp renders an rtl message);
  english-only quotes unchanged.
- same helper for milestone entries and the daily quote; `dir="auto"` stays
  on the inner elements — alignment and bidi are separate concerns. mixed
  quotes (hebrew card with an english line) still render the line's bidi
  correctly.
- acceptance: hebrew quotes right-aligned, english left, mixed lines correct;
  diff/history view unchanged.

### 7. QA report — db vs the original source files

- **natalie complained** (2026-12-17) that the db doesn't line up with the
  original quote files in `~/Dropbox/quotes/` — audit every entry.
- method: llm-assisted diff like the import — parse the conversational
  entries from both sources (`File 17-12-2026, 15 51 11.txt`,
  `Tom.zip` → `Tom/Tom.md`) with the same normalization rules (speaker
  merges, dd/mm/yyyy → ISO, folded addressees), pull the db via
  `GET /api/quotes` against the **live** app (no direct writes to the
  dropbox-backed db file), match by date + content.
- report: per source entry → matched / **missing from db** /
  **diverged** (dropped lines, wrong speaker, wrong date, text drift) /
  **extra in db**. written up as a plain markdown report for adam + natalie
  to review.
- fixes: stragglers corrected via the api (`PUT`/`DELETE`/re-`POST` with
  `?dedupe=true`), then the report regenerates clean.
- acceptance: report covers both files end to end; natalie's examples
  explained or fixed; re-run shows zero missing/diverged.

## build order

1. [x] store: migration 004 + milestones queries + unit tests
   — done 2026-12-17: `004_milestones.sql`, `Milestone` type +
     `CreateMilestone`/`ListMilestones` (ordered kid, date, id) in
     `internal/store/milestones.go`, tests in `milestones_test.go`
     (create+list order/grouping, validation incl. nothing half-lands);
     build/test/gofmt/vet clean. milestones schema noted in agents.md.
2. [x] milestones import from the source files (dev db first, then prod)
   — done 2026-12-17: **60 milestones in prod** (28 louis + 32 tom, incl.
     one birth line each — note the birth lines in the actual files are
     swapped vs. the order quoted above: louis born 13:16 24/06/2022
     2.726kg, tom born 6:14 23/04/2019 3.042kg, each from the top of
     their own file). typo fixup applied (louis planks 13/03/2024 →
     2023-03-13); ~ dates → approx=1 (louis 2023-03-20, tom 2020-03-28).
     imported via a throwaway `CreateMilestone` program (not kept in the
     repo), re-run is idempotent (skips same kid+date+text), 0 pre-existing
     rows, quotes/lines/speakers untouched (209 quotes verified via the
     live api). source quirks noted in agents.md.
3. [x] QA report: db vs source files — review with natalie, fix stragglers
       via the api, re-run clean
       — done 2026-12-17: full audit in `qa-report.md`. 209 source entries
       ↔ 209 quotes, 0 missing / 0 extra / no duplicates; one divergence
       (id 182 dropped stage direction) fixed via `PUT /api/quotes/182`,
       re-run clean. remaining verbatim diffs are documented import
       normalizations (speaker merges, addressee/stage folds, source typo
       fixes) — itemized in the report.
4. [x] web: `/milestones` page + navbar links
   — done 2026-12-17: `GET /milestones` (`internal/web/milestones.go`,
     template set `milestones.html`), read-only. one section per kid —
     **tom first, then louis** (older kid first; the handler groups
     `ListMilestones()` by kid itself, so the store's alphabetical order
     doesn't matter) — entries chronological ascending, so the birth line
     opens each section. approx dates render **"around march 2023"** via
     the new `dateFmtMonth` func, exact dates via `dateFmt`, `dir="auto"`
     on the text. navbar gained a **milestones** link only (tom/louis/all
     quotes links are later steps). tests: page (sections, order, birth
     lines, "around", dir="auto"), empty state, navbar link —
     build/test/fmt/vet clean; smoke on 8099 against a copy of the prod db.
5. [x] web: `/tom` + `/louis` preset lists (handleList base-path refactor)
   — done 2026-12-17: `handleList(basePath, speaker)` closure — routes
     `GET /{$}` (all quotes), `GET /tom` (תום), `GET /louis` (לואי);
     `pageURL(path, page, params)` keeps the kid path in pager urls, the
     filter form posts back to it (`action`/`hx-get` = `Filters.BasePath`),
     speaker dropdown hidden via `{{if not .Filters.FixedSpeaker}}` (month +
     search stay, htmx fragment unchanged), `FixedSpeaker` also keeps
     "clear filters" + the fixed speaker out of `Filters.Active`. kid pages
     carry `<h1>{{.Kid}}</h1>` + a "milestones →" link to `/milestones#tom`
     / `#louis` in the page head; navbar gained **tom** + **louis** links
     (no "all quotes" link — step 6). tests: prefilter incl. mixed
     conversations, dropdown hidden/present, pager + form + clear-filters
     keep the path, month/search on kid pages, htmx fragment on `/tom`,
     navbar links, milestones anchors. build/test/fmt/vet clean; smoke on
     8099 against a copy of the prod db (prod itself untouched — deploy is
     step 11).
6. [x] web: landing page at `/` + list at `/quotes` + redirect old query urls
   — done 2026-12-17: `GET /{$}` is now the quote-of-the-day landing
     (`internal/web/landing.go` + template set `landing.html`): the pick is
     deterministic — `store.DailyQuote(seed)` = **fnv-1a 64 of today's ISO
     date (host tz) mod the total quote count → `LIMIT 1 OFFSET n` ordered by
     id** — stable across reloads, changes at midnight. the full list moved
     to `GET /quotes` = `handleList("/quotes", "")` (filters, pager urls
     `/quotes?page=…`, htmx fragment unchanged); `/` with **any** query params
     (old bookmarks) **301**s to the same params on `/quotes`; bare `/` is the
     landing. navbar gained **all quotes**, landing links to tom/louis/
     milestones/all quotes/+ add quote, "← all quotes" back links now point at
     `/quotes`, delete redirects to `/quotes`. the pick is test-pinnable via
     the new `web.clock` var. build/test/fmt/vet clean; smoke on 8099 against
     a copy of the prod db (prod untouched — deploy is step 11).
7. [x] web: pager viewport fix
   — done 2026-12-17: `hx-swap="outerHTML show:#quotes-list:top"` on the pager
     links + filter form in `internal/web/templates/list.html` — applies to
     `/quotes`, `/tom`, `/louis` (all render the same listfragment); landing
     has no pager, untouched. **picked `show:#quotes-list:top` over
     `show:window:top`** because `.topbar` is not sticky (in-flow) — the
     modifier lands exactly at the top of the fresh list instead of re-scrolling
     past the page head + filter bar on every click; instant (no `smooth`).
     verified against vendored htmx **2.0.4** (supports `show:sel:top`).
     tests: `showTopSwap` const asserted on pager links (both pages) + the
     filter form. build/test/fmt/vet clean; smoke on 8099 against a copy of
     the prod db (modifier present, kid paths kept in fragment, static
     assets, /healthz, 404) — actual scroll behavior is the mobile+desktop
     eyeball step in acceptance.
8. [x] web: tap-to-edit + icon copy button + toast
   — done 2026-12-17: cards carry `data-id` (list, kid pages, landing — not
     the quote page) → delegated document click in app.js navigates to
     `/quotes/{id}/edit`, bailing on `a`/`button` clicks and non-collapsed
     selections; the date link still goes to the quote view. copy is an
     icon-only svg button (`aria-label="copy quote"`) whose **`data-copy`
     attribute carries the shareable plain text rendered server-side** by the
     new `plainFmt` template func (formatPlain: dateFmt date line, optional
     context, `speaker: text` per line — html/template leaves newlines raw in
     the quoted attribute and the browser decodes it all back verbatim, so
     hebrew/nikud survive without js reconstructing anything). clipboard =
     `navigator.clipboard.writeText` with a hidden-textarea
     `execCommand('copy')` fallback (plain-http lan origin); one `#toast`
     element in the layout (`aria-live="polite"`) says "copied ✓", re-clicks
     refresh the timer, auto-hides after 2s. milestone cards untouched (no
     data-id, no button). build/test/fmt/vet clean; smoke on 8099 vs a copy
     of the prod db; actual tap/toast behavior is the mobile+desktop eyeball
     step.
9. [x] web: hebrew right-alignment + css
   — done 2026-12-17: server-side detection in `internal/web/hebrew.go` —
     the `heClass` template func returns `" he"` when **hebrew letters are
     the majority of the letters** across the quote's context + all line
     texts (speaker names excluded; digits/punct/space/symbols ignored —
     `unicode.Is(unicode.Hebrew, …)`, same set as regexp `\p{Hebrew}`;
     pure digits/punct → false). the class lands on `<article
     class="quote…">` in listfragment, landing, quote page + milestone
     cards; css `.quote.he { text-align: right }` (block-level, inherits to
     date/context/lines — whatsapp-style). `dir="auto"` per element stays —
     a hebrew card with an english line still renders that line's bidi
     right. history/diff (`<details class="history">`) untouched. tests:
     isHebrew/heClass table + rendering on /quotes, /quotes/{id},
     /milestones, landing (pinned clock). build/test/fmt/vet clean; smoke
     on 8099 vs a copy of the prod db — 22 hebrew vs 18 english cards on
     /quotes (page 1+2), landing pick `he`, milestones 0 (all source
     milestone texts are english). actual rtl reading is the mobile+desktop
     eyeball step.
10. [x] tests + curl smoke per step (`PORT=8099`), `gofmt`/`go vet` clean,
        cleanup of dev servers/tmp dbs
        — done 2026-12-17: final consolidated sweep. full suite clean
        (`go build`, `go test ./... -count=1`, `gofmt -l .` empty,
        `go vet ./...`). end-to-end curl smoke on 8099 against a fresh
        empty db (/tmp/opencode/quotes-step10.db): every page renders
        (landing + quote of the day + links out, /quotes, /tom, /louis,
        /milestones with seeded test rows — both sections, anchors,
        "around …" approx dates, /quotes/new, quote view + history, edit
        form), form create with inline new speaker → 303 redirect, api
        single + bulk create, `?dedupe=true` re-post → 200 all skipped,
        bad item in a chunk → 422 with index + nothing half-lands,
        get/put/delete + 404s, user cookie stamps revisions, hebrew fts
        (`q=רמיקוב` + `q=מספר`), speaker/month/from/to filters (web + api),
        web + api paging, `/?…` → 301 preserving params, pager
        `hx-swap="outerHTML show:#quotes-list:top"` + kid paths kept on
        /tom,/louis, `data-id` + copy button + multiline `data-copy`
        payload, `he` class on hebrew-dominant cards (7 on /quotes page 1,
        quote page), htmx fragment has no `<html`, static assets with
        correct content types, `/healthz` 200, bogus paths 404.
        **nothing broken — no fixes needed** (three tooling mistakes of
        my own, not app bugs: form line fields are **0-indexed**
        (`speaker_0`/`text_0`); single-line greps miss the multiline
        `data-copy` attribute; and a throwaway seeder run without an
        explicit db path silently wrote to a **memory** db —
        `store.Open("")` is in-memory, the `./quotes.db` default lives in
        `cmd/quotes`). milestones had to be seeded into the dev
        db via a throwaway `CreateMilestone` runner (no api yet — noted in
        agents.md). cleanup done: server killed by exact pid, temp
        db/binary/log removed, /tmp/opencode empty, prod container
        untouched.
11. [x] commit + push, redeploy in coolify, verify prod (healthz, pages,
        db in the bind)
        — commit + push done 2026-12-17: `50b5722` (+ `86d5e68` plan tick)
          pushed to origin/master, checks green. coolify redeploy queued via
          mcp (deployment `ecac3kdx…`, 54s, finished, app running:healthy on
          `86d5e68`). prod verified: `/healthz` ok, `/api/quotes` valid json
          (209), http→https 302, letsencrypt cert for the exact hostname, db
          file present in the dropbox bind, every route live (`/` landing with
          quote of the day + links, `/quotes`, `/tom`, `/louis`, `/milestones`
          incl. birth lines + "around" dates, 301 `/?…` → `/quotes?…`), pager
          attrs + copy buttons + `he` classes present in prod html. transient
          404s on `/tom`/`/milestones` during the container swap settle within
          ~a minute. phase 2 concluded — remaining acceptance for adam +
          natalie: mobile + desktop eyeball (rtl alignment, tap-to-edit +
          copy on ios/android, pager scroll) + review of `qa-report.md`.

## testing / acceptance

- store tests: milestones create/list order + grouping.
- web tests: `/tom`+`/louis` prefilter + filters keep the path;
  `/milestones` renders both kids incl. "around" approx dates; landing pick
  deterministic (same day → same quote) + links out; `/` with query params
  redirects to `/quotes`; list behavior at `/quotes` unchanged (fragment,
  pager, 404s).
- curl smoke on 8099: every new route renders, filters + pager urls keep
  their path, `/healthz`, static assets.
- QA: report covers every source entry in both files; spot-check fixes
  against the raw sources; re-run regenerates clean.
- eyeball mobile + desktop (adam + natalie): rtl alignment, tap-to-edit +
  copy button on ios + android, pager scroll behavior.

## out of scope for now

- ui for adding/editing milestones (db-first; a form can come later)
- web-share-sheet integration (clipboard is enough for whatsapp-family use)
- per-line alignment inside a quote (per-quote only)
- auth, animations, anything flashy

## open items

1. none