package main

import (
	"os"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktory-lab"
)

func TestScarboroughParagraphLanguagesInPaper(t *testing.T) {
	raw, err := os.ReadFile("../../testdata/scarborough.ktr")
	if err != nil {
		t.Fatal(err)
	}
	a, tt := openTestLab(t, string(raw), 1200)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	header := a.paper.byID[positionAt(t, a, 90, ktory.StopField, 0).Block]
	if len(header.texts) != 2 || header.texts[0].value != "ScarboroughLyrics" ||
		header.texts[1].value != " · English" || header.texts[1].font.Size != 12 ||
		header.texts[1].color != a.paper.palette.speaker.Alpha(.60) {
		t.Fatalf("writing section heading: %+v", header.texts)
	}
	for _, row := range a.paper.rows {
		if row.kind == ktory.LanguageDeclaration {
			t.Fatalf("writing shows declaration row %d", row.lineIndex+1)
		}
	}
	checkBeats := func() {
		t.Helper()
		dialogue := a.paper.byID[positionAt(t, a, 13, ktory.BodyField, 0).Block]
		lyrics := a.paper.byID[positionAt(t, a, 94, ktory.BodyField, 0).Block]
		if dialogue.texts[0].value != "クトリ" || dialogue.texts[1].value != "「いつまでも一緒にいるよ」と誓った" ||
			dialogue.texts[1].font.Lang != "ja" || !strings.HasPrefix(dialogue.texts[1].font.Family, "Noto Serif JP, Source Han Serif, Yu Mincho") {
			t.Fatalf("Japanese root beat: %+v", dialogue.texts)
		}
		if lyrics.texts[1].value != "Are you going to Scarborough Fair?" || lyrics.texts[1].font.Lang != "en" ||
			lyrics.texts[1].font.Family != scriptFont("").Family {
			t.Fatalf("English lyrics beat: %+v", lyrics.texts)
		}
	}
	checkBeats()

	tt.Key(ui.Ctrl, ui.Key2)
	checkBeats()
	for index, want := range map[int]string{91: "  @defaultLang: en", 92: "  @primaryLang: en"} {
		row := a.paper.byID[positionAt(t, a, index, ktory.RawField, 0).Block]
		if row.kind != ktory.LanguageDeclaration || len(row.texts) != 1 || row.texts[0].value != want ||
			row.texts[0].color != a.paper.palette.muted || row.texts[0].field != ktory.RawField {
			t.Fatalf("performance declaration line %d: %+v", index+1, row)
		}
	}
	a.doc.Editor.SetMode(ktory.ScriptMode)
	tt.Frame()
	decl := a.paper.byID[positionAt(t, a, 91, ktory.RawField, 0).Block]
	if len(decl.texts) != 1 || decl.texts[0].value != "  @defaultLang: en" || !decl.raw {
		t.Fatalf("script declaration: %+v", decl)
	}
}

func TestPaperParagraphSpeakerNames(t *testing.T) {
	const source = "@defaultLang: ja\n@speaker id: en=Name | ja=名前\n@speaker second: ja=別の名前\n" +
		"=== English ===\n  @defaultLang: en\n  id: Hi\n  second: Hello\n  raw: Bye"
	a, tt := openTestLab(t, source, 1040)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	for _, mode := range []ktory.Mode{ktory.Writing, ktory.Performance} {
		a.doc.Editor.SetMode(mode)
		tt.Frame()
		for i, want := range []string{"Name", "別の名前", "raw"} {
			row := a.paper.byID[positionAt(t, a, 5+i, ktory.SpeakerField, 0).Block]
			if row.texts[0].value != want || row.texts[1].font.Lang != "en" {
				t.Errorf("mode %d, line %d = %q in %q, want %q in English", mode, 6+i, row.texts[0].value, row.texts[1].font.Lang, want)
			}
		}
	}
}

func TestPaperParagraphOptionUsesItsOriginalLabel(t *testing.T) {
	const source = "@defaultLang: ja\n: 根\n=== English ===\n  @defaultLang: en\n  #choice\n" +
		"    * [@ja: \"続ける\"] [@en: \"Keep going\"]"
	a, tt := openTestLab(t, source, 1040)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	option := positionAt(t, a, 5, ktory.OptionField, 0)
	if row := a.paper.byID[option.Block]; row.texts[0].value != "Keep going" || row.texts[0].font.Lang != "en" {
		t.Fatalf("writing option: %+v", row.texts)
	}
	if count := a.doc.Editor.WordCount(); count != 10 {
		t.Fatalf("word count = %d, want 10 original characters", count)
	}
	tt.Key(ui.Ctrl, ui.Key2)
	row := a.paper.byID[option.Block]
	if len(row.texts) != 2 || row.texts[1].value != "Keep going" ||
		row.texts[1].origin != strings.LastIndex(source, "Keep going")-strings.LastIndex(source, "\n")-1 {
		t.Fatalf("performance option: %+v", row.texts)
	}
}

func TestSectionRuleFollowsTheDraftInBothViews(t *testing.T) {
	a, tt := openTestLab(t, "=== Watch ===\n  : Inside\n: Root\n=== Empty ===\n", 860)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	e := a.doc.Editor
	place(t, a, tt, 1, ktory.BodyField, -1)
	headerID := positionAt(t, a, 0, ktory.StopField, 0).Block
	inside := a.paper.byID[e.Cursor.Block]
	rule := a.paper.sectionRules[headerID]
	if rule.alpha.Value != .28 || rule.lastEnd != inside.y+inside.height-inside.trailing {
		t.Fatalf("focused section rule = %+v, inside row = %+v", rule, inside)
	}
	for id, other := range a.paper.sectionRules {
		if id != headerID && (other.alpha.Value != 0 || other.lastEnd != other.start) {
			t.Fatalf("empty section has a line: %+v", other)
		}
	}
	tt.Key(0, ui.KeyEnter)
	draft := a.paper.byID[e.Cursor.Block]
	if draft.sectionID != headerID || rule.lastRow != draft.id || rule.lastEnd <= inside.y+inside.height {
		t.Fatalf("section rule didn't extend to draft: %+v", rule)
	}
	tt.SetPreferences(ui.Preferences{})
	tt.Key(0, ui.KeyEnter)
	if got := a.paper.byID[e.Cursor.Block]; got.id != draft.id || got.sectionID != 0 {
		t.Fatalf("exit should move the same draft to the root: %+v", got)
	}
	if rule.adjustment.Value == 0 || rule.alpha.Target != .10 {
		t.Fatalf("section rule didn't animate back: %+v", rule)
	}
	tt.Advance(650 * time.Millisecond)
	if rule.lastEnd != inside.y+inside.height-inside.trailing || rule.alpha.Value != .10 {
		t.Fatalf("unfocused section rule = %+v", rule)
	}
	tt.Key(ui.Ctrl, ui.Key2)
	place(t, a, tt, 2, ktory.BodyField, 0)
	tt.Advance(650 * time.Millisecond)
	if rule.start != a.paper.byID[headerID].y+a.paper.byID[headerID].height || rule.lastRow != inside.id || rule.alpha.Value != .10 {
		t.Fatalf("performance view rule extends beyond the source section: %+v", rule)
	}
}
