package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
)

func TestPreviewRestartFromAuxiliarySection(t *testing.T) {
	for _, mode := range []string{"text", "stage"} {
		t.Run(mode, func(t *testing.T) {
			source := "@defaultLang: zh\n#.bg(opening, transition=black)\n: First\n" + strings.Repeat(": Middle\n", 35) +
				"=== Watch ===\n  : Auxiliary"
			a, tt := openTestLab(t, source, 1200)
			client := newPreviewTestClient()
			a.previewSession = previewSession{started: true, client: client}
			a.setStageMode(mode == "stage")
			t.Cleanup(a.closeStage)
			place(t, a, tt, 39, ktory.BodyField, -1)
			old := stageJSON(t, `{"ok":true,"currentIndex":0,"items":[{"kind":"line","lineNumber":40,"text":"Auxiliary"}],
				"stage":{"events":[{"kind":"line","name":"bg","positionalArgs":["aux"],"itemIndex":0,"afterItem":-1,"reached":true},
				{"kind":"line","name":"playBgm","positionalArgs":["aux-theme"],"itemIndex":0,"afterItem":-1,"reached":true}]}}`)
			deliverStage(t, tt, client, old)
			a.applyPreviewAction(previewAction{choiceLine: 30}, tt.Now())
			deliverStage(t, tt, client, old)
			tt.Advance(time.Second)
			cursor, scroll := a.doc.Editor.Cursor, a.paper.scrollY()

			timingClick(t, tt, "从头播放")
			req := client.latest()
			if req == nil || req.TargetLine != 2 || req.EntryBlock != nil || len(req.ChoicePath) != 0 || req.ExtraSteps != 0 ||
				req.Text != source || !a.preview.active || a.doc.Editor.Cursor != cursor || a.paper.scrollY() != scroll ||
				a.preview.lastReply != nil || len(a.preview.rows) != 0 {
				t.Fatal("restart did not reset the preview independently of the manuscript", req, a.preview.active, a.doc.Editor.Cursor, a.paper.scrollY())
			}
			stage := a.preview.stage
			if stage != nil && (stage.layers[0].target.id != "" || stage.line != nil || stage.audio.goal.Track != "" || stage.baseline.Active()) {
				t.Fatal("the old stage remained visible on restart")
			}
			opening := stageJSON(t, `{"ok":true,"currentIndex":-1,"stopLine":2,"timing":{"kind":"directive","autoAdvance":0},
				"stage":{"events":[{"beat":0,"kind":"directive","name":"bg","positionalArgs":["opening"],"namedArgs":{"transition":"black"},
				"afterItem":-1,"reached":true,"atCurrent":true},
				{"beat":0,"kind":"directive","name":"playBgm","positionalArgs":["opening-theme"],"afterItem":-1,"reached":true,"atCurrent":true},
				{"beat":0,"kind":"directive","name":"flash","afterItem":-1,"reached":true,"atCurrent":true}]}}`)
			deliverStage(t, tt, client, opening)
			if stage != nil && (stage.layers[0].target.id != "" || stage.backgroundAt.IsZero()) {
				t.Fatal("the opening transition did not begin from an empty stage")
			}
			if stage != nil && (stage.audio.goal.Track != "opening-theme" || len(stage.pulses) != 1) {
				t.Fatal("the opening music or one-shot effect did not start")
			}
			tt.Advance(500 * time.Millisecond)
			tt.Frame()
			if stage != nil && stage.layers[0].target.id != "opening" {
				t.Fatal("the opening background did not appear at the transition midpoint")
			}
			if client.latest() != req {
				t.Fatal("the opening directive advanced early")
			}
			tt.Advance(500 * time.Millisecond)
			tt.Frame()
			if step := client.latest(); step.ExtraSteps != 1 || step.EntryBlock != nil || step.TargetLine != 2 {
				t.Fatal("the active preview did not continue from the opening directive", step)
			}
			line := coreReply{OK: true, CurrentIndex: 0, Items: []coreItem{{Kind: "line", Text: "First", LineNumber: 3}}, Timing: &coreTiming{Kind: "line", Reading: 1}}
			deliverStage(t, tt, client, line)
			tt.Advance(2 * time.Second)
			if client.latest().ExtraSteps != 1 || a.paper.scrollY() != scroll || a.doc.Editor.Cursor != cursor {
				t.Fatal("the first sentence did not wait or the manuscript moved")
			}
			rect, ok := a.paper.caret(cursor)
			if !ok {
				t.Fatal("manuscript caret unavailable")
			}
			tt.ClickAt(rect.X, toolbarHeight+rect.Y+rect.H/2)
			tt.Frame()
			req = client.latest()
			if a.preview.active || req == nil || !sameOptionalString(req.EntryBlock, new("Watch")) || req.TargetLine != 40 || req.ExtraSteps != 0 {
				t.Fatal("clicking the manuscript did not resume frozen cursor following", req, a.preview.active)
			}
		})
	}
}

