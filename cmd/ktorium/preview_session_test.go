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
	p.apply(coreReply{OK: true, Locale: "zh-Hans", Languages: []string{"zh-Hans", "ja", "en"}, CurrentIndex: -1})
	tt.Frame()
	segments := p.toolbar.segments
	if len(segments) != 4 || segments[0].locale != "" || segments[1].locale != "zh-Hans" || segments[2].locale != "ja" || segments[3].locale != "en" {
		t.Fatal("sample does not show the script and three primary-language segments")
	}
	click := func(box ui.Rect) {
		t.Helper()
		x := a.editorWidth + dividerWidth + box.X + box.W/2
		tt.ClickAt(x, box.Y+box.H/2)
	}
	click(p.toolbar.segments[1].hit)
	if got := client.latest(); !sameOptionalString(got.Locale, new("zh-Hans")) {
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
	if got := client.latest(); !sameOptionalString(got.Locale, new("zh-Hans")) || !sameOptionalString(got.SecondaryLocale, new("ja")) || !samePreviewTarget(*got, *first) {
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
	if !sameOptionalString(primary.Locale, new("ja")) || !sameOptionalString(primary.SecondaryLocale, new("zh-Hans")) ||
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
	if !slices.Equal(locales, []string{"", "ja", "en", "es"}) {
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

func TestPreviewConditionsPopoverBranchesAndReset(t *testing.T) {
	const source = "#if flag_a\n  : Branch A\n#elif flag_b\n  : Branch B\n#else\n  : Branch Else\n#endif"
	for _, mode := range []string{"text", "stage"} {
		t.Run(mode, func(t *testing.T) {
			a, tt := openTestLab(t, source, 1200)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			realClient := realCoreClient(t)
			a.previewSession = previewSession{started: true, client: realClient}
			a.setStageMode(mode == "stage")
			t.Cleanup(a.closeStage)
			syncReply := func() {
				t.Helper()
				deadline := time.Now().Add(5 * time.Second)
				for time.Now().Before(deadline) {
					tt.Frame()
					if !a.preview.waiting && a.preview.lastReply != nil && sameCoreRequest(a.preview.appliedRequest, a.preview.request) {
						return
					}
					time.Sleep(time.Millisecond)
				}
				t.Fatalf("timed out waiting for preview reply: waiting=%t applied=%+v want=%+v", a.preview.waiting, a.preview.appliedRequest, a.preview.request)
			}
			firstLineText := func() string {
				if a.preview.lastReply == nil || len(a.preview.lastReply.Items) == 0 {
					return ""
				}
				return a.preview.lastReply.Items[0].Text
			}

			syncReply()
			if !slices.Equal(a.preview.conditions, []string{"flag_a", "flag_b"}) {
				t.Fatalf("discovered conditions = %v, want [flag_a flag_b]", a.preview.conditions)
			}
			if firstLineText() != "Branch A" {
				t.Fatalf("default branch = %q, want Branch A", firstLineText())
			}
			if a.preview.toolbar.conditions.hit.W == 0 {
				t.Fatal("Conditions button was hidden when script has conditions")
			}
			if got := a.preview.conditionsButtonLabel(); got != messages().PreviewConditions() {
				t.Fatalf("initial button label = %q, want %q", got, messages().PreviewConditions())
			}

			// Click the Conditions button to open the popover.
			box := a.preview.toolbar.conditions.hit
			tt.ClickAt(a.previewOrigin()+box.X+box.W/2, box.Y+box.H/2)
			m := &a.menu
			if !m.open || m.id != "preview-conditions" {
				t.Fatalf("conditions menu did not open: open=%t id=%q", m.open, m.id)
			}
			// Entries: heading, Unknown: True, Unknown: False, sep, flag_a, flag_b, sep, Reset all
			if len(m.entries) != 8 || m.entries[0].label != messages().PreviewConditionsUnknownHeading() ||
				!m.entries[1].checked || m.entries[2].checked ||
				m.entries[4].label != "flag_a" || !m.entries[4].checked || m.entries[4].detail != messages().PreviewConditionsTrue() ||
				m.entries[5].label != "flag_b" || !m.entries[5].checked || m.entries[5].detail != messages().PreviewConditionsTrue() ||
				!m.entries[7].disabled {
				t.Fatalf("unexpected initial conditions menu entries = %+v", m.entries)
			}

			// Toggle flag_a -> false (popover stays open), then toggle flag_b -> false -> true.
			m.invoke(4) // flag_a = false
			syncReply()
			if !m.open || m.entries[4].checked || m.entries[4].detail != messages().PreviewConditionsFalseOverride() ||
				a.preview.conditionsButtonLabel() != messages().PreviewConditionsCount("1") {
				t.Fatalf("toggling flag_a failed: open=%t checked=%t detail=%q label=%q",
					m.open, m.entries[4].checked, m.entries[4].detail, a.preview.conditionsButtonLabel())
			}
			if firstLineText() != "Branch B" {
				t.Fatalf("flag_a=false branch = %q, want Branch B", firstLineText())
			}

			// Switch Unknown default to False with flag_a=false; unset flag_b becomes false -> #else.
			m.invoke(2) // Unknown: False
			syncReply()
			if !m.entries[2].checked || m.entries[1].checked || m.entries[5].checked ||
				m.entries[5].detail != messages().PreviewConditionsFalse() {
				t.Fatalf("switching unknown default to False did not update menu: %+v", m.entries)
			}
			if firstLineText() != "Branch Else" {
				t.Fatalf("unknown=false branch = %q, want Branch Else", firstLineText())
			}

			// Toggle flag_b -> true while unknown=false -> #elif branch.
			m.invoke(5) // flag_b = true
			syncReply()
			if !m.entries[5].checked || m.entries[5].detail != messages().PreviewConditionsTrueOverride() ||
				a.preview.conditionsButtonLabel() != messages().PreviewConditionsCount("2") {
				t.Fatalf("toggling flag_b=true failed: checked=%t detail=%q label=%q",
					m.entries[5].checked, m.entries[5].detail, a.preview.conditionsButtonLabel())
			}
			if firstLineText() != "Branch B" {
				t.Fatalf("flag_a=false, flag_b=true branch = %q, want Branch B", firstLineText())
			}

			// Preserve overrides across cursor moves within the same document.
			place(t, a, tt, 3, ktory.BodyField, 0)
			tt.Frame()
			if len(a.previewSession.conditionOverrides) != 2 || !a.previewSession.unknownFalse {
				t.Fatalf("cursor move cleared condition state: overrides=%v unknownFalse=%t", a.previewSession.conditionOverrides, a.previewSession.unknownFalse)
			}

			// Reopen menu if closed by editor click, then click Reset all.
			if !m.open {
				box = a.preview.toolbar.conditions.hit
				tt.ClickAt(a.previewOrigin()+box.X+box.W/2, box.Y+box.H/2)
			}
			if m.entries[7].disabled {
				t.Fatal("Reset all should be enabled while overrides are active")
			}
			m.invoke(7) // Reset all
			syncReply()
			if len(a.previewSession.conditionOverrides) != 0 || a.previewSession.unknownFalse {
				t.Fatalf("Reset all left state behind: overrides=%v unknownFalse=%t", a.previewSession.conditionOverrides, a.previewSession.unknownFalse)
			}
			if got := a.preview.conditionsButtonLabel(); got != messages().PreviewConditions() {
				t.Fatalf("button label after reset = %q, want %q", got, messages().PreviewConditions())
			}
			if firstLineText() != "Branch A" {
				t.Fatalf("branch after reset = %q, want Branch A", firstLineText())
			}
			if a.doc.Editor.SourceText() != source {
				t.Fatalf("condition controls modified script source: %q", a.doc.Editor.SourceText())
			}
		})
	}
}

func TestPreviewConditionsSwitchInvalidatesContinuation(t *testing.T) {
	source := strings.Join([]string{
		": Opening",
		"#if flag",
		"  #choice",
		"    * [A]",
		"      : Route A",
		"    * [B]",
		"      : Route B",
		"#else",
		"  : Other 1",
		"  : Other 2",
		"  : Other 3",
		"#endif",
	}, "\n")
	for _, mode := range []string{"text", "stage"} {
		t.Run(mode, func(t *testing.T) {
			a, tt := openTestLab(t, source, 1200)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			realClient := realCoreClient(t)
			a.previewSession = previewSession{started: true, client: realClient}
			a.setStageMode(mode == "stage")
			t.Cleanup(a.closeStage)
			syncReply := func() {
				t.Helper()
				deadline := time.Now().Add(5 * time.Second)
				for time.Now().Before(deadline) {
					tt.Frame()
					if !a.preview.waiting && a.preview.lastReply != nil && sameCoreRequest(a.preview.appliedRequest, a.preview.request) {
						return
					}
					time.Sleep(time.Millisecond)
				}
				t.Fatalf("timed out waiting for preview reply: waiting=%t applied=%+v want=%+v",
					a.preview.waiting, a.preview.appliedRequest, a.preview.request)
			}
			currentLineText := func() string {
				if mode == "stage" {
					if a.preview.stage == nil || a.preview.stage.line == nil {
						return ""
					}
					return a.preview.stage.line.Text
				}
				if a.preview.current < 0 || a.preview.current >= len(a.preview.rows) {
					return ""
				}
				return a.preview.rows[a.preview.current].item.Text
			}

			// Start at "Opening".
			syncReply()
			if got := currentLineText(); got != "Opening" {
				t.Fatalf("initial line = %q, want Opening", got)
			}

			// Under true flag (default), advance to choice and pick A.
			a.applyPreviewAction(previewAction{advance: true}, tt.Now())
			syncReply()
			if a.preview.pending == nil || len(a.preview.pending.item.Options) != 2 {
				t.Fatalf("expected pending choice [A, B], got %+v", a.preview.pending)
			}
			optA := a.preview.pending.item.Options[0].LineNumber
			a.applyPreviewAction(previewAction{choiceLine: optA}, tt.Now())
			syncReply()
			if got := currentLineText(); got != "Route A" {
				t.Fatalf("choice A line = %q, want Route A", got)
			}
			if a.previewSession.extraSteps != 2 || len(a.previewSession.choicePath) != 1 {
				t.Fatalf("expected continuation state before toggle: extraSteps=%d choicePath=%v",
					a.previewSession.extraSteps, a.previewSession.choicePath)
			}

			// Turn flag off: must invalidate continuation and replay from "Opening".
			a.applyPreviewAction(previewAction{toggleCondition: "flag"}, tt.Now())
			syncReply()
			if a.previewSession.extraSteps != 0 || len(a.previewSession.choicePath) != 0 || a.previewSession.replay != nil {
				t.Fatalf("toggleCondition did not invalidate continuation: extraSteps=%d choicePath=%v replay=%v",
					a.previewSession.extraSteps, a.previewSession.choicePath, a.previewSession.replay)
			}
			if got := currentLineText(); got != "Opening" {
				t.Fatalf("line after turning flag off = %q, want Opening", got)
			}
			if a.preview.pending != nil {
				t.Fatalf("stale pending choice remained after turning flag off: %+v", a.preview.pending)
			}

			// First reachable line of the false branch must be "Other 1", not "Other 2".
			a.applyPreviewAction(previewAction{advance: true}, tt.Now())
			syncReply()
			if got := currentLineText(); got != "Other 1" {
				t.Fatalf("first reachable line of false branch = %q, want Other 1", got)
			}
			a.applyPreviewAction(previewAction{advance: true}, tt.Now())
			syncReply()
			if got := currentLineText(); got != "Other 2" {
				t.Fatalf("second line of false branch = %q, want Other 2", got)
			}

			// Switch flag back on: must invalidate continuation and replay from "Opening", then pick B.
			a.applyPreviewAction(previewAction{toggleCondition: "flag"}, tt.Now())
			syncReply()
			if a.previewSession.extraSteps != 0 || len(a.previewSession.choicePath) != 0 {
				t.Fatalf("switching flag back on did not invalidate continuation: extraSteps=%d choicePath=%v",
					a.previewSession.extraSteps, a.previewSession.choicePath)
			}
			if got := currentLineText(); got != "Opening" {
				t.Fatalf("line after switching flag back on = %q, want Opening", got)
			}
			a.applyPreviewAction(previewAction{advance: true}, tt.Now())
			syncReply()
			if a.preview.pending == nil || len(a.preview.pending.item.Options) != 2 {
				t.Fatalf("expected pending choice [A, B] after switching back, got %+v", a.preview.pending)
			}
			optB := a.preview.pending.item.Options[1].LineNumber
			a.applyPreviewAction(previewAction{choiceLine: optB}, tt.Now())
			syncReply()
			if got := currentLineText(); got != "Route B" {
				t.Fatalf("choice B line = %q, want Route B", got)
			}
			for _, item := range a.preview.lastReply.Items {
				if item.Text == "Route A" || strings.HasPrefix(item.Text, "Other ") {
					t.Fatalf("stale route item leaked into current reply: %+v", a.preview.lastReply.Items)
				}
			}

			// Changing unknown default to False also invalidates continuation and replay state.
			a.restartPreview(tt.Now())
			syncReply()
			a.applyPreviewAction(previewAction{advance: true}, tt.Now())
			syncReply()
			a.applyPreviewAction(previewAction{setUnknownDefault: true, unknownDefault: false}, tt.Now())
			syncReply()
			if a.previewSession.extraSteps != 0 || len(a.previewSession.choicePath) != 0 || a.previewSession.replay != nil {
				t.Fatalf("setUnknownDefault did not invalidate continuation: extraSteps=%d choicePath=%v replay=%v",
					a.previewSession.extraSteps, a.previewSession.choicePath, a.previewSession.replay)
			}
			if got := a.preview.conditionsButtonLabel(); got != messages().PreviewConditionsUnknownFalseButton() {
				t.Fatalf("button label under Unknown: False = %q, want %q", got, messages().PreviewConditionsUnknownFalseButton())
			}
			if got := currentLineText(); got != "Opening" {
				t.Fatalf("line after Unknown: False = %q, want Opening", got)
			}
			a.applyPreviewAction(previewAction{advance: true}, tt.Now())
			syncReply()
			if got := currentLineText(); got != "Other 1" {
				t.Fatalf("first line after Unknown: False = %q, want Other 1", got)
			}

			// Reset restores default (Unknown: True), invalidates continuation, and never edits the script.
			a.applyPreviewAction(previewAction{resetConditions: true}, tt.Now())
			syncReply()
			if a.previewSession.extraSteps != 0 || len(a.previewSession.choicePath) != 0 || a.previewSession.replay != nil ||
				len(a.previewSession.conditionOverrides) != 0 || a.previewSession.unknownFalse {
				t.Fatalf("resetConditions left stale state: extraSteps=%d choicePath=%v replay=%v overrides=%v unknownFalse=%t",
					a.previewSession.extraSteps, a.previewSession.choicePath, a.previewSession.replay,
					a.previewSession.conditionOverrides, a.previewSession.unknownFalse)
			}
			if got := currentLineText(); got != "Opening" {
				t.Fatalf("line after reset = %q, want Opening", got)
			}
			if a.doc.Editor.SourceText() != source {
				t.Fatalf("script source was modified: %q", a.doc.Editor.SourceText())
			}
		})
	}
}

func TestPreviewConditionsHiddenForLinearScriptAndFitsNarrowPane(t *testing.T) {
	// Linear script with no conditions hides the Conditions button and toolbar row.
	a, tt := openTestLab(t, ": Just a line", 1000)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	client := newPreviewTestClient()
	a.previewSession = previewSession{started: true, client: client}
	tt.Frame()
	a.preview.apply(coreReply{OK: true, CurrentIndex: 0, Items: []coreItem{{Kind: "line", Text: "Just a line"}}})
	tt.Frame()
	if a.preview.showConditions() || a.preview.toolbar.conditions.hit.W != 0 || a.preview.historyY != previewBarHeight {
		t.Fatalf("linear script showed conditions toolbar: show=%t hit=%+v historyY=%g",
			a.preview.showConditions(), a.preview.toolbar.conditions.hit, a.preview.historyY)
	}

	// Narrow split-pane with both languages and many conditions must not overlap or overflow.
	a2, tt2 := openTestLab(t, ": Just a line", 980)
	tt2.SetPreferences(ui.Preferences{ReduceMotion: true})
	a2.previewSession = previewSession{started: true, client: newPreviewTestClient()}
	tt2.Frame()
	var many []string
	for i := range 30 {
		many = append(many, "flag_"+string(rune('a'+i%26))+strings.Repeat("_x", i/26))
	}
	a2.preview.apply(coreReply{
		OK: true, CurrentIndex: 0, Locale: "zh",
		Languages:  []string{"zh", "en", "ja"},
		Conditions: many,
	})
	tt2.Frame()
	p := &a2.preview
	tb := &p.toolbar
	if tb.conditions.hit.W == 0 {
		t.Fatal("Conditions button missing in narrow split pane")
	}
	if tb.conditions.hit.X+tb.conditions.hit.W > p.left+p.columnWidth+.5 {
		t.Fatalf("Conditions button overflowed right edge: %+v > %g", tb.conditions.hit, p.left+p.columnWidth)
	}
	if tb.secondary.hit.W > 0 && tb.secondary.hit.X+tb.secondary.hit.W > tb.conditions.hit.X {
		t.Fatalf("secondary language overlapped Conditions button: secondary=%+v conditions=%+v", tb.secondary.hit, tb.conditions.hit)
	}
	if tb.main.hit.W > 0 && tb.secondary.hit.W > 0 && tb.main.hit.X+tb.main.hit.W > tb.secondary.hit.X {
		t.Fatalf("main language overlapped secondary language: main=%+v secondary=%+v", tb.main.hit, tb.secondary.hit)
	}

	// Popover with 30 conditions is bounded within viewport and scrollable.
	tt2.ClickAt(a2.previewOrigin()+tb.conditions.hit.X+tb.conditions.hit.W/2, tb.conditions.hit.Y+tb.conditions.hit.H/2)
	m := &a2.menu
	if !m.open || m.id != "preview-conditions" {
		t.Fatalf("conditions menu did not open in narrow pane")
	}
	if m.box.X < menuMargin || m.box.X+m.box.W > 980-menuMargin+.5 || m.limit <= 0 {
		t.Fatalf("conditions popover not bounded/scrollable: box=%+v limit=%g", m.box, m.limit)
	}

	// Ultra-narrow preview pane (260px) still keeps all controls inside columnWidth with zero overlap.
	var narrow previewPane
	narrowTT := ui.NewTesterWith(func(c *ui.Context) {
		width, height := c.Size()
		narrow.render(c, ui.Box(c).Fill(), width, height, true)
	}, 260, 420, ui.TesterOptions{Now: time.Unix(1, 0)})
	narrowTT.SetPreferences(ui.Preferences{ReduceMotion: true})
	narrow.apply(coreReply{
		OK: true, CurrentIndex: 0, Locale: "zh",
		Languages:  []string{"zh", "en", "ja"},
		Conditions: []string{"has_key", "has_lockpick"},
	})
	narrowTT.Frame()
	ntb := &narrow.toolbar
	if ntb.conditions.hit.W == 0 || ntb.conditions.hit.X+ntb.conditions.hit.W > narrow.left+narrow.columnWidth+.5 {
		t.Fatalf("ultra-narrow Conditions button invalid: %+v limit=%g", ntb.conditions.hit, narrow.left+narrow.columnWidth)
	}
	if ntb.secondary.hit.W > 0 && ntb.secondary.hit.X+ntb.secondary.hit.W > ntb.conditions.hit.X {
		t.Fatalf("ultra-narrow secondary overlapped Conditions: secondary=%+v conditions=%+v", ntb.secondary.hit, ntb.conditions.hit)
	}
	if ntb.main.hit.W > 0 && ntb.secondary.hit.W > 0 && ntb.main.hit.X+ntb.main.hit.W > ntb.secondary.hit.X {
		t.Fatalf("ultra-narrow main overlapped secondary: main=%+v secondary=%+v", ntb.main.hit, ntb.secondary.hit)
	}
}
