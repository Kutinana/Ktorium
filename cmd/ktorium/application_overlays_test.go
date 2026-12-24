package main

import (
	"fmt"
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
	"ktorium/locales"
	"ktorium/motion"
)

func TestCommandPaletteMatchesAndRanks(t *testing.T) {
	commands := []paletteCommand{
		{id: "keyword", name: "另存为", keywords: "THEME ZT"},
		{id: "interior", name: "使用主题设置"},
		{id: "unused", name: "主题预览"},
		{id: "recent", name: "主题设置"},
		{id: "pinyin", name: "字体"},
	}
	ids := func(results []paletteResult) []string {
		var ids []string
		for _, result := range results {
			ids = append(ids, result.command.id)
		}
		return ids
	}
	if got := ids(paletteResults(commands, "主题", []string{"recent"})); !slices.Equal(got, []string{"recent", "unused", "interior"}) {
		t.Fatalf("Chinese ranking = %v", got)
	}
	if got := ids(paletteResults(commands, "ZT", []string{"keyword"})); !slices.Equal(got, []string{"unused", "recent", "pinyin", "keyword"}) {
		t.Fatalf("phonetic ranking = %v", got)
	}
	if got := ids(paletteResults(commands, "Theme", nil)); !slices.Equal(got, []string{"keyword"}) {
		t.Fatalf("English keyword results = %v", got)
	}
	results := paletteResults(commands, " ", []string{"recent", "unused", "keyword", "interior", "pinyin", "missing"})
	if len(results) != 10 || !results[0].recent || results[0].top != paletteRecentHeight || results[5].recent ||
		!results[5].allHeading || results[5].top != 2*paletteRecentHeight+5*paletteRowHeight || results[5].command.id != "keyword" {
		t.Fatalf("empty-query ordering = %+v", results)
	}
}

func TestCommandPaletteScriptManagementEntries(t *testing.T) {
	a, tt := openTestLab(t, "Unknown: a beat", 1120)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Key(ui.Ctrl, ui.KeyP)
	if !tt.HasText(tr("paletteAllCommands")) || !tt.HasText("文件 · 新建") {
		t.Fatalf("palette headings or command spacing are missing: %v", tt.Texts())
	}
	commands := a.paletteCommands()
	for _, command := range []struct{ id, name string }{
		{"script.speakers", "说话人"}, {"script.languages", "语言"},
		{"script.newSpeaker", "新建说话人"}, {"script.declareSpeakers", "补全未声明的说话人"},
	} {
		if !slices.ContainsFunc(commands, func(item paletteCommand) bool {
			return item.id == command.id && item.group == "剧本" && item.name == command.name && item.shortcut == "" && item.run != nil
		}) {
			t.Errorf("missing script command %q", command.id)
		}
		if shortcut, ok := shortcutByID(command.id); !ok || len(shortcut.Defaults) != 0 {
			t.Errorf("%q is not an unbound shortcut", command.id)
		}
	}
	if !slices.ContainsFunc(commands, func(item paletteCommand) bool {
		return item.id == "app.settings" && item.group == "设置" && item.name == "打开设置"
	}) {
		t.Fatal("opening settings has the wrong command name")
	}
	tt.Type("新建说话人")
	tt.Key(0, ui.KeyEnter)
	if !a.settingsPage.open || a.settingsPage.category != "speakers" || !a.doc.Dirty() {
		t.Fatal("new speaker command did not add a speaker and open its settings")
	}
}

