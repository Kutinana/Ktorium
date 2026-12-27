package main

import (
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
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

func TestSearchBottomPaddingAndFade(t *testing.T) {
	a, tt := openTestLab(t, ": one\n: two", 1040)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Frame()
	top := a.paper.viewportTop
	tt.Key(ui.Ctrl, ui.KeyF)
	if a.paper.viewportTop-top != searchHeight+2*searchPadding {
		t.Fatal("find bar should have equal padding above and below")
	}
	tt.Key(ui.Ctrl, ui.KeyH)
	if a.paper.viewportTop-top != searchHeight+2*searchPadding+35 {
		t.Fatal("expanding replace lost the bottom padding")
	}

	// Use a solid background to measure the fade independently of font metrics.
	available := searchFadeHeight
	strip := ui.NewTester(func(c *ui.Context) {
		ui.Box(c).Fill().Background(ui.Hex("#000000")).DrawOver(func(out *ui.Painter, box ui.Rect) {
			a.search.drawBottomFade(out, box, ui.Hex("#FFFFFF"), available)
		})
	}, 16, 120)
	img := strip.Image()
	start, mid, end := img.RGBAAt(8, 0).R, img.RGBAAt(8, 12).R, img.RGBAAt(8, 24).R
	if start < 235 || mid <= end || mid >= start || end != 0 {
		t.Fatalf("expected paper to fade into the content, got %d, %d, %d", start, mid, end)
	}
	available = 0
	strip.Frame()
	if strip.Image().RGBAAt(8, 0).R != 0 {
		t.Fatal("the fade obscured the first line of the document")
	}
	tt.Key(0, ui.KeyEscape)
	if a.paper.viewportTop != top {
		t.Fatal("closing search left padding above the manuscript")
	}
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
	tt.ClickAt(caret.X-1, a.paper.viewportTop+caret.Y+caret.H/2)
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
	if _, ok := tt.Find("未找到匹配项"); !ok || len(a.search.matches) != 0 {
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

func TestReplaceWritingSkipsNamesAndKeepsTagsUndoable(t *testing.T) {
	const source = "@speaker rose: zh=Rose\nrose: ROSE .bg(rose)\n#choice\n  * [another rose]\n    : rose"
	a, tt := openTestLab(t, source, 1040)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Key(ui.Ctrl, ui.KeyH)
	if !a.search.open || !a.search.replaceOpen || !tt.Focused("查找") || a.search.replaceHeight.Value != 35 {
		t.Fatal("Ctrl+H did not open the expanded search bar")
	}
	tt.Type("rose")
	if !tt.HasText("全部删除") {
		t.Fatal("blank replacement did not show Delete All")
	}
	tt.Key(0, ui.KeyTab)
	if !tt.Focused("替换为") {
		t.Fatal("Tab did not focus the replacement input")
	}
	tt.Type("lily")
	tt.Key(ui.Ctrl|ui.Alt, ui.KeyEnter)
	requireSource(t, a, "@speaker rose: zh=Rose\nrose: lily .bg(rose)\n#choice\n  * [another lily]\n    : lily")
	if a.files.toast.Text != "已替换 3 处（跳过 1 处说话人名）" || len(a.files.toast.Actions) != 1 {
		t.Fatalf("unexpected replace toast: %+v", a.files.toast)
	}
	if err := tt.Click("撤销"); err != nil {
		t.Fatal(err)
	}
	requireSource(t, a, source)
	if a.doc.Editor.CanUndo() {
		t.Fatal("replace all created more than one undo step")
	}
	tt.Key(0, ui.KeyEnter)
	requireSource(t, a, "@speaker rose: zh=Rose\nrose: lily .bg(rose)\n#choice\n  * [another rose]\n    : rose")
	if hit, ok := a.search.match(); !ok || hit.field != ktory.OptionField {
		t.Fatalf("replace did not skip the name and advance to the next match: %+v", hit)
	}
	tt.Key(0, ui.KeyEscape)
	if a.search.open || !tt.Focused("剧本") {
		t.Fatal("Escape did not close the whole bar")
	}
}

func TestReplaceTranslationScopeAndScriptExplanation(t *testing.T) {
	const source = "@defaultLang: zh\n: rose\n  @ja: rose\n  @en: rose"
	a, tt := openTestLab(t, source, 930)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.setMode(ktory.TranslationMode)
	a.doc.Editor.SetTranslationLanguages("zh", "ja")
	tt.Frame()
	tt.Key(ui.Ctrl, ui.KeyH)
	tt.Type("rose")
	tt.Key(0, ui.KeyTab)
	tt.Type("lily")
	tt.Key(ui.Ctrl|ui.Alt, ui.KeyEnter)
	requireSource(t, a, "@defaultLang: zh\n: rose\n  @ja: lily\n  @en: rose")
	if err := tt.Click("原文和译文"); err != nil {
		t.Fatal(err)
	}
	tt.Key(ui.Ctrl|ui.Alt, ui.KeyEnter)
	requireSource(t, a, "@defaultLang: zh\n: lily\n  @ja: lily\n  @en: rose")
	tt.Key(0, ui.KeyEscape)
	a.setMode(ktory.ScriptMode)
	tt.Frame()
	tt.Key(ui.Ctrl, ui.KeyH)
	if a.search.replaceOriginal || !a.search.replaceOpen || !tt.HasText(messages().SearchReplaceAll()) {
		t.Fatal("script mode did not keep the replace row active")
	}
	tt.Key(0, ui.KeyTab)
	if !tt.Focused(messages().SearchReplacement()) {
		t.Fatal("Tab did not focus the replacement input in Script mode")
	}
	tt.Key(ui.Ctrl|ui.Alt, ui.KeyEnter)
	tt.Frame()
	if !a.search.review.open {
		t.Fatal("Script mode Replace All did not open the review dialog")
	}
	requireSource(t, a, "@defaultLang: zh\n: lily\n  @ja: lily\n  @en: rose")
	if err := tt.Click(messages().SearchReviewApply()); err != nil {
		t.Fatal(err)
	}
	requireSource(t, a, "@defaultLang: zh\n: lily\n  @ja: lily\n  @en: lily")
	a.command("undo", a.now)
	requireSource(t, a, "@defaultLang: zh\n: lily\n  @ja: lily\n  @en: rose")
}

func TestReplacePerformanceProtectsStructureAndInlineComments(t *testing.T) {
	const source = "// rose\n@speaker rose: zh=rose\n=== rose ===\n  rose: rose .bg(rose) // rose\n    @en: rose // rose\n  #choice\n    * [rose] -> rose\n"
	a, tt := openTestLab(t, source, 960)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.setMode(ktory.Performance)
	tt.Frame()
	tt.Key(ui.Ctrl, ui.KeyH)
	tt.Type("rose")
	tt.Key(0, ui.KeyTab)
	tt.Type("lily")
	tt.Key(ui.Ctrl|ui.Alt, ui.KeyEnter)
	requireSource(t, a, "// rose\n@speaker rose: zh=rose\n=== rose ===\n  rose: lily .bg(rose) // rose\n    @en: lily // rose\n  #choice\n    * [lily] -> rose\n")
}

func TestSearchUsesSelectedOccurrenceAndReplacesSeedOnTyping(t *testing.T) {
	a, tt := openTestLab(t, ": rose\n: rose or rose\n: lily", 920)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	e := a.doc.Editor
	e.SetCursor(positionAt(t, a, 1, ktory.BodyField, len("rose or rose")), false)
	e.SetCursor(positionAt(t, a, 1, ktory.BodyField, len("rose or ")), true)
	tt.Frame()
	tt.Key(ui.Ctrl, ui.KeyF)
	hit, ok := a.search.match()
	if !ok || a.search.query != "rose" || a.search.current != 2 || hit.position != e.Cursor {
		t.Fatalf("find lost the selected occurrence: query=%q current=%d hit=%+v", a.search.query, a.search.current, hit)
	}
	tt.Type("lily")
	if a.search.query != "lily" || len(a.search.matches) != 1 {
		t.Fatalf("typing did not replace the preselected query: %q", a.search.query)
	}
}

func TestReplaceFieldSurvivesPaletteAndExplainsProtectedHits(t *testing.T) {
	a, tt := openTestLab(t, "@speaker sam: zh=Sam\nsam: hello", 900)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Key(ui.Ctrl, ui.KeyH)
	tt.Type("Sam")
	if !tt.HasText(messages().SearchReadOnlyMatches()) || a.search.hasReplaceMatch() {
		t.Fatal("protected matches did not explain why replacement is unavailable")
	}
	tt.Key(0, ui.KeyTab)
	tt.Compose("sa", 2)
	tt.Key(ui.Ctrl, ui.KeyP)
	if a.commandPalette.open {
		t.Fatal("the palette interrupted replacement composition")
	}
	tt.Compose("", 0)
	tt.Key(ui.Ctrl, ui.KeyP)
	if !a.commandPalette.open {
		t.Fatal("palette did not open from replacement")
	}
	tt.Key(0, ui.KeyEscape)
	if !tt.Focused(messages().SearchReplacement()) {
		t.Fatal("palette dismissal lost replacement field focus")
	}
}

func TestSearchTogglesAndInvalidRegexAcrossModes(t *testing.T) {
	const source = "@defaultLang: en\n=== Ash ===\n: Ash did not wash ashamed ash.\n  @ja: Ash wash ash\n* [Ash option]\n  : ash\n"
	a, tt := openTestLab(t, source, 1040)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})

	// Writing mode: default case-insensitive literal matches Ash, wash, ashamed, ash, Ash, ash (6 hits).
	tt.Key(ui.Ctrl, ui.KeyF)
	tt.Type("Ash")
	if got := len(a.search.matches); got != 6 {
		t.Fatalf("writing default matches = %d, want 6", got)
	}
	// Toggle Case Sensitive via Alt+C -> matches Ash (body) and Ash (option) = 2.
	tt.Key(ui.Alt, ui.KeyC)
	if !a.search.options.caseSensitive || len(a.search.matches) != 2 {
		t.Fatalf("case sensitive matches = %d (flag=%v), want 2", len(a.search.matches), a.search.options.caseSensitive)
	}
	// Toggle Whole Word via Alt+W -> still 2 (both are whole word Ash); turn Case Sensitive off -> 4 (Ash, ash, Ash, ash).
	tt.Key(ui.Alt, ui.KeyW)
	tt.Key(ui.Alt, ui.KeyC)
	if a.search.options.caseSensitive || !a.search.options.wholeWord || len(a.search.matches) != 4 {
		t.Fatalf("whole word matches = %d, want 4", len(a.search.matches))
	}
	// Turn Case Sensitive back on via button click -> 2.
	if err := tt.Click(messages().SearchCaseSensitive()); err != nil {
		t.Fatal(err)
	}
	if len(a.search.matches) != 2 {
		t.Fatalf("case+whole-word matches = %d, want 2", len(a.search.matches))
	}

	// Performance mode: includes === Ash === too -> 3 hits (=== Ash ===, body Ash, option Ash) plus @ja: Ash = 4.
	a.setMode(ktory.Performance)
	tt.Frame()
	if len(a.search.matches) != 4 {
		t.Fatalf("performance case+whole-word matches = %d, want 4", len(a.search.matches))
	}

	// Script mode: same 4 hits.
	a.setMode(ktory.ScriptMode)
	tt.Frame()
	if len(a.search.matches) != 4 {
		t.Fatalf("script case+whole-word matches = %d, want 4", len(a.search.matches))
	}

	// Translation mode (en -> ja): Ash in original body, Ash in ja body, Ash in option = 3 hits.
	a.setMode(ktory.TranslationMode)
	a.doc.Editor.SetTranslationLanguages("en", "ja")
	tt.Frame()
	if len(a.search.matches) != 3 {
		t.Fatalf("translation case+whole-word matches = %d, want 3", len(a.search.matches))
	}

	// Structure mode: section "Ash" and branch option "Ash option" match case-sensitively (2 nodes);
	// searching lowercase "ash" with Case Sensitive on matches 0 nodes.
	a.setMode(structureMode)
	tt.Frame()
	if len(a.search.matches) != 2 {
		t.Fatalf("structure case+whole-word matches = %d, want 2", len(a.search.matches))
	}
	a.search.query = "ash"
	a.syncSearch()
	if len(a.search.matches) != 0 {
		t.Fatalf("structure case-sensitive lowercase 'ash' matches = %d, want 0", len(a.search.matches))
	}
	// Toggle Regex via Alt+R and enter an invalid regex in Structure mode.
	tt.Key(ui.Alt, ui.KeyR)
	a.search.query = "[unclosed"
	a.syncSearch()
	tt.Frame()
	if a.search.patternErr == nil || a.search.query != "[unclosed" || len(a.search.matches) != 0 {
		t.Fatalf("invalid regex state in structure mode: err=%v query=%q matches=%d",
			a.search.patternErr, a.search.query, len(a.search.matches))
	}
	if !tt.HasText(messages().SearchInvalidRegex()) {
		t.Fatal("invalid regex did not show inline error text")
	}

	// Exit Structure mode (which closes search) and reopen search in Writing mode: invalid regex still shows error without clearing query.
	a.setMode(ktory.Writing)
	tt.Frame()
	tt.Key(ui.Ctrl, ui.KeyF)
	tt.Frame()
	if a.search.patternErr == nil || a.search.query != "[unclosed" || !tt.HasText(messages().SearchInvalidRegex()) {
		t.Fatalf("invalid regex state in writing mode: err=%v query=%q", a.search.patternErr, a.search.query)
	}
}

func TestReplaceSpeakersToggleAndScriptMode(t *testing.T) {
	const source = "@speaker ash: zh=Ash\nash: Ash greeted ash."
	a, tt := openTestLab(t, source, 1040)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.setMode(ktory.ScriptMode)
	tt.Frame()

	tt.Key(ui.Ctrl, ui.KeyH)
	tt.Type("ash")
	tt.Key(0, ui.KeyTab)
	tt.Type("kai")

	// Speaker toggle defaults to off: Replace All opens review dialog, skipping @speaker id, value, and dialogue prefix (3 speaker hits).
	if a.search.replaceSpeakers {
		t.Fatal("speaker replacement should default to off")
	}
	tt.Key(ui.Ctrl|ui.Alt, ui.KeyEnter)
	tt.Frame()
	if !a.search.review.open || a.search.review.skipped != 3 || len(a.search.review.spans) != 2 {
		t.Fatalf("unexpected script review state (speakers off): open=%v skipped=%d spans=%d",
			a.search.review.open, a.search.review.skipped, len(a.search.review.spans))
	}
	// Cancel via Escape leaves document unchanged.
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if a.search.review.open || a.doc.Editor.Text != source || a.doc.Editor.CanUndo() {
		t.Fatalf("cancelling review altered document or left dialog open: open=%v canUndo=%v",
			a.search.review.open, a.doc.Editor.CanUndo())
	}
	// Re-open and confirm Replace All.
	tt.Key(ui.Ctrl|ui.Alt, ui.KeyEnter)
	tt.Frame()
	if err := tt.Click(messages().SearchReviewApply()); err != nil {
		t.Fatal(err)
	}
	requireSource(t, a, "@speaker ash: zh=Ash\nash: kai greeted kai.")
	if a.files.toast.Text != messages().SearchReplacedSkipped(2, 3) {
		t.Fatalf("unexpected skipped speaker toast: %q, want %q", a.files.toast.Text, messages().SearchReplacedSkipped(2, 3))
	}
	a.command("undo", a.now)
	requireSource(t, a, source)

	// Enable speaker replacement toggle: Replace All review includes speakers and applies all 5 occurrences in one Undo step.
	if err := tt.Click(messages().SearchReplaceSpeakers()); err != nil {
		t.Fatal(err)
	}
	if !a.search.replaceSpeakers {
		t.Fatal("clicking speaker toggle did not enable replaceSpeakers")
	}
	tt.Key(ui.Ctrl|ui.Alt, ui.KeyEnter)
	tt.Frame()
	if !a.search.review.open || a.search.review.speakerCount != 3 || len(a.search.review.spans) != 5 {
		t.Fatalf("unexpected script review state (speakers on): open=%v speakers=%d spans=%d",
			a.search.review.open, a.search.review.speakerCount, len(a.search.review.spans))
	}
	if err := tt.Click(messages().SearchReviewApply()); err != nil {
		t.Fatal(err)
	}
	requireSource(t, a, "@speaker kai: zh=kai\nkai: kai greeted kai.")
	if a.files.toast.Text != messages().SearchReplaced(5) {
		t.Fatalf("unexpected replace-all toast with speakers enabled: %q", a.files.toast.Text)
	}
	a.command("undo", a.now)
	requireSource(t, a, source)
	if a.doc.Editor.CanUndo() {
		t.Fatal("script mode replace all created more than one undo step")
	}

	// Verify Writing mode also replaces speaker when enabled.
	a.setMode(ktory.Writing)
	tt.Frame()
	tt.Key(ui.Ctrl|ui.Alt, ui.KeyEnter)
	requireSource(t, a, "@speaker ash: zh=Ash\nkai: kai greeted kai.")
}

func TestRegexReplaceCaptureGroupExpansion(t *testing.T) {
	const source = ": item-01 and item-02\n: keep literal"
	a, tt := openTestLab(t, source, 1040)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})

	tt.Key(ui.Ctrl, ui.KeyH)
	tt.Key(ui.Alt, ui.KeyR) // enable regex
	tt.Key(ui.Alt, ui.KeyW) // enable whole word to ensure non-capturing wrapper preserves $1/$2
	tt.Type(`(item)-(\d+)`)
	tt.Key(0, ui.KeyTab)
	tt.Type(`#$2:$1`)

	// Single Replace expands first match only.
	tt.Key(0, ui.KeyEnter)
	requireSource(t, a, ": #01:item and item-02\n: keep literal")

	// Undo and test Replace All expands both matches.
	a.command("undo", a.now)
	requireSource(t, a, source)
	tt.Key(ui.Ctrl|ui.Alt, ui.KeyEnter)
	requireSource(t, a, ": #01:item and #02:item\n: keep literal")
	a.command("undo", a.now)
	requireSource(t, a, source)
}

