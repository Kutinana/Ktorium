package main

import (
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	ktory "ktorium"
	"ktorium/internal/stage"
)

func writeOverviewFile(t *testing.T, dir, file, value string) string {
	t.Helper()
	path := filepath.Join(dir, file)
	if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(value), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func readOverviewFile(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func waitAssetScan(t *testing.T, a *lab, tt *ui.Tester) {
	t.Helper()
	tt.Frame()
	for deadline := time.Now().Add(5 * time.Second); a.assetBrowser.scan != nil; tt.Frame() {
		if time.Now().After(deadline) {
			t.Fatalf("asset scan timed out: %v", tt.Texts())
		}
		time.Sleep(time.Millisecond)
	}
	tt.Frame()
}

func clickOverview(t *testing.T, tt *ui.Tester, label string) {
	t.Helper()
	if err := tt.Click(label); err != nil {
		t.Fatalf("%s: %v; text = %v", label, err, tt.Texts())
	}
}

func TestAssetDiscoveryUsesStageResolutionAndProblemData(t *testing.T) {
	const source = "@speaker p: zh=磷光\n  .portrait(face)\n#.bg(sea)\n#.bg(sea.png)\np: 字 .portrait(missing)\n#.playBgm(theme)\n#.playSe(theme)\n#.bg(missing)\n#.bg(missing)\n"
	a, _ := openTestLab(t, source, 1000)
	base := filepath.Dir(a.doc.Path)
	for _, file := range []string{"backgrounds/sea.png", "portraits/face.jpg", "audio/shared.wav", "bgm/theme.ogg", "se/theme.ogg", "audio/skipped.txt"} {
		writeOverviewFile(t, base, file, "")
	}
	refs := collectScriptReferences(a.doc.Editor, base, a.stageConfig)
	assets := scanScriptAssets(base, a.stageConfig, refs)
	if bg := assets["background"]; len(bg) != 1 || bg[0].id != "sea" || !slices.Equal(bg[0].lines, []int{2, 3}) {
		t.Fatalf("backgrounds = %+v", bg)
	}
	if portraits := assets["portrait"]; len(portraits) != 1 || !slices.Equal(portraits[0].lines, []int{1}) {
		t.Fatalf("portraits = %+v", portraits)
	}
	sounds := assets["audio"]
	if len(sounds) != 3 || !sounds[0].music || !sounds[0].sound || !sounds[1].music || sounds[1].sound ||
		sounds[1].id != sounds[2].id || sounds[1].folder == sounds[2].folder || sounds[2].music || !sounds[2].sound {
		t.Fatalf("audio union = %+v", sounds)
	}
	if !slices.Equal(sounds[1].lines, []int{5}) || !slices.Equal(sounds[2].lines, []int{6}) {
		t.Fatalf("usage should follow the resolved file: %+v", sounds)
	}
	problems := scanScriptProblems(a.doc.Editor, a.doc.Path, a.stageConfig)
	for _, ref := range refs.assets {
		if ref.file.path != "" {
			continue
		}
		if !slices.ContainsFunc(problems, func(problem scriptProblem) bool {
			return problem.stageCategory == "missing" && problem.stageDetail == ref.detail && problem.line == ref.lines[0]
		}) {
			t.Fatalf("no matching problem for %+v in %+v", ref, problems)
		}
	}
}

func TestAssetPageInsertionSearchAndReferenceCycle(t *testing.T) {
	const source = "@speaker p: zh=磷光\n=== Sea ===\n  p: 前十二个字需要截掉才能看到提示\n    @en: Translation\n  p: Other\n"
	a, tt := openTestLab(t, source, 1050)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	base := filepath.Dir(a.doc.Path)
	for _, name := range []string{"backgrounds/sea.png", "backgrounds/灯塔.png", "portraits/face.png", "bgm/theme.ogg", "se/theme.ogg"} {
		writeOverviewFile(t, base, name, "")
	}
	place(t, a, tt, 2, ktory.BodyField, 0)
	a.openSettingsPage("assets", "")
	waitAssetScan(t, a, tt)
	clickOverview(t, tt, "sea")
	want := strings.Replace(source, "  p: Other", "  #.bg(sea)\n  p: Other", 1)
	requireSource(t, a, want)
	if !a.settingsPage.open || a.doc.Editor.Cursor.Block != a.doc.Editor.SourceLineID(4) {
		t.Fatalf("insert did not keep the card and reveal the new line: cursor %+v", a.doc.Editor.Cursor)
	}
	clickOverview(t, tt, tr("assetsAudio"))
	if !tt.HasText("bgm") || !tt.HasText("se") || !tt.HasText(tr("assetsMusic")) || !tt.HasText(tr("assetsSound")) {
		t.Fatalf("same-name sounds lost their sources: %v", tt.Texts())
	}
	clickOverview(t, tt, tr("assetsInsert"))
	want = strings.Replace(want, "  p: Other", "  #.playBgm(theme)\n  p: Other", 1)
	requireSource(t, a, want)
	place(t, a, tt, 2, ktory.BodyField, 0)
	clickOverview(t, tt, tr("assetsPortrait"))
	if got := a.assetDialogueHint(); !strings.HasPrefix(got, "当前台词：磷光“") || !strings.HasSuffix(got, "…”") {
		t.Fatalf("dialogue preview = %q", got)
	}
	clickOverview(t, tt, "face")
	want = strings.Replace(want, "\n    @en:", " .portrait(face)\n    @en:", 1)
	requireSource(t, a, want)
	if !a.doc.Editor.Undo() || a.doc.Editor.Text == want {
		t.Fatal("dialogue portrait must be a single manuscript undo")
	}
	tt.Frame()
	waitAssetScan(t, a, tt)
	clickOverview(t, tt, tr("assetsBackground"))
	clickOverview(t, tt, tr("assetsAll"))
	clickOverview(t, tt, tr("assetsUsed"))
	if tt.HasText("灯塔") || !tt.HasText("sea") {
		t.Fatalf("used filter = %v", tt.Texts())
	}
	clickOverview(t, tt, counted("overviewUsed", 1))
	if !a.settingsPage.open || !strings.Contains(a.files.toast.Text, "第 1 / 1 处") {
		t.Fatalf("jump closed the card or lost progress: %+v", a.files.toast)
	}
	clickOverview(t, tt, tr("assetsUsed"))
	clickOverview(t, tt, tr("assetsAll"))
	clickOverview(t, tt, tr("assetsSearch"))
	tt.Type("dt")
	if !tt.HasText("灯塔") || tt.HasText("sea") {
		t.Fatalf("phonetic search = %v", tt.Texts())
	}
}

func TestAssetPageFolderRefreshAndKeyboard(t *testing.T) {
	a, tt := openTestLab(t, ": text", 1050)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	scriptMenu := a.chromeButtonRect(chromeScript)
	tt.ClickAt(scriptMenu.X+scriptMenu.W/2, scriptMenu.Y+scriptMenu.H/2)
	clickOverview(t, tt, messages().CommandScriptAssets())
	manage := tr("assetsManageFolders")
	navigation := a.settingsPage.navigation
	clickOverview(t, tt, manage)
	if !a.settingsPage.assetManaging || a.settingsPage.child != 0 || a.settingsPage.navigation != navigation ||
		!tt.HasText(tr("assetsSearch")) || tt.HasText(tr("assetsAdd")) || tt.HasText(messages().SettingsRestoreDefault()) {
		t.Fatal("management should keep search and switch from import to selection in place")
	}
	clickOverview(t, tt, tr("assetsFolders"))
	base := filepath.Dir(a.doc.Path)
	folderAction := func(key, folder string) string { return messages().AssetsFolderAction(tr(key), folder) }
	clickOverview(t, tt, folderAction("assetsCreateFolder", "backgrounds"))
	if info, err := os.Stat(filepath.Join(base, "backgrounds")); err != nil || !info.IsDir() {
		t.Fatalf("folder not created: %v", err)
	}
	alternate := "art, alternate"
	asset := writeOverviewFile(t, base, filepath.Join(alternate, "harbor.png"), "")
	dialogs := &testFileDialogs{openPath: filepath.Dir(asset)}
	a.files.dialogs = dialogs
	for range 2 {
		clickOverview(t, tt, tr("assetsAddFolder"))
	}
	waitAssetScan(t, a, tt)
	if len(dialogs.openCalls) != 2 || !dialogs.openCalls[0].Directory || !dialogs.openCalls[0].CreateDirectories ||
		dialogs.openCalls[0].DefaultPath != base || !slices.Equal(a.stageConfig.Folders["background"], []string{"backgrounds", alternate}) {
		t.Fatalf("folder picker or search order: %+v, %v", dialogs.openCalls, a.stageConfig.Folders)
	}
	if len(a.assetBrowser.pages["background"]) != 1 || a.assetBrowser.pages["background"][0].file.path != asset {
		t.Fatalf("folder addition did not refresh the asset browser: %+v", a.assetBrowser.pages)
	}
	clickOverview(t, tt, folderAction("assetsOpenFolder", alternate))
	lastFolder, lastFound := tt.Find(folderAction("assetsRemoveFolder", alternate))
	add, addFound := tt.Find(tr("assetsAddFolder"))
	if !lastFound || !addFound || add.Y < lastFolder.Y+lastFolder.H {
		t.Fatal("add action should be the last row in the folder list")
	}
	clickOverview(t, tt, folderAction("assetsRemoveFolder", alternate))
	waitAssetScan(t, a, tt)
	if _, err := os.Stat(asset); err != nil || len(a.assetBrowser.pages["background"]) != 0 {
		t.Fatalf("removing a search entry should keep its files and refresh the browser: %v, %+v", err, a.assetBrowser.pages)
	}
	clickOverview(t, tt, tr("assetsAudio"))
	if tt.HasText(tr("assetsMusic")) || tt.HasText(tr("assetsSound")) ||
		!slices.Equal(assetFolders(a.stageConfig, "audio"), []string{"audio", "bgm", "se", "ambience", "voice"}) {
		t.Fatal("audio management should show one deduplicated list")
	}
	dialogs.openPath = filepath.Join(base, alternate)
	clickOverview(t, tt, tr("assetsAddFolder"))
	clickOverview(t, tt, folderAction("assetsRemoveFolder", "audio"))
	if !slices.Equal(a.stageConfig.Folders["sound"], []string{"se", alternate}) ||
		!slices.Equal(a.stageConfig.Folders["music"], []string{"bgm", alternate}) {
		t.Fatalf("adding or removing a folder did not update both audio search paths: %+v", a.stageConfig.Folders)
	}
	clickOverview(t, tt, manage)
	if a.settingsPage.assetManaging || !tt.HasText(tr("assetsSearch")) || tt.HasText(tr("assetsAddFolder")) {
		t.Fatal("switching off management should restore the assets browser")
	}
	clickOverview(t, tt, tr("assetsBackground"))
	for i := range 12 {
		path := filepath.Join(base, "backgrounds", fmt.Sprintf("image-%02d.png", i))
		f, err := os.Create(path)
		if err != nil {
			t.Fatal(err)
		}
		if err := png.Encode(f, image.NewRGBA(image.Rect(0, 0, 8, 8))); err != nil {
			t.Fatal(err)
		}
		f.Close()
	}
	tt.Advance(stagePoll)
	waitAssetScan(t, a, tt)
	if !tt.HasText("image-00") {
		t.Fatalf("external files not noticed: %v", tt.Texts())
	}
	clickOverview(t, tt, tr("assetsSearch"))
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyRight)
	tt.Key(0, ui.KeyEnter)
	requireSource(t, a, ": text\n#.bg(image-01)")
	clickOverview(t, tt, tr("assetsAudio"))
	sound := scriptAsset{file: stageFile{path: "preview.wav"}, kind: "audio", sound: true}
	// A pending stream is enough to check ownership across page changes.
	a.assetBrowser.previewFile = sound.file
	job := &stageStreamJob{ready: make(chan stageStream), cancel: make(chan struct{})}
	a.assetBrowser.audioOpen = job
	clickOverview(t, tt, tr("assetsBackground"))
	if a.assetBrowser.audioOpen != job {
		t.Fatal("changing the category stopped the preview")
	}
	a.backSettingsPage()
	tt.Frame()
	select {
	case <-job.cancel:
	default:
		t.Fatal("leaving the page kept the preview")
	}
}

func TestStatisticsSectionsSpeakersAndStatusEntry(t *testing.T) {
	const source = "@defaultLang: zh\n@speaker p: zh=磷光 | en=Light\n: root // ignore\n=== Sea ===\n  p: 你好 .shake(1) // ignore\n    @en: hi\n  Light: abc\n  Visitor: 字\n  * [@en: \"No\"][@zh: \"可以\"]\n"
	a, tt := openTestLab(t, source, 1050)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	stats := a.doc.Editor.Statistics()
	if stats.Words != 12 || stats.Dialogue != 3 || stats.Narration != 1 || stats.Options != 1 ||
		len(stats.Sections) != 1 || stats.Sections[0].Words != 8 || len(stats.Speakers) != 2 ||
		stats.Speakers[0].Name != "磷光" || stats.Speakers[0].Words != 5 || stats.Speakers[1].Name != "Visitor" {
		t.Fatalf("stats = %+v", stats)
	}
	clickOverview(t, tt, messages().StatusWordCount(12))
	if !tt.HasText("83.3%") || !tt.HasText("16.7%") {
		t.Fatalf("expected word shares for dialogue only: %v", tt.Texts())
	}
	if a.settingsPage.category != "statistics" || slices.Contains(tt.Texts(), tr("statsUndeclared")) {
		t.Fatalf("status did not open statistics: %v", tt.Texts())
	}
	a.diagnostics.undeclaredSpeakerLines = map[int]struct{}{7: {}}
	tt.Frame()
	if !slices.Contains(tt.Texts(), tr("statsUndeclared")) {
		t.Fatal("statistics did not show the Core diagnosis for Visitor")
	}
	for _, i := range []int{4, 6, 4} {
		clickOverview(t, tt, "磷光")
		if !a.settingsPage.open || a.doc.Editor.Cursor.Block != a.doc.Editor.SourceLineID(i) {
			t.Fatalf("speaker jump did not cycle to line %d", i)
		}
	}
	clickOverview(t, tt, "Sea")
	if a.settingsPage.open || a.doc.Editor.Cursor.Block != a.doc.Editor.SourceLineID(3) {
		t.Fatal("section jump did not return to the section")
	}
}

func TestTagCatalogDefaultsAndOrderedExternalWrite(t *testing.T) {
	base := t.TempDir()
	path := filepath.Join(base, tagCatalogName)
	var s tagCatalogState
	s.refresh(path)
	if err := s.create(); err != nil {
		t.Fatal(err)
	}
	file := readTagCatalog(path)
	if file.catalog == nil || len(file.catalog.tags) != len((stage.Catalog{}).Tags()) {
		t.Fatalf("default Stage Standard v1 catalog: %+v", file)
	}
	if bg, _ := file.catalog.stageCatalog().Lookup("bg"); len(bg.Params) != 4 || bg.Params[0].Resource != "background" {
		t.Fatalf("missing standard background metadata: %+v", bg)
	}
	const custom = "{\r\n\t\"kept\": 3,\r\n\t\"tags\": {\r\n\t\t\"z\": {\"extra\": \"retained\"},\r\n\t\t\"bg\": {}\r\n\t}\r\n}\r\n"
	writeOverviewFile(t, base, tagCatalogName, custom)
	s.refresh(path)
	writeOverviewFile(t, base, tagCatalogName, strings.Replace(custom, "\"kept\": 3", "\"kept\": 9", 1))
	if err := s.apply(func(c *tagCatalog) error {
		c.tags.set("new", tagObject{})
		return nil
	}, "", "new"); err != nil {
		t.Fatal(err)
	}
	got := readOverviewFile(t, path)
	if !strings.Contains(got, "\r\n\t\"kept\": 9") || !strings.Contains(got, "\"extra\": \"retained\"") ||
		strings.Index(got, "\"z\"") > strings.Index(got, "\"bg\"") || strings.Index(got, "\"bg\"") > strings.Index(got, "\"new\"") {
		t.Fatalf("external fields, order or formatting lost: %q", got)
	}
	if _, changed, err := s.history(false); !changed || err != nil || strings.Contains(readOverviewFile(t, path), "\"new\"") {
		t.Fatalf("undo did not remove the last edit: %v", err)
	}
	if _, changed, err := s.history(true); !changed || err != nil || !strings.Contains(readOverviewFile(t, path), "\"new\"") {
		t.Fatalf("redo did not restore the last edit: %v", err)
	}
}

func TestTagPageFocusCommitHistoryAndRenameConfirmation(t *testing.T) {
	const source = "#.bg(sea)\n#.bg(shore)\n: word"
	a, tt := openTestLab(t, source, 1050)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	base := filepath.Dir(a.doc.Path)
	path := writeOverviewFile(t, base, tagCatalogName, `{"tags":{"bg":{"params":[{"name":"id","type":"string","required":true,"positional":true,"unknown":6},{"name":"seconds","type":"number"}]},"other":{}}}`)
	a.openSettingsPage("tags", "")
	tt.Frame()
	clickOverview(t, tt, "bg")
	if a.settingsPage.width.Value != 520 || !tt.HasText("#.bg(id, seconds=1)") {
		t.Fatalf("detail width or example incorrect: %v", tt.Texts())
	}
	clickOverview(t, tt, tr("tagsParameterName"))
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("picture")
	if strings.Contains(readOverviewFile(t, path), "picture") || !tt.HasText("#.bg(picture, seconds=1)") {
		t.Fatalf("text should update the example before it writes: %v", tt.Texts())
	}
	tt.Key(0, ui.KeyTab)
	if disk := readOverviewFile(t, path); !strings.Contains(disk, "\"picture\"") || !strings.Contains(disk, "\"unknown\": 6") {
		t.Fatalf("blur did not save or metadata lost: %s", disk)
	}
	tt.Key(ui.Ctrl, ui.KeyZ)
	if disk := readOverviewFile(t, path); !strings.Contains(disk, "\"id\"") || strings.Contains(disk, "picture") {
		t.Fatalf("Ctrl+Z did not use the catalog's history: %s", disk)
	}
	tt.Key(ui.Ctrl, ui.KeyY)
	if !strings.Contains(readOverviewFile(t, path), "picture") {
		t.Fatal("Ctrl+Y did not redo the edit")
	}
	requireSource(t, a, source)
	clickOverview(t, tt, tr("tagsName"))
	tt.Key(ui.Cmd, ui.KeyA)
	tt.Type("background")
	tt.Key(0, ui.KeyEnter)
	if a.files.confirm == nil || !strings.Contains(a.files.confirm.Detail, "2") || !strings.Contains(readOverviewFile(t, path), "\"bg\"") {
		t.Fatal("rename of a used tag must confirm before writing")
	}
	tt.Key(0, ui.KeyEnter)
	if disk := readOverviewFile(t, path); !strings.Contains(disk, "\"background\"") || strings.Contains(disk, "\"bg\"") {
		t.Fatalf("rename did not update only the catalog: %s", disk)
	}
	requireSource(t, a, source)
}

func TestTagPageInvalidExternalFileAndEnableCheck(t *testing.T) {
	const source = "@tagCheck: off // keep\n#.bg(2)\n: text"
	a, tt := openTestLab(t, source, 1050)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	base := filepath.Dir(a.doc.Path)
	path := writeOverviewFile(t, base, tagCatalogName, "{\n  \"tags\": !\n}")
	a.openSettingsPage("tags", "")
	tt.Frame()
	if a.tagCatalog.file.line != 2 || !tt.HasText(tr("assetsReveal")) || tt.HasText(tr("tagsCreate")) {
		t.Fatalf("invalid catalog was not read-only: %v", tt.Texts())
	}
	writeOverviewFile(t, base, tagCatalogName, string(defaultTagCatalog().encode()))
	tt.Advance(stagePoll)
	if !tt.HasText(tr("tagsEnableCheck")) {
		t.Fatalf("external repair not noticed: %v", tt.Texts())
	}
	clickOverview(t, tt, tr("tagsEnableCheck"))
	requireSource(t, a, strings.Replace(source, ": off", ": on", 1))
	if !slices.ContainsFunc(a.problems.visible, func(problem scriptProblem) bool { return problem.stageCategory == "invalid" }) {
		t.Fatalf("problems did not refresh immediately: %+v", a.problems.scan)
	}
	if !a.doc.Editor.Undo() {
		t.Fatal("tag check did not go into the manuscript undo history")
	}
	requireSource(t, a, source)
	if readOverviewFile(t, path) != string(defaultTagCatalog().encode()) {
		t.Fatal("enabling the checks changed the catalog file")
	}
}

func TestOverviewEmptyStatesInBothThemes(t *testing.T) {
	a, tt := openTestLab(t, "", 1050)
	a.doc.Path = ""
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	for _, theme := range []mygo.ThemeSource{mygo.ThemeLight, mygo.ThemeDark} {
		a.appearance = theme
		for _, page := range []struct{ category, label string }{
			{"assets", "assetsNeedsSave"}, {"statistics", "statsNoDialogue"}, {"tags", "tagsNeedsSave"},
		} {
			a.openSettingsPage(page.category, "")
			tt.Frame()
			if !tt.HasText(tr(page.label)) {
				t.Fatalf("%s empty state missing: %v", page.category, tt.Texts())
			}
		}
	}
}

func TestAssetPortraitReplacementAndDefaultMenu(t *testing.T) {
	const source = "@speaker p: zh=磷光\n  .portrait(old, right, 2)\np: Hello .portrait(id='old', side=right, scale=88) // keep\n: Narration"
	a, tt := openTestLab(t, source, 1050)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	writeOverviewFile(t, filepath.Dir(a.doc.Path), "portraits/face.png", "")
	place(t, a, tt, 2, ktory.BodyField, 0)
	a.openSettingsPage("assets", "")
	waitAssetScan(t, a, tt)
	clickOverview(t, tt, tr("assetsPortrait"))
	clickOverview(t, tt, "face")
	requireSource(t, a, strings.Replace(source, "id='old'", "id='face'", 1))
	if !a.doc.Editor.Undo() || a.doc.Editor.Text != source {
		t.Fatal("replacement was not a single manuscript undo")
	}
	place(t, a, tt, 3, ktory.BodyField, 0)
	if a.assetDialogueHint() != tr("assetsNoCurrentDialogue") {
		t.Fatal("portrait page did not identify narration")
	}
	clickOverview(t, tt, "face")
	if !a.menu.open {
		t.Fatal("portrait click outside dialogue must open its menu")
	}
	clickOverview(t, tt, tr("assetsSetDefault"))
	clickOverview(t, tt, "磷光")
	requireSource(t, a, strings.Replace(source, ".portrait(old, right, 2)", ".portrait(face, right, 2)", 1))
	if !a.settingsPage.open || !a.doc.Editor.Undo() || a.doc.Editor.Text != source {
		t.Fatal("default portrait edit must keep the card and share manuscript undo")
	}
}

func TestAssetInsertionUsesOriginalBeatAndEOL(t *testing.T) {
	const source = "@defaultLang: zh\r\n=== Test ===\r\n\tp: Hello\r\n\r\n\t  @en: Translation\r\n\tp: Elsewhere"
	for _, tc := range []struct{ kind, name string }{{"background", "bg"}, {"music", "playBgm"}, {"sound", "playSe"}} {
		t.Run(tc.kind, func(t *testing.T) {
			a, tt := openTestLab(t, source, 1050)
			place(t, a, tt, 2, ktory.BodyField, 0)
			a.insertAsset(scriptAsset{id: "True"}, tc.kind)
			cmd := "#." + tc.name + "(\"True\")"
			requireSource(t, a, strings.Replace(source, "\tp: Elsewhere", "\t"+cmd+"\r\n\tp: Elsewhere", 1))
			if !a.doc.Editor.Undo() || a.doc.Editor.Text != source {
				t.Fatal("insertion must be a single manuscript edit")
			}
			a.setMode(ktory.ScriptMode)
			place(t, a, tt, 1, ktory.RawField, 0)
			a.insertAsset(scriptAsset{id: "sea"}, tc.kind)
			requireSource(t, a, source+"\r\n#."+tc.name+"(sea)")
		})
	}
}

func TestAssetHoverPreviewAndVirtualRows(t *testing.T) {
	a, tt := openTestLab(t, ": text", 1050)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.SetScale(1.6)
	tt.SetZoom(1.25)
	base := filepath.Dir(a.doc.Path)
	for i := range 40 {
		writeOverviewFile(t, base, fmt.Sprintf("backgrounds/item%02d.png", i), "")
	}
	a.openSettingsPage("assets", "")
	waitAssetScan(t, a, tt)
	bounds, ok := tt.Find("item00")
	if !ok || tt.HasText("item39") || len(a.assetBrowser.cache.cache) >= 40 {
		t.Fatalf("assets were not restricted to the viewport: %v", tt.Texts())
	}
	tt.Move(bounds.X+bounds.W/2, bounds.Y+bounds.H/2)
	tt.Advance(tooltipDelay - time.Millisecond)
	if a.assetBrowser.hoverSince.IsZero() || a.assetBrowser.hoverAnchor.W == 0 {
		t.Fatal("hovered tile did not start its preview timer")
	}
	hasPreviewSize := func(key stageAssetKey) bool {
		return key.width == 460 && key.height == 259
	}
	for key := range a.assetBrowser.cache.cache {
		if hasPreviewSize(key) {
			t.Fatal("hover preview started before the delay")
		}
	}
	tt.Advance(time.Millisecond)
	if !slices.ContainsFunc(slices.Collect(maps.Keys(a.assetBrowser.cache.cache)), hasPreviewSize) {
		t.Fatal("hover preview did not request a thumbnail at its device-pixel size")
	}
	tt.Move(5, 5)
	if !a.assetBrowser.hoverSince.IsZero() {
		t.Fatal("hover preview did not clear on exit")
	}
}

func TestAssetThumbnailAveragesFineDetails(t *testing.T) {
	src := image.NewGray(image.Rect(0, 0, 32, 16))
	crop := image.Rect(8, 0, 24, 16)
	for y := crop.Min.Y; y < crop.Max.Y; y++ {
		for x := crop.Min.X; x < crop.Max.X; x++ {
			if x%8 == 0 {
				src.SetGray(x, y, color.Gray{Y: 255})
			}
		}
	}
	got := scaleStageThumbnail(context.Background(), src, crop, 2, 2)
	if got.Bounds() != image.Rect(0, 0, 2, 2) {
		t.Fatalf("thumbnail dimensions = %v", got.Bounds())
	}
	for y := range 2 {
		for x := range 2 {
			pixel := color.GrayModel.Convert(got.At(x, y)).(color.Gray)
			if pixel.Y < 31 || pixel.Y > 32 {
				t.Fatalf("thumbnail pixel (%d,%d) = %d, want the average of all eight source columns", x, y, pixel.Y)
			}
		}
	}
}

func TestStatisticsRefreshWaitsForIdle(t *testing.T) {
	a, tt := openTestLab(t, ": Test", 1050)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.openSettingsPage("statistics", "")
	tt.Frame()
	e := a.doc.Editor
	e.ApplyScriptSettingsEdits(ktory.ScriptSettingsEdit{Start: 2, End: 6, Text: strings.Repeat("x", 1234)})
	tt.Frame()
	tt.Advance(problemEditDelay - time.Millisecond)
	if a.statistics.value.Words != 4 {
		t.Fatal("statistics rebuilt while edits were still recent")
	}
	tt.Advance(time.Millisecond)
	if a.statistics.value.Words != 1234 || !tt.HasText("1,234 字") {
		t.Fatal("statistics did not refresh or format the total")
	}
}

func TestTagParametersWriteThroughAndUpdateProblems(t *testing.T) {
	const source = "#.bg(sea, 2)\n: text"
	a, tt := openTestLab(t, source, 1050)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	base := filepath.Dir(a.doc.Path)
	path := writeOverviewFile(t, base, tagCatalogName, "{\n    \"other\": true,\n    \"tags\": {\n        \"bg\": {\n            \"params\": [{\"name\":\"id\",\"type\":\"string\",\"positional\":true},{\"name\":\"seconds\",\"type\":\"number\",\"positional\":true,\"keep\":42}]\n        }\n    }\n}")
	a.openSettingsPage("tags", "")
	tt.Frame()
	clickOverview(t, tt, "bg")
	clickOverview(t, tt, tr("tagsAddParameter"))
	_, params := readTagCatalog(path).catalog.declaration("bg")
	if len(params) != 3 || tagString(params[2], "name") != "param" || !tagBool(params[2], "positional") {
		t.Fatalf("new parameter defaults = %+v", params)
	}
	a.editTagParameter("bg", "seconds", 1, func(params []tagObject, at int) ([]tagObject, error) {
		params[at].set("type", "boolean")
		return params, nil
	})
	tt.Frame()
	if !slices.ContainsFunc(a.problems.scan, func(p scriptProblem) bool { return p.stageCategory == "invalid" }) {
		t.Fatalf("editing a type did not refresh tag diagnostics: %+v", a.problems.scan)
	}
	clickOverview(t, tt, tr("tagsMoveDown"))
	_, params = readTagCatalog(path).catalog.declaration("bg")
	if tagString(params[0], "name") != "seconds" || string(params[0].value("keep")) != "42" ||
		!strings.Contains(readOverviewFile(t, path), "\n    \"other\"") {
		t.Fatalf("reorder did not retain formatting and unknown fields: %s", readOverviewFile(t, path))
	}
	clickOverview(t, tt, tr("tagsDeleteParameter"))
	_, params = readTagCatalog(path).catalog.declaration("bg")
	if len(params) != 2 || tagString(params[0], "name") != "id" {
		t.Fatalf("parameter not removed: %+v", params)
	}
	// The longer parameter form can put the destructive action below the fold.
	a.settingsPage.scroll.viewport.Snap(a.settingsPage.scroll.limit)
	tt.Frame()
	clickOverview(t, tt, tr("tagsDelete"))
	tt.Key(0, ui.KeyEnter)
	if readTagCatalog(path).catalog.tags.index("bg") != -1 || a.settingsPage.child != 0 {
		t.Fatalf("confirmed delete did not remove the tag and return to the list: %s", readOverviewFile(t, path))
	}
	requireSource(t, a, source)
}

func TestTagCreationUndoAndReadOnlyConflict(t *testing.T) {
	a, tt := openTestLab(t, ": text", 1050)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.openSettingsPage("tags", "")
	tt.Frame()
	base := filepath.Dir(a.doc.Path)
	clickOverview(t, tt, tr("tagsCreateCatalog"))
	path := filepath.Join(base, tagCatalogName)
	if readTagCatalog(path).catalog == nil {
		t.Fatal("new catalog not readable")
	}
	clickOverview(t, tt, tr("tagsUndo"))
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("undo did not remove the newly created file: %v", err)
	}
	tt.Key(ui.Ctrl, ui.KeyY)
	if readTagCatalog(path).catalog == nil {
		t.Fatal("redo did not recreate the file")
	}
	const invalid = "{\n  bad\n}"
	writeOverviewFile(t, base, tagCatalogName, invalid)
	a.createTag("private_draft")
	tt.Frame()
	if a.tagCatalog.draft.tags.index("private_draft") < 0 || !strings.Contains(a.files.toast.Text, "未能保存标签清单") ||
		readOverviewFile(t, path) != invalid {
		t.Fatal("failed write did not retain the draft and preserve the external file")
	}
	writeOverviewFile(t, base, tagCatalogName, `{"tags":{"fromElsewhere":{}}}`)
	tt.Advance(stagePoll)
	clickOverview(t, tt, tr("tagsRetry"))
	if c := readTagCatalog(path).catalog; c.tags.index("private_draft") < 0 || c.tags.index("fromElsewhere") < 0 {
		t.Fatal("retry did not apply the draft to the latest file")
	}
}