func TestCommandPaletteKeyboardFocusAndActions(t *testing.T) {
	a, tt := openTestLab(t, ": 海上\n=== Section ===\n  : 风声", 1120)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	place(t, a, tt, 0, ktory.BodyField, len("海"))
	original := a.doc.Editor.Cursor
	for _, mods := range []ui.Modifiers{ui.Ctrl, ui.Ctrl | ui.Shift} {
		tt.Key(mods, ui.KeyP)
		if !a.commandPalette.open || !tt.Focused(tr("paletteTitle")) {
			t.Fatalf("palette did not focus its input for modifiers %v", mods)
		}
		tt.Key(0, ui.KeyEscape)
		if a.commandPalette.open || a.doc.Editor.Cursor != original || !tt.Focused("剧本") {
			t.Fatal("Escape should return focus and leave the manuscript cursor in place")
		}
	}
	tt.Key(ui.Ctrl, ui.KeyP)
	tt.Type("专注模式")
	tt.Key(0, ui.KeyEnter)
	if !a.focus || a.commandPalette.open || len(a.commandPalette.recent) == 0 || a.commandPalette.recent[0] != "view.focus" {
		t.Fatalf("palette did not execute and remember focus mode: %v", a.commandPalette.recent)
	}
	tt.Key(ui.Ctrl, ui.KeyP)
	if len(a.commandPalette.results) == 0 || !a.commandPalette.results[0].recent || a.commandPalette.results[0].command.id != "view.focus" {
		t.Fatal("last command did not appear first in recent results")
	}
	tt.Type("Section")
	tt.Key(0, ui.KeyEnter)
	block, _ := a.doc.Editor.CursorBlock()
	if a.commandPalette.open || block.LineIndex != 2 {
		t.Fatalf("outline command did not reach section: %+v", block)
	}
	tt.Key(ui.Ctrl, ui.KeyP)
	tt.Type("theme")
	tt.Key(0, ui.KeyEnter)
	if !a.settingsPage.open || a.settingsPage.category != "appearance" || a.settingsPage.highlighted != "Theme" {
		t.Fatalf("setting command did not reach target row: category=%q, highlight=%q", a.settingsPage.category, a.settingsPage.highlighted)
	}
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyP)
	if !a.commandPalette.open {
		t.Fatal("palette should open while settings is open")
	}
	tt.Key(0, ui.KeyEscape)
	if !a.settingsPage.open || !tt.Focused(tr("settingsSystem")) {
		t.Fatal("palette should restore focus to the settings control")
	}
}

func TestCommandPaletteRecordsOtherEntrancesAndRespectsComposition(t *testing.T) {
	a, tt := openTestLab(t, ": text", 900)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Key(ui.Ctrl, ui.KeyT)
	tt.Key(ui.Ctrl, ui.KeyP)
	p := &a.commandPalette
	if !p.open || len(p.results) == 0 || p.results[0].command.id != "view.typewriter" || !p.results[0].recent {
		t.Fatal("command issued through its shortcut should appear in recent results")
	}
	tt.Compose("bao", 3)
	tt.Key(0, ui.KeyEnter)
	if !p.open {
		t.Fatal("Enter ran a command while composing")
	}
	tt.Compose("", 0)
	tt.Key(0, ui.KeyEscape)
	if p.open {
		t.Fatal("Escape should close after composition ends")
	}
}

func TestCommandPaletteFiltersDuringPinyinComposition(t *testing.T) {
	a, tt := openTestLab(t, ": text", 900)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Key(ui.Ctrl, ui.KeyP)
	p := &a.commandPalette
	requireTheme := func() {
		t.Helper()
		if len(p.results) == 0 || p.results[0].command.id != "settings.item.Theme" {
			t.Fatalf("expected appearance theme first for %q, got %+v", p.resultQuery, p.results)
		}
	}
	tt.Compose("z t", 3)
	if !slices.ContainsFunc(p.results, func(result paletteResult) bool {
		return result.command.id == "settings.item.Theme"
	}) {
		t.Fatalf("theme missing from initials search %q", p.resultQuery)
	}
	tt.Compose("zhu'ti", 6)
	requireTheme()
	if p.query != "" {
		t.Fatalf("composition became committed text: %q", p.query)
	}
	tt.Type("主题")
	requireTheme()
	if p.query != "主题" || p.resultQuery != p.query || a.overlayComposing() {
		t.Fatalf("committed query %q, effective query %q, preedit %q", p.query, p.resultQuery, p.preedit)
	}
}

