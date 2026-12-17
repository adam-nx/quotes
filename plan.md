# quotes — plan-bidi: hebrew rendering vs web standards

investigation (2026-12-17): how sites that display hebrew text handle bidi
(primary live example: **he.wikisource.org** main page — raw html inspected),
what w3c/mdn say, and where this project's strategy agrees or diverges.
conclusions + recommendations below; nothing here is implemented yet.

## what the reference sites do

### he.wikisource.org — the monolingual hebrew pattern

- `<html lang="he" dir="rtl">` — **direction is set once at the root** and
  the entire ui inherits it: nav, menus, headings, search box all mirrored
  right-to-left.
- almost no other bidi markup in 280 kb of html: **6 explicit `dir="rtl"` + 1
  `dir="ltr"` overrides, and 2 `<bdi dir="rtl">`** (category-tree gadget
  labels — bidi isolation of hebrew titles inside ltr-ish bits). there is no
  `dir="auto"` anywhere and no `unicode-bidi` css — content language is known
  in advance (one language per wiki), so nothing needs guessing.
- dedicated hebrew webfonts: `font-family: Alef` (headings) and
  `David,serif` (the classic israeli serif) — tuned for hebrew reading,
  not system fallbacks.

the lesson: a monolingual hebrew site solves bidi **once, at page level**.
none of that machinery applies per-content, because none of its content is
mixed with a different chrome language.

### w3c / mdn — the mixed-content pattern (this app's situation)

- **set `dir` explicitly on the root** — done here (`<html lang="en"
  dir="ltr">`), correct for the english chrome (mdn: even single-script
  pages should set it; `lang` does not imply direction).
- **`dir="auto"` for content of unknown direction** (user input) — first
  strongly-typed character decides the base direction. mdn: "should be used
  for data with an unknown directionality, like data coming from user
  input".
- **the html spec's chat example is literally this app's data shape** —
  `<p dir="auto"><bdi>S</bdi>: <span class="msg">…</span></p>` (w3c
  qa-html-dir). note: `dir="auto"` sits on the **whole line**, and the
  speaker name is `<bdi>`-isolated, so hebrew lines flip base direction and
  the speaker lands at the **right** edge.
- **prefer the `dir` attribute over css `direction`** when direction is
  semantic (mdn): the attribute works without css, participates in dom
  semantics (`.dir`, form controls, `:dir()`).
- **mark content language with `lang`** — screen-reader pronunciation, font
  selection, translation tooling.

## what quotes does today

- `<html lang="en" dir="ltr">` + english ui copy — right call for a mixed
  household app; the wikisource page-level-rtl pattern does not apply.
- per-element `dir="auto"` on speaker/text/context spans, all form inputs,
  the search box, and the history diff — each such element is a **bidi
  isolate** (mdn: "directionally isolates its contents"), so mixed lines
  render correctly inside any card. this matches the w3c user-generated
  content guidance.
- `heClass` (majority vote: hebrew letters vs other letters, speaker names
  excluded) → `class="quote he"` → **`text-align: right`** — block
  alignment only, `direction` stays ltr everywhere. dates are pinned left
  (`.quote.he .date { text-align: left }`, phase 3).

## comparison

| aspect | wikisource / standard | quotes today | verdict |
|---|---|---|---|
| page direction | `dir="rtl"` on root, whole ui mirrored | `dir="ltr"` on root | ✓ correct — english chrome, mixed content; don't adopt |
| unknown-direction content | `dir="auto"` on the wrapping element | `dir="auto"` on each span/input | ✓ matches guidance |
| **line/paragraph base direction** | spec chat example: `dir="auto"` on the whole line → rtl lines flip run order | **none — `text-align: right` only** | **← the gap, see item 1** |
| detection heuristic | first-strong (dir="auto") | majority vote, speakers excluded | ✓ majority is *more* robust here (see item 1); keep |
| attribute vs css | prefer `dir` attribute for semantic direction | css class only | fold into item 1 |
| language metadata | `lang="he"` everywhere | no `lang` on hebrew content | item 2 |
| fonts | hebrew webfonts (alef, david), tuned | system-ui stack | ✓ no change — system fonts cover hebrew on all target platforms |
| bidi isolation of names | `<bdi>` in mixed inline strings | speaker spans carry `dir="auto"` (isolate) | ✓ no change needed |