func TestAssetAudioMenuAndTranslationInsertion(t *testing.T) {
	const source = "@defaultLang: zh\n: 原文\n  @en: Translation\n: Another beat"
	a, tt := openTestLab(t, source, 1050)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	writeOverviewFile(t, filepath.Dir(a.doc.Path), "se/ocean.ogg", "")
	a.doc.Editor.SetTranslationLanguages("zh", "en")
	a.setMode(ktory.TranslationMode)
	place(t, a, tt, 1, ktory.TranslationField, 0)
	a.openSettingsPage("assets", "")
	waitAssetScan(t, a, tt)
	clickOverview(t, tt, tr("assetsAudio"))
	bounds, ok := tt.Find("ocean")
	if !ok {
		t.Fatal("sound is missing from its category")
	}
	tt.Move(bounds.X+bounds.W/2, bounds.Y+bounds.H/2)
	clickOverview(t, tt, "…")
	if _, ok := tt.Find(tr("assetsInsertMusic")); ok {
		t.Fatal("sound-only file offers a music insertion")
	}
	clickOverview(t, tt, tr("assetsInsertSound"))
	requireSource(t, a, strings.Replace(source, ": Another beat", "#.playSe(ocean)\n: Another beat", 1))
	if !a.settingsPage.open || a.doc.Editor.Mode != ktory.Performance ||
		a.doc.Editor.Cursor.Block != a.doc.Editor.SourceLineID(3) || len(a.files.toast.Actions) != 1 {
		t.Fatal("insertion must reveal the original line and offer to restore the previous view")
	}
}

