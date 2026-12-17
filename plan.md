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

1. [ ] store: migration 004 + milestones queries + unit tests
2. [ ] milestones import from the source files (dev db first, then prod)
3. [ ] QA report: db vs source files — review with natalie, fix stragglers
       via the api, re-run clean
4. [ ] web: `/milestones` page + navbar links
5. [ ] web: `/tom` + `/louis` preset lists (handleList base-path refactor)
6. [ ] web: landing page at `/` + list at `/quotes` + redirect old query urls
7. [ ] web: pager viewport fix
8. [ ] web: tap-to-edit + icon copy button + toast
9. [ ] web: hebrew right-alignment + css
10. [ ] tests + curl smoke per step (`PORT=8099`), `gofmt`/`go vet` clean,
        cleanup of dev servers/tmp dbs
11. [ ] commit + push, redeploy in coolify, verify prod (healthz, pages,
        db in the bind)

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