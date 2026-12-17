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
		{"mixed majority hebrew", []string{"אני רוצה מים", "me too"}, true},
		{"mixed majority english", []string{"say שלום please"}, false},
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