func TestSettingsAndShortcutSearchesFilterDuringComposition(t *testing.T) {
	for _, test := range []struct {
		name, preedit, commit, excluded string
		open                            func(*testing.T, *lab, *ui.Tester)
		query                           func(*lab) string
	}{
		{"settings", "zhu' ti", tr("settingsTheme"), tr("settingsGeneral"),
			func(t *testing.T, a *lab, tt *ui.Tester) {
				a.openSettingsPage("", "")
				tt.Frame()
			}, func(a *lab) string { return a.settingsPage.query }},
		{"shortcut settings", "bao' cun", tr("commandFileSave"), tr("commandFileNew"),
			func(t *testing.T, a *lab, tt *ui.Tester) {
				a.openSettingsPage("shortcuts", "")
				tt.Frame()
				if err := tt.Click(tr("settingsSearchShortcuts")); err != nil {
					t.Fatal(err)
				}
			}, func(a *lab) string { return a.settingsPage.shortcutQuery }},
	} {
		t.Run(test.name, func(t *testing.T) {
			a, tt := openTestLab(t, ": text", 1120)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			test.open(t, a, tt)
			requireFiltered := func() {
				t.Helper()
				if !tt.HasText(test.commit) || tt.HasText(test.excluded) {
					t.Fatalf("expected %q and filtered out %q, got %v", test.commit, test.excluded, tt.Texts())
				}
			}
			tt.Compose(test.preedit, len(test.preedit))
			requireFiltered()
			if test.query(a) != "" || !a.overlayComposing() {
				t.Fatalf("unexpected committed query %q during composition", test.query(a))
			}
			tt.Compose("", 0)
			if !tt.HasText(test.excluded) || a.overlayComposing() {
				t.Fatal("cancelling composition did not restore the unfiltered list")
			}
			tt.Compose(test.preedit, len(test.preedit))
			tt.Type(test.commit)
			requireFiltered()
			if test.query(a) != test.commit || a.overlayComposing() {
				t.Fatalf("unexpected committed query %q after composition", test.query(a))
			}
		})
	}
}

func TestCommandPaletteWheelPreservesSelectionAndClamps(t *testing.T) {
	a, tt := openTestLab(t, ": text", 1120)
	a.closePreview()
	client := newPreviewTestClient()
	a.previewSession = previewSession{started: true, client: client}
	t.Cleanup(a.closePreview)
	tt.Frame()
	// Make the preview navigation command available before checking the list's scroll bounds.
	deliverStage(t, tt, client, coreReply{OK: true, StopLine: new(1), Items: []coreItem{{Kind: "line", LineNumber: 1, Text: "text"}}})
	tt.Key(ui.Ctrl, ui.KeyP)
	tt.Advance(2 * motion.Layout)
	p := &a.commandPalette
	const x, y = 560, 140
	tt.Move(x, y)
	selected := p.selected
	for range 3 {
		tt.Wheel(x, y, 0, 40)
	}
	tt.Advance(motion.Control)
	if offset := p.scroll.viewport.Value; offset <= 0 || p.selected != selected {
		t.Fatalf("wheel offset = %g, selected = %d, want unchanged %d", offset, p.selected, selected)
	}
	tt.Wheel(x, y, 0, 100000)
	tt.Advance(2 * motion.ViewportLimit)
	if offset := p.scroll.viewport.Value; p.scroll.limit <= 0 || offset != p.scroll.limit || p.selected != selected {
		t.Fatalf("bottom offset = %g, limit = %g, selected = %d", offset, p.scroll.limit, p.selected)
	}
	tt.Key(0, ui.KeyDown)
	tt.Advance(2 * motion.ViewportLimit)
	top := float64(p.results[p.selected].top)
	if p.selected == selected || p.scroll.viewport.Value > top ||
		p.scroll.viewport.Value+float64(p.scroll.height) < top+float64(paletteRowHeight) {
		t.Fatalf("keyboard did not reveal the selected result at %g, offset = %g", top, p.scroll.viewport.Value)
	}
}

