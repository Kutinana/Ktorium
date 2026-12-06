package main

import (
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktory-lab"
	"ktory-lab/motion"
)

func TestManuscriptTranslationReviewMark(t *testing.T) {
	const hint = "原文改过，ja、en 译文还没跟上"
	const source = "@defaultLang: zh\n@speaker a: zh=甲 | en=A | ja=甲\n: 海\n  @ja: 海辺\n  @en: Sea\n: 空"
	a, tt := openTestLab(t, source, 1120)
	place(t, a, tt, 2, ktory.BodyField, -1)
	row := a.paper.byID[a.doc.Editor.Cursor.Block]
	point := func() (float32, float32) {
		return a.paper.left - 7, a.paper.viewportTop + row.y - a.paper.scrollY() + 8
	}
	x, y := point()
	background := tt.Image().RGBAAt(int(x), int(y))
	tt.Type("岸")
	tt.Advance(100 * time.Millisecond)
	if v := row.translationMark.value; v <= 0 || v >= 1 {
		t.Fatalf("mark failed to fade in, opacity %v", v)
	}
	tt.Advance(100 * time.Millisecond)
	x, y = point()
	if row.translationMark.value != 1 || tt.Image().RGBAAt(int(x), int(y)) == background {
		t.Fatal("amber mark missing at manuscript left - 8 after 200 ms")
	}
	if a.paper.byID[a.doc.Editor.SourceLineID(5)].translationMark.value != 0 {
		t.Fatal("another beat acquired the mark")
	}
	tt.Move(row.body+2, y)
	tt.Advance(499 * time.Millisecond)
	if _, ok := tt.Find(hint); ok {
		t.Fatal("early review tooltip")
	}
	tt.Advance(time.Millisecond)
	if _, ok := tt.Find(hint); !ok {
		t.Fatal("missing review tooltip after 500 ms")
	}
	tt.Key(ui.Ctrl, ui.Key2)
	tt.Advance(time.Second)
	if row.staleHint != hint || row.translationMark.value != 1 || a.paper.byID[a.doc.Editor.SourceLineID(3)].translationMark.value != 0 {
		t.Fatal("performance mark did not stay on the original beat")
	}
	place(t, a, tt, 2, ktory.BodyField, -1)
	tt.Key(0, ui.KeyBackspace)
	tt.Advance(100 * time.Millisecond)
	if v := row.translationMark.value; v <= 0 || v >= 1 {
		t.Fatalf("mark failed to fade out, opacity %v", v)
	}
	tt.Advance(100 * time.Millisecond)
	if row.translationMark.value != 0 {
		t.Fatal("mark still visible after restoring the original")
	}
}

