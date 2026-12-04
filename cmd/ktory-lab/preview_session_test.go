package main

import (
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktory-lab"
)

func TestPreviewSessionDebouncesTypingAndFollowsBeatChanges(t *testing.T) {
	a, tt := openTestLab(t, ": Alpha\n: Beta", 1080)
	client := &coreClient{wake: make(chan struct{}, 1)}
	a.previewSession = previewSession{client: client, started: true}
	tt.Frame()
	first := client.latest()
	if first == nil || first.TargetLine != 1 {
		t.Fatalf("initial request = %+v", first)
	}
	place(t, a, tt, 0, ktory.BodyField, -1)
	if client.latest() != first {
		t.Fatal("moving within the beat sent another request")
	}
	tt.Type("!")
	tt.Advance(200 * time.Millisecond)
	tt.Type("?")
	tt.Advance(249 * time.Millisecond)
	if client.latest() != nil || !a.preview.waiting {
		t.Fatal("an intermediate text edit was sent before the quiet period")
	}
	tt.Advance(time.Millisecond)
	if got := client.latest(); got == nil || got.TargetLine != 1 || got.Text != ": Alpha!?\n: Beta" {
		t.Fatalf("debounced request = %+v", got)
	}
	tt.Type("+")
	place(t, a, tt, 1, ktory.BodyField, 0)
	if got := client.latest(); got == nil || got.TargetLine != 2 || got.Text != ": Alpha!?+\n: Beta" {
		t.Fatalf("moving to another beat didn't send the unsaved source immediately: %+v", got)
	}
	a.applyPreviewAction(previewAction{advance: true}, tt.Now())
	if got := client.latest(); got == nil || got.ExtraSteps != 1 {
		t.Fatalf("continuation request = %+v", got)
	}
	a.applyPreviewAction(previewAction{choiceLine: 8}, tt.Now())
	if got := client.latest(); got == nil || got.ExtraSteps != 2 || len(got.ChoicePath) != 1 || got.ChoicePath[0] != 8 {
		t.Fatalf("choice request = %+v", got)
	}
	place(t, a, tt, 1, ktory.BodyField, 1)
	if got := client.latest(); got == nil || got.ExtraSteps != 0 || len(got.ChoicePath) != 0 {
		t.Fatalf("resuming editor follow kept preview continuation: %+v", got)
	}
}

func TestPreviewSessionFollowsDraftExitWithTheSameCursorPosition(t *testing.T) {
	a, tt := openTestLab(t, "=== Watch ===\n  : Inside", 1080)
	client := &coreClient{wake: make(chan struct{}, 1)}
	a.previewSession = previewSession{client: client, started: true}
	place(t, a, tt, 1, ktory.BodyField, -1)
	first := client.latest()
	if first == nil || first.EntryBlock == nil || *first.EntryBlock != "Watch" {
		t.Fatalf("initial section request = %+v", first)
	}
	tt.Key(0, ui.KeyEnter)
	cursor := a.doc.Editor.Cursor
	if client.latest() != first {
		t.Fatal("an in-section draft changed the request")
	}
	tt.Key(ui.Shift, ui.KeyTab)
	if a.doc.Editor.Cursor != cursor {
		t.Fatal("exiting the section did not keep the draft cursor")
	}
	if got := client.latest(); got == nil || got.EntryBlock != nil || got.TargetLine != 2 || got.Text != first.Text {
		t.Fatalf("request after exiting the section = %+v", got)
	}
}

func TestPreviewSessionSwitchesSecondaryLanguageAtSameTarget(t *testing.T) {
	a, tt := openTestLab(t, ": 主语言\n: 下一拍", 1080)
	client := &coreClient{wake: make(chan struct{}, 1)}
	a.previewSession = previewSession{client: client, started: true}
	place(t, a, tt, 1, ktory.BodyField, 0)
	first := client.latest()
	if first == nil || first.TargetLine != 2 || first.Locale != nil || first.SecondaryLocale != nil {
		t.Fatalf("initial request = %+v", first)
	}
	p := &a.preview
	p.apply(coreReply{OK: true, Locale: "zh", Languages: []string{"zh", "ja", "en"}, CurrentIndex: -1})
	tt.Frame()
	if len(p.languageHits) != 3 || len(p.secondaryHits) != 4 || p.secondaryLabel.layout == nil || p.secondaryHits[0].locale != "" {
		t.Fatalf("expected both language groups, with none first in the secondary group: %v / %v", p.languageHits, p.secondaryHits)
	}
	mainEnd, secondaryEnd := p.languageHits[2].label.box, p.secondaryHits[3].label.box
	if p.secondaryLabel.box.X-mainEnd.X-mainEnd.W != 12 || secondaryEnd.X+secondaryEnd.W != p.left+p.columnWidth {
		t.Fatal("language groups were not spaced 12 px apart and aligned with the content column")
	}
	click := func(secondary bool, locale string) {
		t.Helper()
		hits := p.languageHits
		if secondary {
			hits = p.secondaryHits
		}
		for _, language := range hits {
			if language.locale == locale {
				x := a.editorWidth + dividerWidth + language.label.box.X + language.label.box.W/2
				tt.ClickAt(x, 18)
				return
			}
		}
		t.Fatalf("missing toolbar locale %q (secondary = %v)", locale, secondary)
	}
	click(true, "zh")
	if got := client.latest(); got != first {
		t.Fatalf("disabled secondary language sent a request: %+v", got)
	}
	click(true, "ja")
	if got := client.latest(); got.Locale != nil || !sameOptionalString(got.SecondaryLocale, new("ja")) || !samePreviewTarget(*got, *first) {
		t.Fatalf("setting Japanese as secondary gave request %+v", got)
	}
	click(false, "ja")
	primary := client.latest()
	if !sameOptionalString(primary.Locale, new("ja")) || primary.SecondaryLocale != nil || !samePreviewTarget(*primary, *first) {
		t.Fatalf("switching primary to Japanese failed to clear secondary: %+v", primary)
	}
	click(true, "ja")
	if got := client.latest(); got != primary {
		t.Fatalf("new primary remained enabled in the secondary group: %+v", got)
	}
	click(true, "zh")
	if got := client.latest(); !sameOptionalString(got.SecondaryLocale, new("zh")) || !samePreviewTarget(*got, *first) {
		t.Fatalf("former primary could not be chosen as secondary: %+v", got)
	}
	click(true, "")
	if got := client.latest(); got.SecondaryLocale != nil || !samePreviewTarget(*got, *first) {
		t.Fatalf("switching secondary to none gave request %+v", got)
	}
}