func TestPreviewSessionDebouncesTypingAndFollowsBeatChanges(t *testing.T) {
	a, tt := openTestLab(t, ": Alpha\n: Beta", 1080)
	client := newPreviewTestClient()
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
	// Drive a frame exactly at the deadline, even when a refresh immediately
	// before it has just rearmed the headless timer.
	tt.Frame()
	if got := client.latest(); got == nil || got.TargetLine != 1 || got.Text != ": Alpha!?\n: Beta" {
		t.Fatalf("debounced request = %+v, now=%v last frame=%v due=%v", got, tt.Now(), a.now, a.previewSession.due)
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
	client := newPreviewTestClient()
	a.previewSession = previewSession{client: client, started: true}
	place(t, a, tt, 1, ktory.BodyField, -1)
	first := client.latest()
	if first == nil || first.EntryBlock == nil || *first.EntryBlock != "Watch" {
		t.Fatalf("initial section request = %+v", first)
	}
	tt.Key(0, ui.KeyEnter)
	tt.Key(ui.Shift, ui.KeyTab)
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
	a, tt := openTestLab(t, sampleCoreEditor(t).Text, 1200)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	client := newPreviewTestClient()
	a.previewSession = previewSession{client: client, started: true}
	place(t, a, tt, 58, ktory.BodyField, 0)
	first := client.latest()
	if first == nil || first.TargetLine != 59 || first.Locale != nil || first.SecondaryLocale != nil {
		t.Fatalf("initial request = %+v", first)
	}
	p := &a.preview
	p.apply(coreReply{OK: true, Locale: "zh", Languages: []string{"zh", "ja", "en"}, CurrentIndex: -1})
	tt.Frame()
	segments := p.toolbar.segments
	if len(segments) != 4 || segments[0].locale != "" || segments[1].locale != "zh" || segments[2].locale != "ja" || segments[3].locale != "en" {
		t.Fatal("sample does not show the script and three primary-language segments")
	}
	click := func(box ui.Rect) {
		t.Helper()
		x := a.editorWidth + dividerWidth + box.X + box.W/2
		tt.ClickAt(x, box.Y+box.H/2)
	}
	click(p.toolbar.segments[1].hit)
	if got := client.latest(); !sameOptionalString(got.Locale, new("zh")) {
		t.Fatalf("pinning the file default must differ from following the script: %+v", got)
	}
	click(p.toolbar.secondary.hit)
	m := &a.menu
	if !m.open || m.id != "preview-secondary" || len(m.entries) != 3 ||
		!m.entries[0].disabled || m.entries[0].detail != "主语言" || m.entries[1].label != "日本語" {
		t.Fatalf("secondary language menu entries = %+v", m.entries)
	}
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	if got := client.latest(); !sameOptionalString(got.Locale, new("zh")) || !sameOptionalString(got.SecondaryLocale, new("ja")) || !samePreviewTarget(*got, *first) {
		t.Fatalf("setting Japanese as secondary gave request %+v", got)
	}
	if !m.open || !m.entries[1].checked {
		t.Fatal("secondary language selection did not update the check")
	}
	tt.Key(0, ui.KeyEscape)
	if m.open {
		t.Fatal("Escape did not dismiss secondary language menu")
	}
	click(p.toolbar.segments[2].hit)
	primary := client.latest()
	if !sameOptionalString(primary.Locale, new("ja")) || !sameOptionalString(primary.SecondaryLocale, new("zh")) ||
		!samePreviewTarget(*primary, *first) {
		t.Fatalf("switching primary to Japanese failed to swap it with secondary: %+v", primary)
	}
	click(p.toolbar.close.hit)
	if got := client.latest(); got.SecondaryLocale != nil || !samePreviewTarget(*got, *first) {
		t.Fatalf("clearing the secondary language changed the target or left it enabled: %+v", got)
	}
	click(p.toolbar.segments[3].hit)
	if got := client.latest(); !sameOptionalString(got.Locale, new("en")) || !samePreviewTarget(*got, *first) {
		t.Fatalf("switching to English gave request %+v", got)
	}
}

func TestPreviewUnlabeledOriginalAndOneLanguage(t *testing.T) {
	a, tt := openTestLab(t, ": Original\n  @en: Translation", 1200)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	client := newPreviewTestClient()
	a.previewSession = previewSession{started: true, client: client}
	tt.Frame()
	p := &a.preview
	p.apply(coreReply{OK: true, Languages: []string{"en"}, HasUnlabeledText: true, CurrentIndex: -1})
	tt.Frame()
	if entries := p.localeEntries(previewMainMenu); len(entries) != 2 || !entries[0].checked || entries[1].checked ||
		entries[0].label != tr("previewFollowScript") || entries[1].locale != "en" {
		t.Fatalf("primary menu = %+v", entries)
	}
	secondary := p.toolbar.secondary.hit
	a.applyPreviewAction(p.toolbarAction(secondary.X+5, secondary.Y+5), tt.Now())
	if req := client.latest(); req.Locale != nil || !sameOptionalString(req.SecondaryLocale, new("en")) {
		t.Fatalf("a single translation should be selectable as secondary: %+v", req)
	}
	selectPrimary := func(index int) {
		t.Helper()
		if len(p.toolbar.segments) != 2 {
			t.Fatalf("primary segments = %+v", p.toolbar.segments)
		}
		box := p.toolbar.segments[index].hit
		a.applyPreviewAction(p.toolbarAction(box.X+5, box.Y+5), tt.Now())
		tt.Frame()
	}
	selectPrimary(1)
	if req := client.latest(); !sameOptionalString(req.Locale, new("en")) || req.SecondaryLocale != nil {
		t.Fatalf("using the only named language as primary: %+v", req)
	}
	selectPrimary(0)
	if req := client.latest(); req.Locale != nil || req.SecondaryLocale != nil || p.activeLocale() != "" {
		t.Fatalf("returning to the unlabeled original: %+v", req)
	}
}

func TestPreviewLanguagesStayWithinProject(t *testing.T) {
	a, tt := openTestLab(t, ": standalone", 1200)
	t.Cleanup(a.closePreview)
	client := newPreviewTestClient()
	a.previewSession = previewSession{started: true, client: client}
	first, second := t.TempDir(), t.TempDir()
	writeOverviewFile(t, first, "first.ktr", ": Original")
	writeOverviewFile(t, first, "next.ktr", ": Next")
	writeOverviewFile(t, second, "first.ktr", ": Another project")
	a.requestProjectPath(first)
	tt.Frame()
	a.applyPreviewAction(previewPrimaryAction("zh"), tt.Now())
	a.applyPreviewAction(previewAction{changeSecondary: true, secondaryLocale: "ja"}, tt.Now())
	a.requestProjectFile(a.project.scripts[1].Path)
	tt.Frame()
	if got := client.latest(); !sameOptionalString(got.Locale, new("zh")) || !sameOptionalString(got.SecondaryLocale, new("ja")) {
		t.Fatalf("switching files within a project discarded its preview preferences: %+v", got)
	}
	a.requestProjectPath(second)
	tt.Frame()
	if got := client.latest(); got.Locale != nil || got.SecondaryLocale != nil {
		t.Fatalf("another project's preview preferences escaped: %+v", got)
	}
}

func TestPreviewLanguageControlsUseCoreLanguageList(t *testing.T) {
	a, tt := openTestLab(t, "@defaultLang: zh\n: 正文\n  @ja: 本文", 1200)
	client := newPreviewTestClient()
	a.previewSession = previewSession{client: client, started: true}
	tt.Frame()
	if len(a.preview.languages) != 0 {
		t.Fatal("language controls used the editor's local list before Core responded")
	}
	a.preview.apply(coreReply{OK: true, CurrentIndex: -1, Locale: "zh", Languages: []string{"zh", "ja", "en", "es"}})
	tt.Frame()
	a.applyPreviewAction(previewAction{locale: "fr"}, tt.Now())
	var locales []string
	for _, entry := range a.preview.localeEntries(previewMainMenu) {
		locales = append(locales, entry.locale)
	}
	if !slices.Equal(locales, []string{"", "zh", "ja", "en", "es"}) {
		t.Fatalf("language controls did not use Core's list: %v", locales)
	}
}

func TestTranslationPreviewDefaultOriginalLeavesSecondaryLanguageToCore(t *testing.T) {
	const source = "@defaultLang: ja\n: 根\n  @en: Root\n=== Lyrics ===\n  @defaultLang: en\n  @primaryLang: en\n  : Lyrics"
	a, tt := openTestLab(t, source, 1200)
	client := newPreviewTestClient()
	a.previewSession = previewSession{client: client, started: true}
	tt.Frame()
	tt.Key(ui.Ctrl, ui.Key3)
	if got := client.latest(); got == nil || !sameOptionalString(got.Locale, new("en")) || got.SecondaryLocale != nil {
		t.Fatalf("default 原文 to English changed Core's secondary language rules: %+v", got)
	}
}

func TestTranslationPreviewUsesTemporaryLocalesAndSpeakerKeepsTarget(t *testing.T) {
	const source = "@speaker yue: zh=月岛 | ja=月島\n: Alpha\n: Beta"
	a, tt := openTestLab(t, source, 1200)
	client := newPreviewTestClient()
	a.previewSession = previewSession{client: client, started: true}
	place(t, a, tt, 2, ktory.BodyField, 0)
	a.applyPreviewAction(previewAction{locale: "ja"}, tt.Now())
	a.applyPreviewAction(previewAction{changeSecondary: true, secondaryLocale: "zh"}, tt.Now())
	a.doc.Editor.SetTranslationLanguages("zh", "en")
	tt.Key(ui.Ctrl, ui.Key3)
	place(t, a, tt, 2, ktory.TranslationField, 0)
	first := client.latest()
	if first == nil || first.TargetLine != 3 || !sameOptionalString(first.Locale, new("en")) ||
		!sameOptionalString(first.SecondaryLocale, new("zh")) {
		t.Fatalf("translation did not adopt editor language pair: %+v", first)
	}
	a.playPreviewBeat(tt.Now())
	place(t, a, tt, 0, ktory.TranslationField, 0)
	if got := client.latest(); got != first || a.preview.active {
		t.Fatalf("moving into speaker card must freeze and keep the request: %+v", got)
	}
	tt.Type("Moon")
	tt.Advance(previewEditDelay)
	tt.Frame()
	if got := client.latest(); got == nil || got.TargetLine != 3 || got.Text != "@speaker yue: zh=月岛 | ja=月島 | en=Moon\n: Alpha\n: Beta" {
		t.Fatalf("speaker edit changed the target or inserted a default language: %+v, editor text %q", got, a.doc.Editor.Text)
	}
	a.doc.Editor.SetTranslationLanguages("ja", "en")
	a.setTranslationPreview(true, "ja", "en", tt.Now())
	tt.Frame()
	if got := client.latest(); got == nil || got.TargetLine != 3 || !sameOptionalString(got.Locale, new("en")) || !sameOptionalString(got.SecondaryLocale, new("ja")) {
		t.Fatalf("new translation pair changed the target or did not reach preview: %+v", got)
	}
	a.applyPreviewAction(previewAction{locale: "fr"}, tt.Now())
	a.applyPreviewAction(previewAction{changeSecondary: true, secondaryLocale: "ja"}, tt.Now())
	tt.Key(ui.Ctrl, ui.Key1)
	if got := client.latest(); got == nil || !sameOptionalString(got.Locale, new("ja")) || !sameOptionalString(got.SecondaryLocale, new("zh")) {
		t.Fatalf("leaving translation did not restore the prior trial languages: %+v", got)
	}
}
