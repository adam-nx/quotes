package web

import (
	"unicode"

	"quotes/internal/store"
)

// isHebrew reports whether any hebrew letter appears anywhere in the given
// texts — digits, punctuation, spaces and symbols don't count
// (unicode.Is(unicode.Hebrew, …) is the same set as regexp's \p{Hebrew}).
// A single hebrew word inside otherwise-english content still needs the rtl
// base direction, or the card renders jumbled, so the threshold is "any",
// not "majority". It decides whether a quote or milestone card renders
// right-aligned: alignment is a block-level concern, separate from the
// per-element dir="auto" bidi handling, which stays.
func isHebrew(texts ...string) bool {
	for _, s := range texts {
		for _, r := range s {
			if unicode.Is(unicode.Hebrew, r) {
				return true
			}
		}
	}
	return false
}

// heClass is the template func behind the card class attribute: " he" when
// the quote or milestone holds any hebrew letter, "" otherwise —
// `<article class="quote{{heClass .}}">`. For a quote the counted texts are
// the context plus every line text (speaker names don't count — they're all
// hebrew, so counting them would flip every card); a milestone counts its
// text. Accepts store.Quote, *store.Quote (the landing passes the
// pointer) and store.Milestone.
func heClass(v any) string {
	var texts []string
	switch t := v.(type) {
	case store.Quote:
		texts = quoteTexts(t)
	case *store.Quote:
		if t == nil {
			return ""
		}
		texts = quoteTexts(*t)
	case store.Milestone:
		texts = []string{t.Text}
	default:
		return ""
	}
	if isHebrew(texts...) {
		return " he"
	}
	return ""
}

// heDir is the template func behind the card direction attribute:
// ` dir="rtl" lang="he"` when the same any-hebrew rule behind heClass
// says the card holds hebrew, "" otherwise —
// `<article class="quote{{heClass .}}"{{heDir .}}>`. Flipping the base
// direction puts the speaker name at the right edge of its line on hebrew
// cards (the per-element dir="auto" bidi isolation stays); lang="he" rides
// along for screen-reader pronunciation and font selection. Accepts the
// same value types as heClass: store.Quote, *store.Quote and
// store.Milestone.
func heDir(v any) string {
	var texts []string
	switch t := v.(type) {
	case store.Quote:
		texts = quoteTexts(t)
	case *store.Quote:
		if t == nil {
			return ""
		}
		texts = quoteTexts(*t)
	case store.Milestone:
		texts = []string{t.Text}
	default:
		return ""
	}
	if isHebrew(texts...) {
		return ` dir="rtl" lang="he"`
	}
	return ""
}

// quoteTexts collects a quote's alignment-relevant texts: the optional
// context plus each line's text, in order.
func quoteTexts(q store.Quote) []string {
	texts := make([]string, 0, len(q.Lines)+1)
	if q.Context != "" {
		texts = append(texts, q.Context)
	}
	for _, l := range q.Lines {
		texts = append(texts, l.Text)
	}
	return texts
}
