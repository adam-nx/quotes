# qa report — db vs the original source files

run 2026-12-17 (step 3 of the phase-2 plan), against the live app
**https://quotes.adam-nx.uk/api/quotes** (209 quotes at audit start).
sources parsed end to end, conversational entries only — the
milestone/firsts lists at the top of both files are **not** quotes and live
in the `milestones` table instead (60 rows imported 2026-12-17, ui pending
step 4 — see "for natalie" below).

- louis: `~/Dropbox/quotes/File 17-12-2026, 15 51 11.txt`
- tom: `~/Dropbox/quotes/Tom.zip` → `Tom/Tom.md`

## totals

| category | count |
|---|---|
| source conversational entries | **209** (125 tom + 84 louis) |
| db quotes | **209** (ids 1–125 tom, 126–209 louis) |
| matched | **209** |
| missing from db | **0** |
| diverged | **1** → fixed via the api (see below) |
| extra in db | **0** |

counts reconcile exactly per file:

- **tom**: 124 source date-headers → 125 quotes. the extra quote is the
  `14/02/2023` header, which the import split into two quotes (id 69
  "party of love" + id 70 "my brain says…") — the source block runs two
  conversations under the one date.
- **louis**: 80 source date-headers → 84 quotes. the four extras:
  the word-lists became their own quotes under existing headers
  (12/04/2024 → id 126+127, 21/02/2025 → id 149+150, 04/08/2025 →
  id 167+168), and the **second 31/10/2025 halloween block has no date
  header in the source** (it continues after a blank line under the same
  date) — the import correctly gave it its own quote (id 179).

ids are continuous 1–209, no date later than today, no duplicate
contents, and every speaker name is one of the seven normalized names
(אבא, אמא, יסמין, לואי, סבא, סבתא, תום) — no stray Tom/Louis/Adam/
Lauren/Mummy variants survived the merge rules.

## fixes applied

exactly **one** mutation, via `PUT /api/quotes/182` (user `adam`):

- **id 182 (28/11/2025, "אדם מצונן ואיבד את הקול")** — the source stage
  direction `(אדם עושה פרצופים של לא יכול לדבר)` between louis's two
  lines was dropped during the original import, even though the same
  import kept equivalent stage directions elsewhere (e.g. id 15 keeps
  `(מתחילה לזמזם…)` as an אמא line). without it the whispered "אבא…"
  punchline loses its setup. restored it as a middle line, folded to the
  speaker per the established pattern (subject → speaker, so "אדם" is
  dropped): `אבא: (עושה פרצופים של לא יכול לדבר)`.

re-run after the fix: **0 missing / 0 diverged / 0 extra**.

## normalization notes (deliberate, not bugs — left as imported)

these are the places the db text differs **verbatim** from the sources.
each follows the documented import rules; listing them so a spot-check
doesn't read them as drift:

- **speaker merges** everywhere per the rules: Tom→תום,
  Louis→לואי, Adam/אדם→אבא, Lauren/לורן/אמא/Mummy/אני→אמא.
- **addressee/stage folds**: `תום (לאבא): …` → line text `(לאבא) …`
  (ids 11, 21, 25, 101, 131, 134, 141, 143, 174, 38, 41, 52, 82, 192 …),
  narrator notes kept as parenthesized lines (ids 15, 16, 59).
- **narrative → context + key phrase** (ids 1, 9, 54, 164, 68, 72, 113,
  183): anecdote text moved to `context`, child's key line extracted —
  e.g. id 54's line is first-person `לאבא שלי לא קוראים diddy!` where the
  source narration says `…כי לאבא שלו לא קוראים diddy!`; id 164's
  `כי יש לי a little bit חלוֹטוֹ` where the source says `יש לו`; id 9's
  `יש איש שטס בכדור פורח…` extracted from the narration
  `…על איש שטס בכדור פורח…`.
- **word-lists** (ids 127, 150, 168) imported as one line each, items
  joined with commas, under context `מילים מצחיקות של לואי:`.
- **source typos fixed at import**:
  - id 97: source has `someone someone so much` (doubled word) → db has
    `someone so much`.
  - id 147: source line starts with a stray comma `,That one says:` →
    db `That one says:`.
  - id 199: source context `הולכים מתחת החדר אוכל בקיבוץ` → db
    `הולכים מתחת לחדר האוכל בקיבוץ` (missing letters added).
  - id 94: source `את הcore!` → db `את ה core!` (space added).
- **date typos fixed at import**: both `27/10/2027` headers → 2026-10-27
  (ids 199, 200); `/07/2024` → 2024-07-01 (id 130); Tom.md `22/2/2023` /
  `27/2/2023` single-digit months → ISO correctly.
- **Tom.md markdown quirks**: `**bold**` and `_KINDLE_` emphasis markers
  stripped (ids 53, 107), `(*Does an egg laying dance)*` → `(does an egg
  laying dance)` (id 59), trailing double-spaces collapsed, english lines
  outside the rtl divs folded into the line texts (ids 5, 7, 14, 36, 37,
  46 …).
- **pure ellipsis dividers** (`…` on its own line) dropped from two
  multi-part quotes (ids 176, 124) — they carry no content.
- id 175 (13/09/2025): source note `(לואי לא אוהב בכלל וויטביקס)` kept,
  folded into the context.

## items left for human review

none blocking. two judgement calls worth a glance from adam/natalie:

1. **id 182** (fixed today, see above): I chose speaker `אבא` for the
   restored stage direction, following the id 15 fold pattern. easy to
   change if you'd rather it be context or verbatim-with-אדם.
2. **milestones**: the firsts/milestone lists at the top of both files
   (louis: birth line + 27 entries; tom: birth line + 31 entries) are in
   the `milestones` table in the prod db but have **no ui yet** (plan step
   4) and are not quotes — if natalie diffed the files against the quote
   pages, those 60 lines are the most likely thing that "didn't line up".
   they are accounted for, not lost.

## for natalie — why it can feel misaligned

- the app sorts by **date**, while the files are in rough chronological
  order of writing — entries added later under an old date (e.g. louis's
  `06/11/2026` warm-milk entry sits in the file *after* `01/12/2026`) sort
  differently on the site.
- dates were normalized dd/mm/yyyy → ISO; two 2027 typos read 2026.
- every entry is there, one-to-one: 209 source entries ↔ 209 quotes.