func TestRemovedShortcutLeavesFocusAndHelpMenu(t *testing.T) {
	a, tt := openTestLab(t, ": text", 900)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Key(ui.Ctrl, ui.KeySlash)
	if a.applicationOverlayOpen() || a.menu.open || a.files.confirm != nil || !tt.Focused("剧本") {
		t.Fatal("removed shortcut opened an overlay or changed focus")
	}
	help := settingsButtonBounds(t, tt, tr("chromeHelp"))
	tt.ClickAt(help.X+help.W/2, help.Y+help.H/2)
	if !a.menu.open || a.menu.chrome != chromeHelp {
		t.Fatal("help menu did not open")
	}
	want := []string{"app.commandPalette", "", "app.docs", "app.syntaxReference", "app.reportIssue", "", "app.about"}
	var got []string
	for _, entry := range a.menu.entries {
		got = append(got, entry.id)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("help menu commands = %v, want %v", got, want)
	}
}

func TestHelpLinksF1AndAboutPageOpenURLs(t *testing.T) {
	previousChoice := locales.InterfaceChoice()
	t.Cleanup(func() { locales.SetInterfaceChoice(previousChoice) })

	for _, tc := range []struct {
		language   string
		wantDocs   string
		wantSyntax string
	}{
		{"zh-Hans", "https://ktory.ink/01-overview/01-introduction/", "https://ktory.ink/02-syntax/01-anchor-decorator/"},
		{"zh-Hant", "https://ktory.ink/01-overview/01-introduction/", "https://ktory.ink/02-syntax/01-anchor-decorator/"},
		{"en", "https://ktory.ink/en/01-overview/01-introduction/", "https://ktory.ink/en/02-syntax/01-anchor-decorator/"},
		{"ja", "https://ktory.ink/ja/01-overview/01-introduction/", "https://ktory.ink/ja/02-syntax/01-anchor-decorator/"},
		{"fr", "https://ktory.ink/en/01-overview/01-introduction/", "https://ktory.ink/en/02-syntax/01-anchor-decorator/"},
		{"", "https://ktory.ink/en/01-overview/01-introduction/", "https://ktory.ink/en/02-syntax/01-anchor-decorator/"},
	} {
		if got := helpDocsURL(tc.language); got != tc.wantDocs {
			t.Fatalf("helpDocsURL(%q) = %q, want %q", tc.language, got, tc.wantDocs)
		}
		if got := helpSyntaxReferenceURL(tc.language); got != tc.wantSyntax {
			t.Fatalf("helpSyntaxReferenceURL(%q) = %q, want %q", tc.language, got, tc.wantSyntax)
		}
	}

	for _, language := range []string{"zh-Hans", "en", "ja"} {
		t.Run(language, func(t *testing.T) {
			locales.SetInterfaceChoice(language)
			a, tt := openTestLab(t, ": text", 1000)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})

			wantDocs := helpDocsURL(language)
			wantSyntax := helpSyntaxReferenceURL(language)

			// F1 is inactive during IME composition or modal file confirmation.
			a.client.marked = &markedText{}
			tt.Key(0, ui.KeyF1)
			if len(tt.OpenedURLs()) != 0 {
				t.Fatalf("F1 opened URL during IME composition: %v", tt.OpenedURLs())
			}
			a.client.marked = nil
			a.files.confirm = &fileConfirmation{}
			tt.Frame()
			tt.Key(0, ui.KeyF1)
			if len(tt.OpenedURLs()) != 0 {
				t.Fatalf("F1 opened URL during modal confirmation: %v", tt.OpenedURLs())
			}
			a.files.confirm = nil
			tt.Frame()

			// F1 opens localized Documentation when idle.
			tt.Key(0, ui.KeyF1)
			if got := tt.OpenedURLs(); !slices.Equal(got, []string{wantDocs}) {
				t.Fatalf("F1 opened URLs = %v, want [%s]", got, wantDocs)
			}

			// Help menu items open Documentation, Syntax Reference, and Report Issue.
			for _, label := range []string{
				tr("commandAppDocs"),
				tr("commandAppSyntaxReference"),
				tr("commandAppReportIssue"),
			} {
				help := settingsButtonBounds(t, tt, tr("chromeHelp"))
				tt.ClickAt(help.X+help.W/2, help.Y+help.H/2)
				if !a.menu.open || a.menu.chrome != chromeHelp {
					t.Fatalf("help menu did not open for %q", label)
				}
				if err := tt.Click(label); err != nil {
					t.Fatalf("click help item %q: %v", label, err)
				}
				tt.Frame()
			}

			// About page buttons open the same localized project URLs.
			a.openSettingsPage("about", "")
			tt.Frame()
			for _, label := range []string{messages().SettingsDocs(), messages().SettingsSyntaxReference(), messages().SettingsReportIssue()} {
				if err := tt.Click(label); err != nil {
					t.Fatalf("click About button %q: %v", label, err)
				}
				tt.Frame()
			}

			wantURLs := []string{
				wantDocs,
				wantDocs, wantSyntax, reportIssueURL,
				wantDocs, wantSyntax, reportIssueURL,
			}
			if got := tt.OpenedURLs(); !slices.Equal(got, wantURLs) {
				t.Fatalf("opened URLs = %v, want %v", got, wantURLs)
			}
		})
	}
}