## the gap: alignment without direction

`text-align: right` **cannot reorder inline runs** — only `direction` does
(mdn, dir attribute: base direction "is used to order runs of text"). on a
`.he` card today, every line still lays out `speaker`, `": "`, `text`
left-to-right (the spans are isolates ordered by the still-ltr container),
packed against the right edge. so on hebrew cards the **speaker name sits to
the *left* of the text** — a hebrew reader scanning right-to-left hits the
text first and the attribution last. that is the **mirror image of the
hebrew whatsapp convention** the phase-2 design was chasing: there, the
speaker sits at the right edge and the text flows leftward from the colon.

**confirmed with adam (2026-12-17): this is a reversal, not a taste call.**
the line's semantic order is always speaker, colon, text — laid out ltr
that reads "speaker: blah" with the speaker at the left edge; flipped to
rtl it must show the speaker at the **right** edge with the text flowing
leftward from the colon. today's `.he` cards keep the ltr run order and
just pack the line against the right edge, so the speaker lands on the
wrong side of its own text:

| card | speaker today | correct |
|---|---|---|
| english (no class) | left edge, text after the colon ✓ | same |
| `.he` | **left** of the text, line packed right — reversed | **right** edge, text flowing left of the colon |

## recommendations

### 1. `dir="rtl"` on he cards — decided (adam, 2026-12-17): fix the reversal

flip the **base direction** of hebrew-dominant cards, gated on the existing
`heClass` majority heuristic — don't touch the per-element `dir="auto"`
isolation.

why card-level and not the spec's per-line pattern: **every speaker name in
the db is hebrew** (תום, לואי, אבא, אמא, סבא, סבתא, יסמין), so per-line
`dir="auto"` would flip *every* line rtl — including english text lines
inside english-dominant quotes (first strong char = the speaker name) —
making mixed cards ragged. card-level `dir="auto"` is worse: first-strong
fires on the context or first line's leading char, so an english context
(`(playing remy cube)`) + hebrew lines reads ltr. the majority vote at card
granularity is the robust middle: whole hebrew cards read right-to-left,
english cards are untouched, and any english line inside a he card still
isolates via its own `dir="auto"`.

- **implementation**: new template func `heDir(v any) string` → ` dir="rtl"`
  when `heClass` would say he, `""` otherwise (share the type switch /
  `quoteTexts`; keep `heClass` itself untouched so its tests keep passing).
  templates gain the attribute next to the class in all five card spots:
  `list.html` (listfragment), `quote.html`, `landing.html`, `random.html`
  (randomfragment), `milestones.html`.
- **css**: no change required — keep `.quote.he { text-align: right }`
  (now it agrees with the base direction; explicit beats relying on
  `start`). `.quote.he .date { text-align: left }` is physical → the date
  still pins to the left edge; its content is pure english so it renders
  identically under an rtl base.
- **known effects, all fine**: edit/delete `.actions` on he quote pages
  flip to rtl order (edit lands at the right — consistent with the flipped
  card); the corner copy button is `position: absolute` (physical) → stays
  put; the `padding-right: 2rem` date clearance is unaffected;
  digit-punctuation-only lines ("13:16, 2.726") fall back ltr under
  `dir="auto"` and render correctly inside an rtl card.
- use the **attribute, not css `direction`** — mdn's recommendation for
  semantic direction, and it keeps the whole mechanism server-rendered and
  testable.

### 2. `lang="he"` on he cards — cheap, fold into item 1

same template func returns both (` dir="rtl" lang="he"`): screen readers
switch to hebrew pronunciation for the card, browsers can pick hebrew
fonts/voices. per-line `lang` detection is the letter of the w3c law but is
overkill here — cards are majority-hebrew by definition when the attrs fire.

### 3. line-height for nikud — verify on devices, then decide

the db preserves **nikud** (e.g. רמיקוּבּ), and hebrew diacritics stack
vertically. body line-height 1.55 can clip or crowd them depending on the
platform's system font. wikisource sidesteps this by shipping tuned hebrew
webfonts — not worth vendoring fonts for a family app. check on the actual
devices (android + iphone); if clipping, bump `.line .text`, `.context` and
milestone `.text` to ~1.7 (not body-wide).

### 4. explicit non-goals (recording what we are *not* adopting)

