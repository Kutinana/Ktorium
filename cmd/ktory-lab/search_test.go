package main

import (
	"testing"

	"github.com/egoist/mygo/ui"
	ktory "ktory-lab"
)

func TestSearchProjectionAndSourceRanges(t *testing.T) {
	const source = "// alpha header\r\n@defaultLang: zh\r\n@speaker speaker: zh=Alpha | ja=アルファ\r\nspeaker: 前ALPHA后 .voice(alpha)\r\n  @ja: 訳alpha\r\n#choice\r\n* [alpha option]\r\n  : branch"
	e := ktory.NewEditor(source)
	s := searchState{open: true, query: "alpha"}
	s.update(e)
	if got := len(s.matches); got != 3 {
		t.Fatalf("writing matches = %d, want display name, body and option", got)
	}
	for i, want := range []ktory.Field{ktory.SpeakerField, ktory.BodyField, ktory.OptionField} {
		if got := s.matches[i].field; got != want {
			t.Errorf("writing match %d field = %v, want %v", i, got, want)
		}
	}
	if m := s.matches[1]; m.position.Offset != len("前") || m.end-m.start != len("ALPHA") {
		t.Fatalf("body match lost the UTF-8 byte range: %+v", m)
	}
	e.SetMode(ktory.Performance)
	s.update(e)
	if got := len(s.matches); got != 6 {
		t.Fatalf("performance matches = %d, want all six source occurrences", got)
	}
	if m := s.matches[3]; m.position.Field != ktory.TagField || !s.rawPerformance(m.position.Block) {
		t.Fatalf("tag match = %+v, want a position in the raw tag", m)
	}
	e.SetMode(ktory.TranslationMode)
	e.SetTranslationLanguages("zh", "ja")
	s.update(e)
	if got := len(s.matches); got != 4 {
		t.Fatalf("translation matches = %d, want source speaker, beat, and option plus target beat", got)
	}
	for i, want := range []ktory.Field{originalField, originalField, ktory.TranslationField, originalField} {
		if got := s.matches[i].field; got != want {
			t.Errorf("translation match %d field = %v, want %v", i, got, want)
		}
	}
	if m := s.matches[2]; m.position.Offset != len("訳") {
		t.Errorf("target byte offset = %d, want %d", m.position.Offset, len("訳"))
	}
}

func TestSearchKeysCycleAndRestoreManuscriptFocus(t *testing.T) {
	const source = ": First\n: 中ROSE and rose\n: third rose"
	a, tt := openTestLab(t, source, 1040)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	start := a.doc.Editor.Cursor
	tt.Key(ui.Ctrl, ui.KeyF)
	if !a.search.open || !tt.Focused("查找") {
		t.Fatal("Ctrl+F did not focus the search input")
	}
	tt.Type("RoSe")
	if got := len(a.search.matches); got != 3 {
		t.Fatalf("search found %d matches, want 3", got)
	}
	for _, key := range []struct {
		mods ui.Modifiers
		want int
	}{{ui.Shift, 2}, {0, 0}, {0, 1}} {
		tt.Key(key.mods, ui.KeyEnter)
		if a.search.current != key.want {
			t.Fatalf("Enter with modifier %v selected %d, want %d", key.mods, a.search.current, key.want)
		}
	}
	if a.doc.Editor.Cursor != start {
		t.Fatal("cycling search results moved the manuscript cursor before dismissal")
	}
	m, _ := a.search.match()
	if got := a.paper.searchRects(m, a.paper.byID[m.position.Block]); len(got) == 0 {
		t.Fatal("current match has no manuscript highlight geometry")
	}
	tt.Key(0, ui.KeyEscape)
	if a.search.open || !tt.Focused("剧本") || a.doc.Editor.Cursor != m.position {
		t.Fatalf("Escape left search=%v, focus=%v and cursor=%+v, want closed search focused at %+v",
			a.search.open, tt.Focused("剧本"), a.doc.Editor.Cursor, m.position)
	}
	requireSource(t, a, source)
}

func TestSearchUpdatesWhileEditingManuscript(t *testing.T) {
	a, tt := openTestLab(t, ": rose", 1040)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Key(ui.Ctrl, ui.KeyF)
	tt.Type("rose")
	pos := positionAt(t, a, 0, ktory.BodyField, -1)
	caret, ok := a.paper.caret(pos)
	if !ok {
		t.Fatal("cannot find manuscript while search is open")
	}
	tt.ClickAt(caret.X-1, toolbarHeight+searchHeight+8+caret.Y+caret.H/2)
	if !a.search.open || !tt.Focused("剧本") {
		t.Fatal("clicking manuscript did not leave the search bar open and focus manuscript")
	}
	tt.Type(" rose")
	if got := len(a.search.matches); got != 2 {
		t.Fatalf("search has %d matches after editing, want 2 (source %q)", got, a.doc.Editor.Text)
	}
}

func TestSearchWaitsForCommittedIMEText(t *testing.T) {
	a, tt := openTestLab(t, ": 桜", 1040)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Key(ui.Ctrl, ui.KeyF)
	tt.Compose("さくら", 3)
	if a.search.query != "" || len(a.search.matches) != 0 {
		t.Fatal("preedit text reached the search query before commit")
	}
	tt.Key(0, ui.KeyEscape)
	if !a.search.open {
		t.Fatal("Escape closed search while IME owned its input")
	}
	tt.Type("桜")
	if a.search.query != "桜" || len(a.search.matches) != 1 {
		t.Fatalf("IME commit resulted in query %q and %d matches", a.search.query, len(a.search.matches))
	}
}

func TestSearchNoMatchCloseLeavesManuscriptCursor(t *testing.T) {
	a, tt := openTestLab(t, ": abc", 1040)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	place(t, a, tt, 0, ktory.BodyField, 2)
	start := a.doc.Editor.Cursor
	tt.Key(ui.Ctrl, ui.KeyF)
	tt.Type("没有这段文字")
	if _, ok := tt.Find("没有找到"); !ok || len(a.search.matches) != 0 {
		t.Fatal("an unmatched query did not show the no-results state")
	}
	if err := tt.Click("关闭查找"); err != nil {
		t.Fatal(err)
	}
	if a.search.open || a.doc.Editor.Cursor != start || !tt.Focused("剧本") {
		t.Fatalf("no-results dismissal left search=%v, cursor=%+v and manuscript focus=%v",
			a.search.open, a.doc.Editor.Cursor, tt.Focused("剧本"))
	}
}