func TestAssetAudioMenuOffersOnlyTypesThatResolveToTheSelectedFile(t *testing.T) {
	for _, tc := range []struct {
		path         string
		music, sound bool
	}{
		{path: "bgm/theme.ogg", music: true},
		{path: "se/theme.ogg", sound: true},
		{path: "audio/theme.wav", music: true, sound: true},
	} {
		t.Run(tc.path, func(t *testing.T) {
			a, tt := openTestLab(t, ": text", 1050)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			base := filepath.Dir(a.doc.Path)
			path := writeOverviewFile(t, base, tc.path, "")
			if tc.path == "bgm/theme.ogg" {
				writeOverviewFile(t, base, "se/theme.ogg", "")
			}
			if tc.path == "audio/theme.wav" {
				writeOverviewFile(t, base, "audio/theme.ogg", "")
			}
			a.openSettingsPage("assets", "")
			waitAssetScan(t, a, tt)
			clickOverview(t, tt, tr("assetsAudio"))
			for _, row := range a.settingsPage.assetRows {
				if row.file.file.path != path {
					continue
				}
				target := row.file.id
				if tc.path == "bgm/theme.ogg" {
					target = row.file.folder // Its sound counterpart has the same ID.
				}
				box, ok := tt.Find(target)
				if !ok {
					t.Fatalf("audio row label %q is missing", target)
				}
				tt.Move(box.X+box.W/2, box.Y+box.H/2)
				clickOverview(t, tt, "…")
				for _, option := range []struct {
					kind, id, label string
					want            bool
				}{
					{"music", row.file.musicID, tr("assetsInsertMusic"), tc.music},
					{"sound", row.file.soundID, tr("assetsInsertSound"), tc.sound},
				} {
					if _, shown := tt.Find(option.label); shown != option.want {
						t.Fatalf("%s insertion shown=%v, want %v", option.kind, shown, option.want)
					}
					if option.want && locateStageResource(base, a.stageConfig, stageResource{option.kind, option.id}).file.path != path {
						t.Fatalf("%s insertion ID %q resolves to another file", option.kind, option.id)
					}
				}
				return
			}
			t.Fatal("file is missing from the asset browser")
		})
	}
}