- **no page-level rtl** — wikisource's whole-ui mirroring fits monolingual
  hebrew sites; this app's chrome and audience are english.
- **no hebrew webfonts** — the system stack covers hebrew everywhere the
  family browses from.
- **no per-line/per-paragraph flipping** — a quote stays one coherent block
  (phase-2 decision; "per-line alignment inside a quote" already out of
  scope in plan.md).
- **no `<bdi>`** — the speaker spans already carry `dir="auto"`, which
  isolates their contents the same way; `<bdi>` would be redundant markup.
- **logical css properties audit** — not needed: the chrome is ltr-only by
  design, and the two deliberate physical rules (`.date` pin, corner
  copy button) are exactly the parts that *should* stay physical when a
  card flips.

## build order

1. [x] web: `heDir` func (shared with `heClass`) + unit tests mirroring the
   `hebrew_test.go` table; wire `{{heDir .}}` into the five card templates
   (done 2026-12-17: `heDir` in internal/web/hebrew.go shares the type
   switch/`quoteTexts` with `heClass` (untouched), returns ` dir="rtl"
   lang="he"`; registered via `template.HTMLAttr` in web.go — html/template
   rejects a plain string in attribute position. `{{heDir .}}` wired into
   list/quote/landing/random/milestones.html next to `{{heClass .}}`.)
2. [x] tests: extend the web_test card assertions — `dir="rtl" lang="he"`
   present on he cards, absent on english ones; existing `heClass` +
   milestone/landing/random assertions keep passing untouched
   (done 2026-12-17: TestHeDir table (he/en/mixed/nikud/digits/nil) +
   card assertions in web_test.go updated to
   `<article class="quote he" dir="rtl" lang="he"…>`.)
3. [x] full sweep: build, `go test ./... -count=1`, `gofmt -l .`,
   `go vet ./...`, curl smoke on **8099** against a copy of the prod db
   (speaker lands right of the colon on he cards, dates still left,
   english cards byte-identical), cleanup of dev servers + temp dbs
   (done 2026-12-17: gate clean — build, all tests, gofmt, vet; smoke
   against a prod-db copy confirmed he cards render `dir="rtl" lang="he"`
   with the speaker right of the colon, dates still left, english cards
   unchanged. servers killed by exact pid, temp dbs removed.)
4. [ ] eyeball mobile + desktop (adam + natalie) — acceptance of the fix:
   speaker lands right of the colon on he cards, dates still down the left
   edge, english cards unchanged, no regressions in copy/tap-to-edit. the
   reversal is already confirmed as a bug (see the gap), so this is sign-off
   on the rendering, not a decision gate.
   (automated rendering checks done in step 3; the human eyeball remains
   owed, plus the nikud line-height check from item 3 of the comparison.)
5. [x] commit/push/redeploy in coolify, update the agents.md "hebrew
   right-alignment" section with the new facts
   (done 2026-12-17: commits d88259c (heDir fix) + 69c5747 (page-head
   spacing) pushed to master; agents.md updated (heDir section + spacing
   note). coolify deploy `i2w2ytuhmedvpvqiqis4hldz` on 82bcf5b finished
   in 56s, healthy. prod verified: `/healthz` 200, http→https 302,
   `GET /api/quotes` valid json (total 209), he cards on `/quotes` carry
   `dir="rtl" lang="he"` (9 on page 1) while english cards don't, served
   style.css has the `.page-head` `margin-bottom: 1rem`. remaining: the
   human eyeballs — he-card rendering (step 4) + list-page spacing on
   mobile/desktop.)

## testing / acceptance

- hebrew card: speaker name renders at the **right** edge of its line,
  colon, text flowing leftward; english card unchanged; an english line
  inside a he card still bidi-isolates (`dir="auto"` per element).
- dates stay down the left edge on every card, he or not.
- copy button, tap-to-edit, `data-id` wiring unaffected (physical
  positioning).
- `plainFmt` copy payload unchanged — plain text, no markup involved.
- mobile + desktop eyeball per the usual acceptance.

## out of scope

- hebrew milestones ui (milestones are english-only today; the same `heDir`
  template spot covers them for free if one is ever added db-first)
- per-line language metadata, `<bdi>` in chrome strings (no hebrew appears
  in chrome strings today)
- rtl chrome / translated ui

## open items