func TestProjectFindInFilesSearchAndNavigation(t *testing.T) {
	a, tt := openTestLab(t, ": standalone", 1200)
	t.Cleanup(a.closePreview)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})

	folder := t.TempDir()
	writeOverviewFile(t, folder, "opening.ktr", ": Alpha line one\n: beta line two")
	writeOverviewFile(t, folder, "scenes/chapter.ktr", ": intro\n: Another alpha here\n: third line")
	a.files.dialogs = &testFileDialogs{openPath: folder}
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyO)
	root := a.project.workspace.Root()
	first := filepath.Join(root, "opening.ktr")
	second := filepath.Join(root, "scenes", "chapter.ktr")
	if a.doc.Path != first {
		t.Fatalf("active file = %q, want %q", a.doc.Path, first)
	}

	// Make an unsaved edit in the active file before opening Find in Files.
	place(t, a, tt, 1, ktory.BodyField, -1)
	tt.Type(" alphaDraft")
	if !a.doc.Dirty() {
		t.Fatal("expected active file to be dirty")
	}

	// Open Find in Files with global shortcut Ctrl+Alt+F.
	tt.Key(ui.Ctrl|ui.Alt, ui.KeyF)
	if !a.project.searchOpen || !a.project.sidebar {
		t.Fatal("Ctrl+Alt+F did not open Find in Files in the project sidebar")
	}
	tt.Type("alpha")
	tt.Frame()
	if a.project.search.fileCount != 2 || a.project.search.totalHits != 3 {
		t.Fatalf("Find in Files got %d files / %d hits, want 2 files / 3 hits (including unsaved active edit)",
			a.project.search.fileCount, a.project.search.totalHits)
	}

	// Toggle Case Sensitive in Find in Files via Alt+C -> "Alpha" is excluded, leaving "alphaDraft" and "alpha" (2 files / 2 hits).
	tt.Key(ui.Alt, ui.KeyC)
	tt.Frame()
	if a.project.search.fileCount != 2 || a.project.search.totalHits != 2 {
		t.Fatalf("case-sensitive Find in Files got %d files / %d hits, want 2 / 2",
			a.project.search.fileCount, a.project.search.totalHits)
	}
	// Toggle Whole Word via Alt+W -> "alphaDraft" is excluded, leaving only "alpha" in scenes/chapter.ktr (1 file / 1 hit).
	tt.Key(ui.Alt, ui.KeyW)
	tt.Frame()
	if a.project.search.fileCount != 1 || a.project.search.totalHits != 1 {
		t.Fatalf("case+whole-word Find in Files got %d files / %d hits, want 1 / 1",
			a.project.search.fileCount, a.project.search.totalHits)
	}
	tt.Key(ui.Alt, ui.KeyW) // back to substring
	tt.Key(ui.Alt, ui.KeyC) // back to case-insensitive
	tt.Frame()

	// Test invalid regex in Find in Files does not crash or clear query.
	tt.Key(ui.Alt, ui.KeyR)
	a.project.search.query = "[bad"
	tt.Frame()
	if a.project.search.patternErr == nil || a.project.search.query != "[bad" {
		t.Fatalf("invalid regex in Find in Files: err=%v query=%q", a.project.search.patternErr, a.project.search.query)
	}
	tt.Key(ui.Alt, ui.KeyR)
	a.project.search.query = "alpha"
	tt.Frame()

	// Click a match in the active file (line 2) -> jumps cursor to line 2 and syncs in-file search.
	var activeRow projectSearchRow
	var otherRow projectSearchRow
	for _, row := range a.project.search.rows {
		if row.header {
			continue
		}
		if sameFilePath(row.path, first) && row.match.line == 2 {
			activeRow = row
		}
		if sameFilePath(row.path, second) && row.match.line == 2 {
			otherRow = row
		}
	}
	if activeRow.match.line != 2 || otherRow.match.line != 2 {
		t.Fatalf("missing expected match rows: active=%+v other=%+v", activeRow, otherRow)
	}
	activeLabel := "opening.ktr:2 " + activeRow.match.snippet
	if err := tt.Click(activeLabel); err != nil {
		t.Fatal(err)
	}
	if fileCursorLine(a.doc.Editor) != 2 || !a.search.open || a.search.query != "alpha" {
		t.Fatalf("clicking active file match left line=%d searchOpen=%v query=%q",
			fileCursorLine(a.doc.Editor), a.search.open, a.search.query)
	}

	// Click a match in scenes/chapter.ktr while opening.ktr is dirty -> prompts to save, then opens chapter.ktr at line 2.
	otherLabel := "scenes/chapter.ktr:2 " + otherRow.match.snippet
	if err := tt.Click(otherLabel); err != nil {
		t.Fatal(err)
	}
	if a.files.confirm == nil {
		t.Fatal("switching away from dirty file did not trigger unsaved-change confirmation")
	}
	tt.Key(0, ui.KeyEnter) // confirm save and switch
	tt.Frame()
	if a.doc.Path != second || fileCursorLine(a.doc.Editor) != 2 {
		t.Fatalf("after clicking chapter match: path=%q line=%d, want %q line 2",
			a.doc.Path, fileCursorLine(a.doc.Editor), second)
	}
	if !a.search.open || a.search.query != "alpha" || len(a.search.matches) != 1 || !strings.Contains(a.doc.Editor.Text, "Another alpha here") {
		t.Fatalf("in-file search did not sync after project jump: open=%v query=%q matches=%d",
			a.search.open, a.search.query, len(a.search.matches))
	}
}

