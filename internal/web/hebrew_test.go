package web

import (
	"testing"

	"quotes/internal/store"
)

func TestIsHebrew(t *testing.T) {
	for _, tc := range []struct {
		name string
		in   []string
		want bool
	}{
		{"english", []string{"hello world"}, false},
		{"hebrew", []string{"יש לנו עוד מה להוריד?"}, true},
		{"digits and punct are ignored", []string{"2.726kg born"}, false},
		{"no letters at all", []string{"13:16, 2.726"}, false},
		{"any hebrew wins, even one word", []string{"אני רוצה מים", "me too"}, true},
		{"one hebrew word in english", []string{"say שלום please"}, true},
		{"nikud is combining, not a letter", []string{"רמיקוּבּ"}, true},
		{"empty", nil, false},
	} {
		if got := isHebrew(tc.in...); got != tc.want {
			t.Errorf("%s: isHebrew(%q) = %v, want %v", tc.name, tc.in, got, tc.want)
		}
	}
}

func TestHeClass(t *testing.T) {
	hebrew := store.Quote{
		Date:    "2025-12-12",
		Context: "(משחקים רמיקוב)",
		Lines:   []store.Line{{Speaker: "לואי", Text: "לא"}},
	}
	if got := heClass(hebrew); got != " he" {
		t.Errorf("heClass(hebrew quote) = %q, want \" he\"", got)
	}
	if got := heClass(&hebrew); got != " he" {
		t.Errorf("heClass(*hebrew quote) = %q, want \" he\"", got)
	}
	english := store.Quote{
		Date:  "2025-12-13",
		Lines: []store.Line{{Speaker: "adam", Text: "hello world"}},
	}
	if got := heClass(english); got != "" {
		t.Errorf("heClass(english quote) = %q, want \"\"", got)
	}
	if got := heClass(store.Milestone{Kid: "louis", Date: "2022-06-24", Text: "נולד ב-13:16"}); got != " he" {
		t.Errorf("heClass(hebrew milestone) = %q, want \" he\"", got)
	}
	if got := heClass(store.Milestone{Kid: "tom", Date: "2021-02-02", Text: "first word"}); got != "" {
		t.Errorf("heClass(english milestone) = %q, want \"\"", got)
	}
	if got := heClass((*store.Quote)(nil)); got != "" {
		t.Errorf("heClass(nil quote) = %q, want \"\"", got)
	}
}

func TestHeDir(t *testing.T) {
	hebrew := store.Quote{
		Date:    "2025-12-12",
		Context: "(משחקים רמיקוב)",
		Lines:   []store.Line{{Speaker: "לואי", Text: "לא"}},
	}
	if got := heDir(hebrew); got != ` dir="rtl" lang="he"` {
		t.Errorf("heDir(hebrew quote) = %q, want %q", got, ` dir="rtl" lang="he"`)
	}
	if got := heDir(&hebrew); got != ` dir="rtl" lang="he"` {
		t.Errorf("heDir(*hebrew quote) = %q, want %q", got, ` dir="rtl" lang="he"`)
	}
	english := store.Quote{
		Date:  "2025-12-13",
		Lines: []store.Line{{Speaker: "adam", Text: "hello world"}},
	}
	if got := heDir(english); got != "" {
		t.Errorf("heDir(english quote) = %q, want \"\"", got)
	}
	if got := heDir(store.Milestone{Kid: "louis", Date: "2022-06-24", Text: "נולד ב-13:16"}); got != ` dir="rtl" lang="he"` {
		t.Errorf("heDir(hebrew milestone) = %q, want %q", got, ` dir="rtl" lang="he"`)
	}
	if got := heDir(store.Milestone{Kid: "tom", Date: "2021-02-02", Text: "first word"}); got != "" {
		t.Errorf("heDir(english milestone) = %q, want \"\"", got)
	}
	if got := heDir((*store.Quote)(nil)); got != "" {
		t.Errorf("heDir(nil quote) = %q, want \"\"", got)
	}
	if got := heDir("not a quote"); got != "" {
		t.Errorf("heDir(unknown type) = %q, want \"\"", got)
	}
	mixed := store.Quote{
		Date: "2025-12-14",
		Lines: []store.Line{
			{Speaker: "תום", Text: "אני רוצה מים"},
			{Speaker: "tom", Text: "me too"},
		},
	}
	if got := heDir(mixed); got != ` dir="rtl" lang="he"` {
		t.Errorf("heDir(mixed with hebrew) = %q, want %q", got, ` dir="rtl" lang="he"`)
	}
	mixedEN := store.Quote{
		Date: "2025-12-15",
		Lines: []store.Line{
			{Speaker: "תום", Text: "say שלום please"},
		},
	}
	if got := heDir(mixedEN); got != ` dir="rtl" lang="he"` {
		t.Errorf("heDir(one hebrew word in an english line) = %q, want %q", got, ` dir="rtl" lang="he"`)
	}
	digits := store.Quote{
		Date:  "2025-12-16",
		Lines: []store.Line{{Speaker: "לואי", Text: "13:16, 2.726"}},
	}
	if got := heDir(digits); got != "" {
		t.Errorf("heDir(digit-only line) = %q, want \"\"", got)
	}
	nikud := store.Quote{
		Date:  "2025-12-17",
		Lines: []store.Line{{Speaker: "לואי", Text: "רמיקוּבּ"}},
	}
	if got := heDir(nikud); got != ` dir="rtl" lang="he"` {
		t.Errorf("heDir(nikud quote) = %q, want %q", got, ` dir="rtl" lang="he"`)
	}
}