func TestProjectPaletteOpensByPathAndRevealsFile(t *testing.T) {
	a, tt := openTestLab(t, ": standalone", 950)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	root := t.TempDir()
	for i := range 24 {
		writeOverviewFile(t, root, fmt.Sprintf("act%02d/scene.ktr", i), ": scene")
	}
	a.requestProjectPath(root)
	a.toggleProjectFiles()
	tt.Frame()
	tt.Key(ui.Ctrl, ui.KeyP)
	tt.Type("scene act23")
	p := &a.commandPalette
	if len(p.results) != 1 || p.results[0].command.name != "act23/scene.ktr" {
		t.Fatalf("expected a unique project path, got %v", p.results)
	}
	tt.Key(0, ui.KeyEnter)
	if p.open || a.relativeProjectPath(a.doc.Path) != "act23/scene.ktr" {
		t.Fatalf("palette did not open the selected scene: %q", a.doc.Path)
	}
	a.toggleProjectFiles()
	tt.Frame()
	if _, ok := tt.Find("act23/scene.ktr"); a.project.scroll.viewport.Value == 0 || !ok {
		t.Fatal("the active script is outside the visible sidebar")
	}
}

func TestPaletteEmptyAndUnavailableResults(t *testing.T) {
	a, tt := openTestLab(t, ": text", 800)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Key(ui.Ctrl, ui.KeyP)
	p := &a.commandPalette
	if slices.ContainsFunc(p.results, func(row paletteResult) bool { return row.command.disabled }) {
		t.Fatal("unavailable commands cluttered the initial list")
	}
	tt.Type("==no-such-command==")
	tt.Key(0, ui.KeyEnter)
	if !p.open || p.selected != -1 || !tt.HasText(messages().PaletteNoResults()) {
		t.Fatal("empty results must leave the palette open")
	}
	if err := tt.Click(messages().PaletteClear()); err != nil {
		t.Fatal(err)
	}
	if p.query != "" || !tt.Focused(messages().PaletteTitle()) || !tt.HasText(messages().PaletteAllCommands()) {
		t.Fatal("clearing the query did not restore the list and input focus")
	}
	tt.Type(messages().CommandEditRedo())
	if !slices.ContainsFunc(p.results, func(r paletteResult) bool { return r.command.id == "edit.redo" && r.command.disabled }) {
		t.Fatal("explicit search should still find an unavailable command")
	}
}