func TestMultilingualWholeWordDocumentAndProjectSearch(t *testing.T) {
	const docSource = ":  Hello  (Hello) Hello, HelloWorld aHello\n" +
		":  灯塔  「灯塔」 灯塔。 海边的灯塔下 灯塔2\n" +
		":  こんにちは  「こんにちは」 こんにちは！ こんにちは世界 あこんにちは\n" +
		":  école  (école) l'école préécole écoles école_2\n"

	// 1. Document search with Whole Word ON vs OFF across multilingual scripts.
	e := ktory.NewEditor(docSource)
	cases := []struct {
		query         string
		wantWholeWord int
		wantSubstring int
	}{
		{"Hello", 3, 5},
		{"灯塔", 3, 5},
		{"こんにちは", 3, 5},
		{"école", 3, 6},
	}
	for _, tc := range cases {
		s := searchState{open: true, query: tc.query, options: searchOptions{wholeWord: true}}
		s.update(e)
		if got := len(s.matches); got != tc.wantWholeWord {
			t.Fatalf("document Whole Word %q: got %d matches, want %d", tc.query, got, tc.wantWholeWord)
		}
		for _, m := range s.matches {
			if m.span.End-m.span.Start != len(tc.query) {
				t.Fatalf("document Whole Word %q altered matched span: %q", tc.query, e.Text[m.span.Start:m.span.End])
			}
		}
		// Ordinary substring search remains available for continuous CJK and other text.
		sSub := searchState{open: true, query: tc.query, options: searchOptions{wholeWord: false}}
		sSub.update(e)
		if got := len(sSub.matches); got != tc.wantSubstring {
			t.Fatalf("document substring %q: got %d matches, want %d", tc.query, got, tc.wantSubstring)
		}
	}

	// 2. Regex + Whole Word preserves matched spans and non-ASCII capture groups.
	const regexSource = ":  灯塔-01  海边灯塔-02  (école-03)  préécole-04\n"
	aRegex, ttRegex := openTestLab(t, regexSource, 1040)
	ttRegex.SetPreferences(ui.Preferences{ReduceMotion: true})
	ttRegex.Key(ui.Ctrl, ui.KeyH)
	ttRegex.Key(ui.Alt, ui.KeyR)
	ttRegex.Key(ui.Alt, ui.KeyW)
	aRegex.search.query = `(灯塔|école)-(\d+)`
	aRegex.syncSearch()
	if got := len(aRegex.search.matches); got != 2 {
		t.Fatalf("regex+wholeWord multilingual matches = %d, want 2", got)
	}
	aRegex.search.replacement = `[$2:$1]`
	ttRegex.Frame()
	aRegex.replaceSearch(true)
	requireSource(t, aRegex, ":  [01:灯塔]  海边灯塔-02  ([03:école])  préécole-04\n")
	aRegex.command("undo", aRegex.now)
	requireSource(t, aRegex, regexSource)

	// 3. Find in Files: multilingual Whole Word positive/negative cases including an unsaved active document, remaining read-only.
	a, tt := openTestLab(t, ": standalone", 1200)
	t.Cleanup(a.closePreview)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})

	folder := t.TempDir()
	writeOverviewFile(t, folder, "opening.ktr", ":  Hello  HelloWorld\n:  灯塔  海边灯塔")
	writeOverviewFile(t, folder, "scenes/chapter.ktr", ":  こんにちは  こんにちは世界\n:  école  écoles  l'école")
	a.files.dialogs = &testFileDialogs{openPath: folder}
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyO)

	// Add an unsaved edit to the active document with standalone and embedded multilingual words.
	place(t, a, tt, 1, ktory.BodyField, -1)
	tt.Type(" 「灯塔」 新灯塔 こんにちは école")
	if !a.doc.Dirty() {
		t.Fatal("expected active document to have unsaved edits")
	}
	unsavedBefore := a.doc.Editor.Text

	tt.Key(ui.Ctrl|ui.Alt, ui.KeyF)
	tt.Key(ui.Alt, ui.KeyW) // enable Whole Word in Find in Files

	projectCases := []struct {
		query     string
		wholeWord bool
		wantFiles int
		wantHits  int
	}{
		{"Hello", true, 1, 1},
		{"灯塔", true, 1, 2},     // opening.ktr: " 灯塔 " and unsaved "「灯塔」" (excludes "海边灯塔" and "新灯塔")
		{"灯塔", false, 1, 4},    // substring finds all 4 including continuous CJK
		{"こんにちは", true, 2, 2},  // unsaved opening.ktr + chapter.ktr (excludes "こんにちは世界")
		{"école", true, 2, 3},  // unsaved opening.ktr + chapter.ktr (" école " and "l'école", excludes "écoles")
	}
	for _, tc := range projectCases {
		a.project.search.query = tc.query
		a.project.search.options.wholeWord = tc.wholeWord
		tt.Frame()
		if a.project.search.fileCount != tc.wantFiles || a.project.search.totalHits != tc.wantHits {
			t.Fatalf("Find in Files query=%q wholeWord=%v: got %d files / %d hits, want %d / %d",
				tc.query, tc.wholeWord, a.project.search.fileCount, a.project.search.totalHits, tc.wantFiles, tc.wantHits)
		}
	}
	// Verify project-wide search stayed strictly read-only.
	if a.doc.Editor.Text != unsavedBefore {
		t.Fatal("Find in Files modified the active document")
	}
}