func TestTagListSearchNewFocusAndUsageCycle(t *testing.T) {
	a, tt := openTestLab(t, "#.bg(sea)\n: text\n#.bg(cliff)", 1050)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	base := filepath.Dir(a.doc.Path)
	writeOverviewFile(t, base, tagCatalogName, `{"tags":{}}`)
	a.openSettingsPage("tags", "")
	tt.Frame()
	if !tt.HasText(tr("tagsEmpty")) {
		t.Fatal("empty catalog did not offer to create a tag")
	}
	clickOverview(t, tt, tr("tagsCreate"))
	if a.settingsPage.tags.name != "tag" || !tt.Focused(tr("tagsName")) {
		t.Fatal("new tag did not focus the name")
	}
	a.backSettingsPage()
	tt.Frame()
	clickOverview(t, tt, tr("tagsSearch"))
	tt.Type("bg")
	clickOverview(t, tt, speakerMessage("tagsCreateNamed", map[string]any{"name": "bg"}))
	if a.settingsPage.tags.name != "bg" || !tt.Focused(tr("tagsName")) {
		t.Fatal("creating the search term did not focus the name")
	}
	for i, line := range []int{0, 2, 0} {
		clickOverview(t, tt, assetUseLabel(2))
		if !a.settingsPage.open || a.doc.Editor.Cursor.Block != a.doc.Editor.SourceLineID(line) ||
			!strings.Contains(a.files.toast.Text, fmt.Sprintf("第 %d / 2 处", 1+i%2)) {
			t.Fatalf("reference jump did not cycle to line %d", line+1)
		}
	}
}
