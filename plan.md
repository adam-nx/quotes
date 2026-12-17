# quotes — plan, phase 3

phases 1 (app, import, deploy), 2 (kid pages, milestones, landing + quote of
the day, qa audit, tap-to-edit/copy, hebrew alignment) and 3 (nav menu,
/random page, date-heading alignment) are **done and live** at
**https://quotes.adam-nx.uk/** — the durable manual is **agents.md**, history
is in git. this file records the phase-3 plan and its outcome; one acceptance
item remains open: the human mobile + desktop eyeball by adam + natalie (nav
menu, random re-roll, aligned feed) — see open items.

## decisions (from clarifications, 2026-12-17)

| topic | decision |
|---|---|
| nav | `<details>`-based dropdown menu on **all** viewport sizes — brand + user picker stay in the bar, every page link collapses into the menu; no JS required to open/close |
| css framework | **stay hand-rolled** — analysis below; the pain points were two specific layout bugs, not framework-scale problems |
| random page | `GET /random` renders a random quote as its own page with an **"another →"** re-roll button (htmx swaps the card in place), not a redirect |
| date heading | the date heading is **always left-aligned** on every card; `.quote.he` right-aligns only the content (context + lines); the date heading also gets right padding so it can't overlap the corner copy button |

## items

### 1. navigation menu

- symptom: the topbar carries brand + 4 links + the user picker in one flex
  row — on mobile it wraps/cramps and renders badly.
- layout.html: replace `.topbar-nav` with one `<details class="menu">` +
  `<summary>` (a `☰` glyph + visually-hidden "menu" label — details/summary
  is keyboard-focusable, no JS needed) wrapping a `.menu-links` nav:

  ```
  home (/) · all quotes · tom · louis · milestones · random · + add quote
  ```

  "random" lands with item 2; "+ add quote" joins the menu (the list-page
  head button stays). brand + user picker remain in the topbar.
- style.css: summary reset (marker off, cursor pointer), the panel is an
  absolute-positioned dropdown card under the topbar (card bg, border,
  radius, shadow — same vars), column of links, same hover rules as today.
  keep the topbar in-flow/not sticky (the pager `show:#quotes-list:top`
  modifier depends on it — see agents.md).
- app.js (small): delegated document click closes any open `.menu` details
  when clicking outside it — nice-to-have polish, navigation itself is a
  full load so it self-closes anyway.
- tests: update the navbar-link assertions in `web_test.go` (links now in
  the menu markup), keep asserting all pages reachable from the layout.
- acceptance: every page reachable from the topbar on mobile + desktop;
  the bar no longer wraps; menu opens/closes with keyboard + tap.

### 2. random quote page

- symptom: the landing's quote of the day is deterministic — fun to browse
  more than one; add a dice roll.
- store (`internal/store/quotes.go`): `RandomQuote()` — random index over
  the total quote count (`crypto/rand`), resolved like `DailyQuote`:
  `ORDER BY id LIMIT 1 OFFSET n` (ids have gaps after deletes — never
  `id = n+1`). `ErrNotFound` on an empty store.
- web: `GET /random` + `random.html` template set — renders like the
  landing card: `heClass`, copybtn, `data-id` (tap-to-edit), link to
  `/quotes/{id}`. below it an **"another →"** button:
  `hx-get="/random" hx-target="#random-quote" hx-swap="outerHTML"` — plain
  `href="/random"` underneath, so no-js still re-rolls on a full load.
  empty store → the landing's empty state + add link.
- links in: the nav menu (item 1) and the `.landing-links` quick cards
  ("random quote").
- tests: seeded store → `GET /random` renders one of the seeded quotes
  (loop a few rolls); empty store → empty state; htmx fragment swap
  returns the card fragment; the "another →" attributes present.
- acceptance: rolling picks different quotes across clicks, hebrew cards
  render right-aligned content, tap-to-edit + copy still work from there.

### 3. date heading alignment fix

- symptom: since phase 2's `.quote.he { text-align: right }` is
  block-level, the **date heading inherits it** — hebrew-dominant cards
  show `sunday 12th december 2025` on the right, english cards on the left,
  so dates jump around while scrolling the feed.
- the date is lowercase english metadata, not quote content: it should sit
  in the same place on every card.
