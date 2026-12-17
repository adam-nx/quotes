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