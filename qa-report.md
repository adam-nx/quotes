# qa report

this report compares the database with the two source files. it tells you
what the import did and what it did not do.

- audit date: 17 december 2026.
- data source: the live api, `https://quotes.adam-nx.uk/api/quotes`.
- database content at the start: 209 quotes.
- louis source: `~/Dropbox/quotes/File 17-12-2026, 15 51 11.txt`.
- tom source: `~/Dropbox/quotes/Tom.zip` → `Tom/Tom.md`.

the audit read all conversational entries in both files. the audit did not
read the milestone lists at the top of each file. these lists are not
quotes. the milestones table holds them. the page /milestones shows them.

## the numbers

| item | number |
|---|---|
| conversations in the source files | 209 (125 tom, 84 louis) |
| quotes in the database | 209 (ids 1–125 tom, ids 126–209 louis) |
| matches | 209 |
| missing from the database | 0 |
| not equal to the source | 1 — now corrected (see below) |
| extra quotes in the database | 0 |

the counts also agree per file:

- tom: the file has 124 date headers. the database has 125 tom quotes.
  one header (`14/02/2023`) holds two conversations. the import made two
  quotes from it: id 69 ("party of love") and id 70 ("my brain says…").
- louis: the file has 80 date headers. the database has 84 louis quotes.
  these are the four extra quotes:
  - word lists became quotes of their own: 12/04/2024 → id 126+127,
    21/02/2025 → id 149+150, 04/08/2025 → id 167+168.
  - the second halloween block has no date header in the file. it
    continues after an empty line under the same date, 31/10/2025. the
    import gave it its own quote: id 179.

more facts:

- the quote ids run from 1 to 209 with no gaps.
- no quote has a date later than today.
- no two quotes have the same content.
- every speaker name is one of the seven standard names
  (אבא, אמא, יסמין, לואי, סבא, סבתא, תום). the name variants tom,
  louis, adam, lauren and mummy are all gone.

## what the audit corrected

the audit found one error. the error is now fixed. the fix was a put
request to /api/quotes/182 (user adam):

- id 182 (28/11/2025, "אדם מצונן ואיבד את הקול"): the source has a stage
  direction between the two לואי lines: `(אדם עושה פרצופים של לא יכול לדבר)`.
  the import dropped this direction. the same import kept equal
  directions in other quotes. example: id 15 keeps `(מתחילה לזמזם…)` as
  an אמא line. the fix puts the direction back as a middle line. the
  direction goes to the speaker, and the subject word אדם is removed.
  the line now reads: `אבא: (עושה פרצופים של לא יכול לדבר)`.

the audit ran again after the fix. the result: 0 missing, 0 different,
0 extra.

## text that differs on purpose

the database text is not a copy of the source text. each difference below
follows an import rule. do not count these differences as errors:

- speaker names are merged: tom→תום, louis→לואי, adam/אדם→אבא,
  lauren/לורן/אמא/mummy/אני→אמא.
- an addressee moves from the speaker name into the line text:
  `תום (לאבא): …` becomes the text `(לאבא) …` (ids 11, 21, 25, 101, 131,
  134, 141, 143, 174, 38, 41, 52, 82, 192 …). narrator notes stay in the
  text as parenthesized lines (ids 15, 16, 59).
- for narrative entries, the story goes into the context field. the
  child's key line becomes the quote line (ids 1, 9, 54, 164, 68, 72,
  113, 183). the key line is in the first person when the child speaks:
  id 54 says `לאבא שלי לא קוראים diddy!`; the source says
  `…כי לאבא שלו לא קוראים diddy!`. id 164 says `כי יש לי a little bit חלוֹטוֹ`;
  the source says `יש לו`. id 9 pulls `יש איש שטס בכדור פורח…` out of the
  narration `…על איש שטס בכדור פורח…`.
- word lists (ids 127, 150, 168) became one line each. the items are
  joined with commas. the context is `מילים מצחיקות של לואי:`.
- source typos were corrected at import:
  - id 97: the source says `someone someone so much`; the database says
    `someone so much`.
  - id 147: the source line starts with `,that one says:`; the database
    says `that one says:`.
  - id 199: the source context says `הולכים מתחת החדר אוכל בקיבוץ`; the
    database says `הולכים מתחת לחדר האוכל בקיבוץ` (missing letters added).
  - id 94: the source says `את הcore!`; the database says `את ה core!`
    (space added).
- date typos were corrected at import: both `27/10/2027` headers became
  2026-10-27 (ids 199, 200); `/07/2024` became 2024-07-01 (id 130); the
  tom dates `22/2/2023` and `27/2/2023` (single-digit months) became
  correct iso dates.
- tom's file uses markdown. the import removed the `**bold**` and
  `_kindle_` markers (ids 53, 107). it changed `(*Does an egg laying dance)*`
  to `(does an egg laying dance)` (id 59). it removed the double spaces
  at line ends. it moved english lines outside the rtl blocks into the
  line texts (ids 5, 7, 14, 36, 37, 46 …).
- lines with only `…` carry no content. the import removed them from two
  multi-part quotes (ids 176, 124).
- id 175 (13/09/2025): the source note `(לואי לא אוהב בכלל וויטביקס)` was
  kept. it is part of the context.

## items for you to review

nothing is broken. two items need a human decision:

1. id 182: the restored stage direction belongs to speaker אבא (same
   pattern as id 15). you can instead move it into the context, or keep
   the subject אדם in the text. edit the quote if you want a different
   choice.
2. the milestone lists at the top of both files are not quotes. the
   milestones table holds all 60 lines, and the page /milestones shows
   them. if you compare the files with the quote pages, these lines can
   look "missing". they are not missing.

## why the order can look wrong

- the app sorts quotes by date. the files list the entries in the order
  they were written. example: the louis `06/11/2026` warm-milk entry sits
  after the `01/12/2026` entry in the file. the site shows it before the
  december entry.
- all dates are iso dates now. the two dates with a 2027 typo read 2026.
- every entry is there, one to one: 209 source entries = 209 quotes.