- style.css: keep `.quote.he { text-align: right }` for the block, add

  ```css
  .quote.he .date { text-align: left; }
  ```

  — so on hebrew cards only the content (context + lines) reads
  right-aligned, whatsapp-style; `dir="auto"` per element is untouched and
  mixed-line bidi still works. applies everywhere the card renders: list,
  kid pages, landing, quote page, milestones (currently 0 `he` milestone
  cards, but covered for free).
- **overlapping copy button (same bug family)**: the copy button is
  absolutely positioned in the card's top-right corner, so a
  right-aligned date heading (and long wrapped dates on narrow screens)
  runs underneath it. fix together with the alignment: reserve clearance
  on the date heading —

  ```css
  .quote .date { padding-right: 2rem; }  /* clears the corner copy glyph */
  ```

  — on every card, so the heading can never collide with the button;
  milestone cards have no copy button but the padding is harmless there.
- no template changes — pure css. existing `heClass` tests keep passing.
- acceptance: dates line up down the left edge of `/quotes` page after
  page, hebrew context + lines still right-aligned, **no date/copy-button
  overlap on narrow + wide screens**; eyeball mobile + desktop.

### 4. css framework — analysis, decision: no

will adopting a standard css framework help? the current pain points are
(1) the topbar layout — a ~10-line css problem (item 1) — and (2) the date
inheritance bug — a one-rule css fix (item 3). neither is a framework
problem. what each candidate would cost:

| framework | would help with | drawbacks |
|---|---|---|
| **tailwind** | consistent spacing/layout utilities, docs | **build step** — tailwind CLI/node in the docker image or a generated css to vendor; **rewrite of all 8 templates** + the markup-asserting tests; utility-class soup inside go templates; another dependency to keep patched |
| **pico / mvp (classless)** | drop-in, semantic html, forms/buttons for free | vendored ~30–60 kb asset; restyles **everything** — the warm neutral palette + card look would be fought back with css-var overrides; grid/centering defaults re-break layouts we just tuned (topbar, filters, pager) |
| **bootstrap / bulma** | components (we use none) | heavy markup + their js for nothing; biggest palette fight; class soup |