func TestScriptModeReplaceAllReviewStructuralFlagsCancelRegexAndUndo(t *testing.T) {
	const source = "// ash-01 comment\n@speaker ash: zh=Ash\n=== ash-02 ===\nash: ash-03 .bg(ash-04) // ash-05\n#choice\n  * [ash-06] -> ash-07\n"
	a, tt := openTestLab(t, source, 1080)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.setMode(ktory.ScriptMode)
	tt.Frame()

	tt.Key(ui.Ctrl, ui.KeyH)
	tt.Key(ui.Alt, ui.KeyR) // regex mode
	tt.Key(ui.Alt, ui.KeyW) // whole word
	a.search.query = `(ash)-(\d+)`
	a.search.replacement = `kai_${2}_$1`
	a.syncSearch()
	tt.Frame()

	// Trigger Replace All in ScriptMode -> opens review dialog without modifying text.
	a.replaceSearch(true)
	tt.Frame()
	r := &a.search.review
	if !r.open {
		t.Fatal("expected ScriptMode Replace All to open review dialog")
	}
	if a.doc.Editor.Text != source || a.doc.Dirty() || a.doc.Editor.CanUndo() {
		t.Fatal("opening review dialog mutated the document before confirmation")
	}
	// 7 matches total: 2 prose (ash-03, ash-06) + 5 structural (comment ash-01, syntax ash-02, tag ash-04, comment ash-05, syntax ash-07).
	if len(r.spans) != 7 || r.proseCount != 2 || r.structuralCount != 5 {
		t.Fatalf("review scope = spans:%d prose:%d structural:%d, want 7/2/5", len(r.spans), r.proseCount, r.structuralCount)
	}
	if !tt.HasText(messages().SearchReviewTitle()) ||
		!tt.HasText(messages().SearchReviewStructuralWarning(5)) ||
		!tt.HasText(messages().SearchReviewKindComment()) ||
		!tt.HasText(messages().SearchReviewKindTag()) ||
		!tt.HasText(messages().SearchReviewKindSyntax()) {
		t.Fatal("review dialog missing title, structural warning, or structural kind badges")
	}
	// Verify regex captures are expanded in the preview lines.
	foundPreview := false
	for _, line := range r.lines {
		if line.line == 4 && strings.Contains(line.after, "kai_03_ash") && strings.Contains(line.after, ".bg(kai_04_ash)") && strings.Contains(line.after, "// kai_05_ash") {
			foundPreview = true
		}
	}
	if !foundPreview {
		t.Fatalf("review preview did not show expanded regex captures: %+v", r.lines)
	}

	// Cancel via Cancel button -> no changes made.
	if err := tt.Click(messages().SettingsCancel()); err != nil {
		t.Fatal(err)
	}
	if r.open || a.doc.Editor.Text != source || a.doc.Dirty() || a.doc.Editor.CanUndo() {
		t.Fatalf("Cancel button did not cancel cleanly: open=%v dirty=%v canUndo=%v",
			r.open, a.doc.Dirty(), a.doc.Editor.CanUndo())
	}

	// Re-open and confirm -> applies all 7 regex-captured replacements in one Undo step, leaving @speaker untouched.
	a.replaceSearch(true)
	tt.Frame()
	if err := tt.Click(messages().SearchReviewApply()); err != nil {
		t.Fatal(err)
	}
	want := "// kai_01_ash comment\n@speaker ash: zh=Ash\n=== kai_02_ash ===\nash: kai_03_ash .bg(kai_04_ash) // kai_05_ash\n#choice\n  * [kai_06_ash] -> kai_07_ash\n"
	requireSource(t, a, want)
	if r.open {
		t.Fatal("review dialog stayed open after applying")
	}

	// One-step Undo restores the entire document.
	a.command("undo", a.now)
	requireSource(t, a, source)
	if a.doc.Editor.CanUndo() {
		t.Fatal("confirmed ScriptMode Replace All created more than one undo step")
	}
}