1. none — the item-1 direction question is settled (adam confirmed the
   current speaker-at-left rendering on he cards is reversed, 2026-12-17);
   remaining check is the nikud line-height eyeball (item 3) on real devices.

## another ask (2026-12-17): + add quote button spacing on /quotes

on `https://quotes.adam-nx.uk/quotes?page=1` the **+ add quote** button has
no spacing around it — it visually touches the `search…` box and the
`filter` button.

- **cause** (confirmed in style.css/templates, not guessed): `.page-head`
  (list.html: h1 left, `+ add quote` right) has **no bottom margin**, and the
  `.filters` form directly beneath it opens with `margin: 0 0 1rem` — no top
  margin — so the two rows sit flush. the button sits at the right end of the
  page head, directly above the flex-grown search box + the far-right filter
  button.
- **fix**: one css rule — `margin-bottom: 1rem` on `.page-head`. it's used
  only in `list.html`, so `/quotes` + `/tom` + `/louis` all get the gap;
  quote/milestones pages don't render `.page-head` and are unaffected. no
  markup/template change, `?page=1` is irrelevant (every page of the list is
  the same layout).
- **build order**: [x] css rule → [ ] eyeball mobile + desktop on the three
  list pages → [x] commit/push/redeploy, note it in agents.md.
  (done 2026-12-17: `margin-bottom: 1rem` added to `.page-head` in
  style.css (commit 69c5747); agents.md note added. human eyeball on
  /quotes, /tom, /louis remains owed.)

## ask (2026-12-17): random page — controls above the quote card

on `/random` the re-roll controls ("another →" primary button + the no-js
muted `/random` link) render **below** the quote card, inside the
`#random-quote` wrapper. the card's height varies per roll (quotes range
from one line to many lines + context), and each "another →" press htmx-swaps
the whole wrapper (`hx-swap="outerHTML"`), so the controls land at a
different height every roll — they move up and down under the finger.

- **fix**: move the controls **above** the card in the `randomfragment`
  template (`internal/web/templates/random.html`): the button + muted link
  come first inside `{{with .Quote}}`, the `<article>` after. the
  "open this quote →" `.back` link stays **below** the card — its target
  changes per roll, it's per-quote content, not a control.
- **keep inside the wrapper**: everything stays inside `#random-quote` —
  the swap target must carry the fresh roll's controls or the swapped
  fragment stops being re-rollable (the reason both sit in the fragment
  today).
- **empty state**: controls render only `{{with .Quote}}` — the empty
  branch keeps just the add link, no re-roll (unchanged).
- **spacing**: `.btn` has no margin of its own; wrap the button + link in a
  `div.random-controls` (or add a bottom margin) so they clear the card —
  likely `margin-bottom: 1rem`, matching `.page-head`'s spacing.