general drawbacks for any: the app embeds all static assets in the binary
with **no cdn dependency at runtime** (baseline decision) — a framework
becomes either a vendored blob to keep updated or a node toolchain grafted
onto a clean static go dockerfile; and rtl/hebrew handling stays custom
either way (frameworks don't do per-quote language detection).

decision: **stay hand-rolled** (484 lines, system-ui, palette via css
vars). the stylesheet stays small enough to reason about and the two real
bugs get fixed directly. revisit only if the ui grows real component
complexity (modals, tables, dashboards — none on the horizon).

## build order

1. [x] css: date heading always left + copy-button clearance (item 3) —
   two rules, eyeball the feed
   (done 2026-12-17: real class confirmed as `.date` — same as the plan's
   guess; added `.quote.he .date { text-align: left }` + `padding-right:
   2rem` on `.quote .date` in style.css. build + tests pass. feed still
   needs the eyeball on mobile + desktop from step 4/5.)
2. [x] layout + css + app.js: nav `<details>` menu, incl. menu link tests
   (done 2026-12-17: layout.html now has one `<details class="menu">` +
   `☰`/visually-hidden "menu" summary wrapping `.menu-links` — home, all
   quotes, tom, louis, milestones, + add quote (random deliberately left
   for step 3). brand + user picker stay in the bar; topbar kept in-flow
   (dropped `space-between`, picker now `margin-left: auto` so ☰ sits by
   the brand). css: summary marker reset, absolute dropdown card using
   the same vars, `.vh` utility. app.js: outside-click closes an open
   menu. web_test.go: the three navbar tests folded into one `TestNavMenu`
   asserting the menu markup + every link on all six pages. build, tests,
   gofmt, vet all clean.)
3. [x] store `RandomQuote()` + tests, then `GET /random` + `random.html`
   + "another →" re-roll + menu/landing links + tests
   (done 2026-12-17: `RandomQuote()` in store/quotes.go mirrors DailyQuote —
   crypto/rand index over the count, `ORDER BY id LIMIT 1 OFFSET n`. new
   internal/web/random.go + random.html: card renders like the landing pick
   (heClass, copybtn, data-id, link to /quotes/{id}) inside a
   `#random-quote` wrapper; "another →" is a primary button with
   `hx-get="/random" hx-target="#random-quote" hx-swap="outerHTML"` plus a
   muted plain `/random` link underneath (no-js fallback) — both inside the
   wrapper so the swapped fragment stays re-rollable. HX-Request returns
   just the randomfragment (heading stays put), full page otherwise. "random"
   added to the nav menu after milestones; "random quote" quick card on the
   landing. tests: store TestRandomQuote (real picks + lines, ≥2 distinct
   across 50 rolls, ErrNotFound empty), web renders/rerolls (20 rolls, ≥2
   distinct, all card wiring), empty state (no re-roll controls), htmx
   fragment; nav/landing/toast tests extended for /random. build, tests,
   gofmt, vet all clean.)
4. [x] full test + curl smoke sweep (`PORT=8099`, fresh temp db + a copy
   of prod), `gofmt`/`go vet`, cleanup of dev servers/tmp dbs
   (done 2026-12-17: gate clean — build + all tests pass, `gofmt -l`
   empty, vet clean. fresh-db smoke: seeded 23 quotes (form post 303 →
   redirect + 22-item bulk api), landing qotd + all quick links, /quotes
   filter bar + 0-indexed pager (20/20/3 across pages 0–2), 10 `he`
   cards matching the hebrew-dominant seed exactly, /random renders +
   re-rolls (6 distinct in 8 rolls) with `hx-get`/`hx-target` wiring,
   HX-Request fragment has no html/h1, menu has exactly the 7 links,
   static assets correct content types, 20 copy buttons on page 1,
   hebrew fts `q=רמיקוב` → 11, dedupe skip, 404, toast, quote detail
   history. prod-copy smoke (209/209 quotes): landing qotd → /quotes/22,
   9 `he` cards + left-aligned date headings on page 1, רמיקוב search →
   5, tom/louis 20 cards each, milestones 60 cards (tom first, both
   birth lines + "around" dates), /random rolls 6 distinct real quotes,
   `/?q=` 301 redirect intact. both servers killed by exact pid (incl.
   go-run child binaries), temp dbs removed, 8099 free, /tmp/opencode
   clean, prod untouched + healthy throughout. mobile/desktop eyeball
   still owed from step 5 acceptance.)
5. [x] commit + push, redeploy in coolify, verify prod (healthz, pages,
   db in the bind), update agents.md with the new routes/menu facts,
   tick this plan off
   (done 2026-12-17: code commit `8b328bf` pushed to origin master; coolify
   redeploy `eorvorajfwq8ui9ueesqpkoc` finished in ~64s on 8b328bf, healthy.
   prod verified: `/healthz` 200, http→https 302, letsencrypt cert
   (CN=quotes.adam-nx.uk, issuer Let's Encrypt — not the traefik default),
   landing renders + "random quote" quick card, `/random` returns real
   quotes (data-id'd card, he-class wiring) and "another →" re-rolls —
   htmx fragment requests swap just the randomfragment, 3 rolls → 3
   distinct ids; `/quotes` renders; nav `<details class="menu">` with all
   7 links; `GET /api/quotes` valid json, total 209; db present in the bind
   (`~/Dropbox/quotes/quotes.db`). agents.md updated with the phase-3
   facts (nav menu, /random + RandomQuote, date-heading css, new tests).
   remaining: the adam + natalie mobile+desktop eyeball.)

## testing / acceptance

- store: `RandomQuote` returns a real quote, different picks across calls,
  `ErrNotFound` on empty.
- web: `/random` renders + re-rolls (plain + htmx), empty state; menu in
  the layout with every page reachable; date alignment eyeballed on
  `/quotes` — dates down the left edge, hebrew content right-aligned.
- curl smoke on 8099 vs a copy of the prod db: every route renders, copy
  button + `data-id` + `he` classes intact, `/healthz`, static assets.
- eyeball mobile + desktop (adam + natalie): menu, random re-roll, the
  aligned feed.

## out of scope for now

- milestone add/edit ui (still db-first)
- web-share-sheet integration
- search/ui beyond the current filter bar
- per-line alignment inside a quote (per-quote only)
- auth, animations, anything flashy

## open items

1. acceptance eyeball from adam + natalie (mobile + desktop): nav menu,
   /random re-roll, the left-aligned date feed.