func TestTranslationReviewNoticeAndAcknowledgement(t *testing.T) {
	original := strings.Repeat("原文", 70)
	a, tt := openTestLab(t, "@defaultLang: zh\n@speaker a: zh=名 | ja=名前\na: "+original+"\n  @ja: 訳", 1500)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Key(ui.Ctrl, ui.Key2)
	place(t, a, tt, 1, ktory.RawField, len("@speaker a: zh=名"))
	tt.Type("字")
	place(t, a, tt, 2, ktory.BodyField, -1)
	tt.Type("。")
	tt.Key(ui.Ctrl, ui.Key3)
	e := a.doc.Editor
	source := e.Text
	beat, speaker := e.SourceLineID(2), e.SourceLineID(1)
	for i, id := range []int{speaker, beat} {
		label := []string{"已译 2 / 2 · 原文改过 2", "已译 2 / 2 · 原文改过 1"}[i]
		if _, ok := tt.Find(label); !ok {
			t.Fatalf("missing counter %q", label)
		}
		tt.Key(0, ui.KeyF8)
		if e.Cursor.Block != id {
			t.Fatalf("F8 selected %d, want %d", e.Cursor.Block, id)
		}
		row := a.paper.byID[id]
		var prefix, old, target paperText
		for j, text := range row.texts {
			switch {
			case text.field == ktory.TranslationField:
				target = text
			case text.value == "原文改过，原来是：":
				prefix, old = text, row.texts[j+1]
			}
		}
		if prefix.value == "" || prefix.font.Size != 12 || prefix.font.Family != interfaceFontFamily() || prefix.color != a.paper.palette.speaker ||
			old.font.Size != 13 || old.font.Family != scriptFont("zh").Family || old.color != a.paper.palette.speaker.Alpha(.70) ||
			len(old.lines) != 1 || abs(prefix.y-target.y-target.height-4) > .1 ||
			old.x+old.width > row.acknowledge.X || row.translationMark.value != 1 {
			t.Fatalf("notice style/geometry on item %d: prefix %q, original %q, y %v / target bottom %v", id, prefix.value, old.value, prefix.y, target.y+target.height)
		}
		if id == speaker && old.value != "名" || id == beat && !strings.HasSuffix(old.value, "…") {
			t.Fatalf("old original on item %d: %q", id, old.value)
		}
		box := row.acknowledge
		x, y := box.X+box.W/2, a.paper.viewportTop+row.y-a.paper.scrollY()+box.Y+box.H/2
		tt.Move(x, y)
		if tt.Cursor() != ui.CursorPointer {
			t.Fatalf("missing button hit area on item %d", id)
		}
		tt.ClickAt(x, y)
		if row.acknowledge.W != 0 || row.translationMark.value != 0 || e.StaleCount("ja") != 1-i || e.Text != source {
			t.Fatal("acknowledgement did not clear just the selected notice")
		}
	}
	if _, ok := tt.Find("全部译完"); !ok {
		t.Fatal("counter did not return to complete")
	}
}

func TestTranslationReviewHeightSpring(t *testing.T) {
	a, tt := openTestLab(t, "@defaultLang: zh\n: 原文\n  @ja: 訳\n: 下一拍", 1120)
	place(t, a, tt, 1, ktory.BodyField, -1)
	tt.Type("。")
	tt.Key(ui.Ctrl, ui.Key3)
	tt.Advance(time.Second)
	row := a.paper.byID[a.doc.Editor.SourceLineID(1)]
	fullHeight := row.heightSpring.Value
	place(t, a, tt, 1, ktory.TranslationField, -1)
	tt.Type("。")
	tt.Advance(motion.Layout / 4)
	if row.heightSpring.Value <= float64(row.height) || row.heightSpring.Value >= fullHeight {
		t.Fatalf("notice removal jumped: %v → %v → %v", fullHeight, row.heightSpring.Value, row.height)
	}
	tt.Advance(time.Second)
	tt.Key(ui.Ctrl, ui.KeyZ)
	tt.Advance(motion.Layout / 4)
	if row.heightSpring.Value >= fullHeight || row.heightSpring.Target != fullHeight {
		t.Fatal("restoring the notice did not animate the height")
	}
}

func TestTranslationReviewCompactBar(t *testing.T) {
	a, tt := openTestLab(t, "@defaultLang: zh\n: 海\n  @ja: 海辺\n: 天\n  @ja: 空", 1500)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	place(t, a, tt, 1, ktory.BodyField, -1)
	tt.Type("岸")
	tt.Key(ui.Ctrl, ui.Key3)
	place(t, a, tt, 3, ktory.TranslationField, 0)
	if err := tt.Click("下一处待译"); err != nil || a.doc.Editor.Cursor.Block != a.doc.Editor.SourceLineID(1) {
		t.Fatal("next pending button failed with all translations filled", err)
	}
	tt.SetSize(680, 640)
	box, ok := tt.Find("↓")
	if !ok {
		t.Fatal("compact next pending button missing")
	}
	tt.Move(box.X+box.W/2, box.Y+box.H/2)
	tt.Advance(time.Second)
	if !tt.HasText("下一处待译  F8") {
		t.Fatal("compact button tooltip missing")
	}
	tt.SetSize(550, 640)
	if _, ok := tt.Find("2/2 · 原文改过 1"); !ok {
		t.Fatal("narrow count lost the stale suffix")
	}
}