- **tests**: the existing assertions are `strings.Contains` (the
  `rerollBtn` const and the muted link don't change text) so they pass
  untouched; add an order assertion — index of the button < index of
  `class="quote` in the fragment (both the full page and the htmx
  fragment).
- **build order**:
  1. [x] template: controls above the article in `randomfragment` (+ the
     small css rule).
     (done 2026-12-17: random.html — button + muted link wrapped in
     `div.random-controls` moved above the `<article>`, inside `{{with
     .Quote}}` so the empty state offers no re-roll; `.back` link stays
     below the card, comment updated; `.random-controls { margin-bottom:
     1rem }` added to style.css next to the landing-links section. markup
     byte-identical, build/test/gofmt/vet green.)
  2. [x] web test: controls precede the card; existing random tests keep
     passing untouched.
     (done 2026-12-17: `TestRandomPageControlsAboveCard` in web_test.go —
     `strings.Index` of `rerollBtn` < index of `class="quote`, asserted on
     the full page + the htmx fragment, plus the `random-controls` wrapper;
     build/test/gofmt/vet green.)
  3. [x] smoke: dev server on a picked high-range port, roll several quotes
     of different lengths, confirm the button stays put; kill server +
     remove temp db.
      (done 2026-12-17: dev server on port 8365, pid verified via
      /proc/<pid>/exe before killing; 4 seeded quotes of varying heights
      (1, 4 and 7 lines + a context+hebrew one); 8 rolls of `/random` plus
      the htmx fragment all render `random-controls` above the card with
      "another →" + "open this quote →" present, 3 distinct quote ids
      across rolls; style.css serves `.random-controls`; server killed by
      exact pid, temp db + log removed, port re-checked free.)
  4. [x] commit/push/redeploy in coolify, update the agents.md random-page
     section ("both sit inside the wrapper" → controls above the card).
     (done 2026-12-17: commit 0f52716 pushed to master — template + test +
     css + agents.md section updated ("both sit in a `.random-controls` div
     above the card", the `.back` link stays below, still inside the
     wrapper) + this plan section in one commit. coolify deploy
     `lyjc7s0a4zkpbcismd4dtzo2` on 0f52716 finished in 64s, healthy. prod
     verified: `/healthz` 200, http→https 302, `GET /api/quotes` valid json
     (total 209), `/random` renders `class="random-controls"` + the
     "another →" button before `class="quote` with "open this quote →"
     after it, served style.css carries the `.random-controls` rule.)

## decision record (2026-12-17): "who's adding?" persistence — cookie, done

the adam/natalie picker is **already persisted, via cookie** — nothing to
build. recorded here so it's not re-planned:

- `static/app.js`: the `#user-select` change handler sets a **`user` cookie
  (1 year, samesite=lax)** with the pick and reloads the page.
- `internal/web/web.go` `userFromRequest`: every write path resolves the
  acting user as **body `user` field → `user` cookie → `adam`** (web forms +
  the api alike); unknown/missing values fall back to `adam`.
- the picker select is pre-selected from the cookie (`TestUserCookie`
  asserts natalie sticks + unknown values fall back).
- **why a cookie (vs the alternatives)**:
  - **localStorage** — the pick has to reach the *server* (it stamps
    revisions on every write), so a js-only store would still need a
    query param or an extra round trip; pointless when the cookie rides
    along on every request for free.
  - **server-side accounts/login** — the app is authless by design
    (vpn-only boundary, fixed household users); a per-device pick is
    exactly the right grain — two people, two phones, each remembers
    their own.
  - **no-js caveat** (accepted): without js the picker doesn't persist —
    fine; without js you'd be re-picking per form post anyway.
- verdict: **cookie is correct and shipped. no changes.**

## ask (2026-12-17): milestones add/edit ui — minimal scope

milestones were db-first since the import: 60 rows in prod, no way to add
or fix one from the app. this adds the minimal ui for it, scope agreed
upfront: **add + edit only** — no delete button, no revision history, no
migration (milestones stay revision-less; nothing records the acting
user), ui copy lowercase english like the rest of the app.

- **store**: `GetMilestone(id)` (ErrNotFound on missing, mirrors GetQuote)
  and `UpdateMilestone(id, kid, date, approx, text)` — load-or-404, same
  validation as create, text trimmed, created_at untouched. kid changes are
  allowed at the store level but the ui doesn't offer them.
- **routes**: `GET/POST /milestones/{kid}/new` (kid from the path,
  `kidBirth` validates, unknown kid → 404) and `GET/POST
  /milestones/{id}/edit`. the edit path follows the quote convention
  (`/quotes/{id}/edit`), **not** the first-sketched
  `/milestones/edit/{id}` — that shape overlaps `{kid}/new` on
  `/milestones/edit/new` with no specificity winner, and the go 1.22 mux
  **panics** at registration (found by the gate run, not guessed).
- **templates**: one new set, `milestones-form.html`, serving both new and
  edit the way form.html serves quote new+edit. fields: date (`type="date"`,
  today pre-filled), approx checkbox ("~ approximate date" — approx dates
  render the full date with a "~" prefix on the kid pages), text textarea. 422 re-render keeps
  the error on top + typed input, success redirects to `/milestones/{kid}`.
- **kid page**: "+ add milestone" primary button in the existing `.page-head`
  (same pattern as "+ add quote" in list.html) + a muted "edit" link at the
  end of each `.tl-meta` row (inside the `dir="ltr"` row, so the rtl flip
  on hebrew entries never touches it).
- **css**: `label.check` (checkbox labels — the global
  `input { width: 100% }` would blow the box up) + a `textarea` rule; no
  other layout changes.

build order:

1. [x] store: `GetMilestone` + `UpdateMilestone` + tests (found/not-found,
   validation, fields change, created_at untouched, approx flips both
   ways).
   (done 2026-12-17: internal/store/milestones.go +
   milestones_test.go — `TestGetMilestone`, `TestUpdateMilestone`.)
2. [x] web: routes, `milestones_form.go` handlers, `milestones-form.html`
   set, kid-page add button + edit links, css.
   (done 2026-12-17: internal/web/milestones_form.go, web.go routes +
   template-set registration, milestones-kid.html, style.css. edit route
   reshaped to `/milestones/{id}/edit` after the mux-conflict panic above.)
3. [x] web tests: new form both kids + 404s, create incl. approx (→
   ~-prefixed date + ~chip), 422 keeps input, edit pre-fill + update, unknown id
   404s, kid-page add button + edit links, routing test proving the
   2-segment kid page and both 3-segment routes coexist.
   (done 2026-12-17: `TestMilestoneNewForm`, `TestMilestoneCreateFlow`,
   `TestMilestoneCreateValidationKeepsInput`, `TestMilestoneEditFlow`,
   `TestMilestoneEditNotFound`, `TestMilestonesKidPageHasAddAndEditLinks`,
   `TestMilestonesRouting` + the `seedMilestone` helper in web_test.go.)
4. [x] gates: build, `go test ./... -count=1`, `gofmt -l .`, `go vet ./...`
   — all green.
5. [x] dev-server smoke on a picked high-range port: healthz, both new
   forms, create (approx) → kid page with the ~-prefixed date + ~chip, edit form
   pre-fill, edit post → kid page updated, 422s keep input, 404s, server
   killed by exact verified pid (prod container untouched), temp db +
   logs removed.
6. [x] docs: AGENTS.md (store milestones bullet, pages list, milestones
   pages + new forms section, testing bullets) + this plan section.
7. [ ] commit/push to master — **no coolify deploy**: one deploy covering
   this and the next task happens after review.

out of scope (still true): delete (db/store-only), revisions/user stamping
for milestones, moving a milestone between kids from the ui, fts/dedupe for
milestones.

## ask (2026-12-17): fix milestones timeline misalignment

the connecting line on `/milestones/{kid}` ran 2px left of the dot centers —
visibly kinked where it met each dot.

diagnosis: the global reset was `* { box-sizing: border-box }`, and the
universal selector does not match pseudo-elements. so the dot
(`.tl-item::before`, `width/height: 11px`, `border: 2px solid var(--accent)`)
was content-box → rendered 11+2+2 = 15px, spanning x 0–15, center x = 7.5px.
the line (`.tl-item::after`, `left: 4.5px`, `width: 2px`) centers at
x = 5.5px — correct for an 11px dot, 2px off the real 7.5px center. the
line's `top: calc(0.42rem + 11px)` also assumed an 11px dot; the real dot
bottom is `calc(0.42rem + 15px)` — masked by the dot's opaque `var(--card)`
background, but the comment math had to hold again after the fix.

fix: extend the reset to the standard
`*, *::before, *::after { box-sizing: border-box }` with a comment. after
that every timeline offset is exactly what its comment claims — no offset
changes, no compensation elsewhere. verified the stylesheet's only
functional pseudo-elements are the four `.tl-item` ones (`::before`,
`.birth::before` background-only, `::after`, `:last-child::after` — the
line has no padding/border so it was unaffected either way); nothing else
changes size.

build order:

1. [x] fix: extend the box-sizing reset to pseudo-elements in style.css
   (with the comment explaining why).
2. [x] gates: `go build ./...`, `go test ./... -count=1`, `gofmt -l .`
   (empty), `go vet ./...` — all green.
3. [x] dev-server smoke on a picked high-range port (8824, verified free):
   healthz ok, `/static/style.css` serves the new reset, `/milestones`
   200; responder verified by exe path, killed by exact pid, temp db
   removed. no browser screenshots (headless firefox fails on this host —
   RenderCompositorSWGL no-dt).
4. [x] docs: AGENTS.md timeline paragraph (the reset + what it fixed) +
   this plan section.
5. [ ] commit/push to master — **no coolify deploy**: visual acceptance is
   adam's eyeball on prod after review, deployment happens then.

## ask (2026-12-17): home page redesign — "less is more"

two confirmed design decisions from adam:

1. **"+ add quote" moves into the topbar, next to the "who's adding"
   picker** — global, and the duplicates go away:
   - layout.html: `.btn primary` link to `/quotes/new` before the
     `#user-select` picker; the `margin-left: auto` moved from
     `.user-picker` to `.topbar-add` so the pair groups right (the picker
     stays at the far-right corner).
   - the button rides the layout template, so it shows on **every page**;
     the duplicate buttons in the `.page-head` of `/quotes`, `/tom`,
     `/louis` (list.html) are removed — the `.page-head` markup stays
     (kid pages use it for h1 + "milestones →"; the
     `margin-bottom: 1rem` spacing rule stays).
   - **mobile**: on ~360px phones brand + menu + full button + picker
     overflow, so the word "quote" is wrapped in a `.topbar-add-word`
     span that hides below `@media (max-width: 420px)` — the button reads
     "+ add" there, plus `white-space: nowrap` so the label never wraps.
     the topbar stays in-flow/not sticky (`display: flex;
     align-items: center` untouched — the pager `show:#quotes-list:top`
     htmx swap modifier depends on it).
   - the random page's "another →" re-roll button is **not** part of
     this — untouched.
2. **landing below the quote of the day: one quiet muted links line** —
   the `.landing-links` row of `.btn` cards (tom, louis, milestones, all
   quotes, random quote, + add quote) is gone, replaced by a single
   centered `<p class="landing-nav muted">` with plain muted links
   separated by " · ": **tom · louis · milestones · all quotes · random**
   (css `.landing-nav`: centered, 0.9rem, muted links, accent hover). the
   h1, the quote card (copy button, date link, heClass/heDir) and the
   empty-state copy are untouched; the links line renders on the empty
   landing too, so `/` stays navigable before the first quote.

build order:

1. [x] templates + css: layout.html topbar button, list.html page-head
   button removed, landing.html links line, style.css (`.topbar-add` +
   breakpoint, `.landing-nav`, `.landing-links` removed, auto margin
   moved).
2. [x] tests: `TestTopbarAddQuoteOnEveryPage` (button on every page,
   before the picker, no duplicate in the list page-heads),
   `TestLandingMutedLinksLine` replaces `TestLandingLinksOut` (five hrefs,
   no `.landing-links`, no `.btn` cards in the content), empty-state test
   asserts the links line too; `TestNavMenu` unchanged and still green
   (menu markup untouched). gate: build, `go test ./... -count=1`,
   `gofmt -l .` (empty), `go vet ./...` — all green.
3. [x] dev-server smoke on a picked high-range port (8715, verified free):
   healthz ok; `/` shows the quote card + the muted links line, no
   `.landing-links`; `/quotes`, `/tom`, `/louis` show the topbar button
   and no page-head add button (kid pages keep h1 + milestones →);
   `/quotes/new` 200; `/random` untouched; `/milestones/tom` shows the
   topbar button and its own "+ add milestone" button (milestones not
   part of this change). responder verified by exe path, killed by exact
   pid, temp db + log removed.
4. [x] docs: AGENTS.md nav-menu + landing + page-head-spacing sections
   (and the stale milestones-kid + testing references) updated.
5. [ ] commit/push to master — **no coolify deploy**: deploy happens
   after review.

## ask (2026-12-17): approx milestones render "~monday 20th march 2023", not "around march 2023"

adam: "'around' milestones should simply render the date with a ~ prefix"
(settled after two refinements: full `dateFmt` precision — "~monday 16th
september 2019" — not a month-only form).

- **change**: one template branch in milestones-kid.html —
  `around {{dateFmtMonth .Date}}` → `~{{dateFmt .Date}}`. approx entries now
  render the same weekday+ordinal+lowercase date as exact ones, just
  `~`-prefixed, matching the `~11m` age-chip convention.
- **dateFmtMonth/formatDateMonth removed** — that branch was its only caller,
  and the repo keeps the hand-rolled template-func set tidy.
- tests: TestMilestonesKid louis approx assertions → "~monday 20th march
  2023" + a ban on "around"; TestMilestoneCreateFlow → "~saturday 28th march
  2020".

build order:

1. [x] template branch + dateFmtMonth removal + test updates + docs
   (store milestone comment, agents.md ×3, earlier plan sections).
2. [x] gates: build, `go test ./... -count=1`, `gofmt -l .`, `go vet ./...`.
3. [x] dev-server smoke: approx entry renders the ~-prefixed full date.
4. [x] commit/push (with the landing "less is more" change already on
   master); coolify deploy + prod verification follows.
