package main

import (
	"archive/zip"
	"fmt"
	"io"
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

func waitTransfer(t *testing.T, a *lab, tt *ui.Tester) {
	t.Helper()
	tt.Frame()
	for deadline := time.Now().Add(5 * time.Second); a.files.transfer.pending != nil; tt.Frame() {
		if time.Now().After(deadline) {
			t.Fatal("transfer timed out", tt.Texts())
		}
		time.Sleep(time.Millisecond)
	}
	tt.Frame()
}

func TestTransferMenus(t *testing.T) {
	a, tt := openTestLab(t, ": Test", 1050)
	t.Cleanup(a.closePreview)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	dialogs := &testFileDialogs{}
	a.files.dialogs = dialogs
	tt.Key(ui.Alt, ui.Key1)
	if !tt.HasText(tr("menuImport")) || tt.HasText(tr("commandFileImportAssets")) {
		t.Fatal("expected the two-level file menu", tt.Texts())
	}
	tt.Key(0, ui.KeyRight)
	if a.menu.chrome != chromeEdit {
		t.Fatal("Right no longer switches menus")
	}
	tt.Key(0, ui.KeyLeft)
	for i := 0; i < len(a.menu.entries); i++ {
		tt.Key(0, ui.KeyDown)
		if a.menu.entries[a.menu.selected].id == "file.import" {
			break
		}
	}
	tt.Key(0, ui.KeyRight)
	if !tt.HasText(tr("commandFileImportAssets")) || a.menu.child == nil || a.menu.child.box.X < a.menu.box.X+a.menu.box.W {
		t.Fatal("missing nested import menu", tt.Texts())
	}
	tt.Key(0, ui.KeyLeft)
	if !a.menu.open || tt.HasText(tr("commandFileImportAssets")) {
		t.Fatal("Left did not restore the parent")
	}
	tt.Key(0, ui.KeyEnter)
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	if a.menu.open || len(dialogs.openCalls) != 1 || !dialogs.openCalls[0].Directory {
		t.Fatalf("keyboard did not open the folder dialog %+v", dialogs.openCalls)
	}
	tt.Key(ui.Alt, ui.Key1)
	clickOverview(t, tt, tr("menuExport"))
	if !tt.HasText(tr("commandFileExportWeb")) || !tt.HasText(tr("commandFileExportZip")) {
		t.Fatal("missing export submenu", tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	if !a.menu.open || tt.HasText(tr("commandFileExportZip")) {
		t.Fatal("Escape closed both menus")
	}
	tt.Key(0, ui.KeyEscape)
	menu := a.updateMacMenu()
	for _, id := range []string{"file.importAssets", "file.importAssetFolder", "file.exportZip", "file.importTranslations", "file.exportTranslations", "file.exportWeb"} {
		native := menu.ItemByID(id)
		if native == nil || native.Click == nil || !slices.ContainsFunc(a.paletteCommands(), func(p paletteCommand) bool { return p.id == id }) {
			t.Fatal("missing command", id)
		}
	}
	if menu.ItemByID("file.exportZip").IsEnabled() {
		t.Fatal("must not archive a standalone script's parent")
	}
	item := menu.ItemByID("file.importAssets")
	item.Click(item, nil)
	if len(dialogs.openCalls) != 2 || !dialogs.openCalls[1].Multiple || !slices.Contains(dialogs.openCalls[1].Filters[0].Extensions, "webp") {
		t.Fatal("native file dialog", dialogs.openCalls)
	}
}

func TestTransferImportAndZip(t *testing.T) {
	a, tt := openTestLab(t, ": Opening", 1020)
	t.Cleanup(a.closePreview)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	original := a.doc.Path
	tt.Type("new ")
	edited := a.doc.Editor.Text
	folder := t.TempDir()
	writeOverviewFile(t, folder, "coast.PNG", "image")
	writeOverviewFile(t, folder, "voice/hero/hello.ogg", "audio")
	writeOverviewFile(t, folder, "unused.txt", "ignore")
	dialogs := &testFileDialogs{openPath: folder}
	a.files.dialogs = dialogs
	a.chooseAssets(true)
	waitTransfer(t, a, tt)
	d := &a.files.transfer
	if !d.open || len(d.rows) != 2 || d.skipped != 1 || d.rows[1].Kind != "voice" || slices.Contains(tt.Texts(), "coast.PNG") || tt.HasText("backgrounds/coast.PNG") {
		t.Fatalf("bad import %v, %s, %v", d.rows, d.problem, tt.Texts())
	}
	clickOverview(t, tt, messages().ImportIDFor("coast.PNG"))
	tt.Command("selectAll")
	tt.Type("shore")
	clickOverview(t, tt, tr("assetsBackground"))
	clickOverview(t, tt, tr("assetsPortrait"))
	if d.rows[0].Kind != "portrait" || d.rows[0].ID != "shore" {
		t.Fatalf("name/category not updated %v, %v", d.rows, tt.Texts())
	}
	clickOverview(t, tt, counted("importStart", 2))
	waitTransfer(t, a, tt)
	if d.open || a.project.workspace == nil || original == a.doc.Path || a.doc.Dirty() {
		t.Fatalf("new project not opened, %q %q %v", d.problem, a.doc.Path, tt.Texts())
	}
	root := a.project.workspace.Root()
	check := func(path, want string) {
		t.Helper()
		b, err := os.ReadFile(path)
		if err != nil || string(b) != want {
			t.Fatalf("file %s = %q, %v, want %q", path, b, err, want)
		}
	}
	check(original, ": Opening")
	check(a.doc.Path, edited)
	check(filepath.Join(root, "portraits", "shore.PNG"), "image")
	check(filepath.Join(root, "voice", "hero", "hello.ogg"), "audio")
	check(filepath.Join(folder, "coast.PNG"), "image")
	if file, _ := stage.Locate(root, a.stageConfig.Folders["portrait"], "portrait", "shore"); file.Path == "" {
		t.Fatal("imported portrait not visible to stage")
	}
	if !a.doc.Editor.Undo() || a.doc.Editor.Text != ": Opening" {
		t.Fatal("new workspace lost undo")
	}
	tt.Frame()
	dialogs.savePath = filepath.Join(t.TempDir(), "测试")
	a.exportProjectZip()
	waitTransfer(t, a, tt)
	if d.open || !a.doc.Dirty() || len(dialogs.saveCalls) != 1 || filepath.Base(dialogs.saveCalls[0].DefaultPath) != filepath.Base(root)+".zip" {
		t.Fatal(d.problem, dialogs.saveCalls)
	}
	check(a.doc.Path, edited)
	r, err := zip.OpenReader(dialogs.savePath + ".zip")
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	for path, want := range map[string]string{"script.ktr": ": Opening", "portraits/shore.PNG": "image", "voice/hero/hello.ogg": "audio"} {
		f, err := r.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		data, err := io.ReadAll(f)
		f.Close()
		if err != nil || string(data) != want {
			t.Fatalf("%s: %q, %v", path, data, err)
		}
	}
}

type multiAssetDialogs struct {
	testFileDialogs
	paths []string
}

func (m *multiAssetDialogs) Open(options mygo.OpenDialogOptions) ([]string, error) {
	m.openCalls = append(m.openCalls, options)
	return m.paths, nil
}

func TestTransferDropsAndCancel(t *testing.T) {
	a, tt := openTestLab(t, ": Keep this", 900)
	t.Cleanup(a.closePreview)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	folder := t.TempDir()
	writeOverviewFile(t, folder, "first.jpg", "1")
	writeOverviewFile(t, folder, "second.png", "2")
	paths := []string{filepath.Join(folder, "first.jpg"), filepath.Join(folder, "second.png")}
	dialogs := &multiAssetDialogs{paths: paths}
	a.files.dialogs = dialogs
	for _, open := range []func(){
		func() { a.chooseAssets(false) },
		func() { a.requestFileDrop([]string{folder}) },
		func() {
			for _, path := range paths {
				a.queueOpenFiles(path)
			}
		},
	} {
		open()
		waitTransfer(t, a, tt)
		d := &a.files.transfer
		if !d.open || len(d.rows) != 2 {
			t.Fatal("missing batch", d.problem, d.rows)
		}
		clickOverview(t, tt, tr("importAllImages"))
		clickOverview(t, tt, tr("assetsCG"))
		if d.rows[0].Kind != "cg" || d.rows[1].Kind != "cg" {
			t.Fatal("batch categorization failed", d.rows)
		}
		tt.Key(0, ui.KeyEscape)
		if d.open || a.project.workspace != nil {
			t.Fatal("cancel changed project")
		}
		if _, err := os.Stat(filepath.Join(filepath.Dir(a.doc.Path), "script")); !os.IsNotExist(err) {
			t.Fatal("cancel created a folder")
		}
	}
	writeOverviewFile(t, folder, "chapter/scene.ktr", ": Opened")
	a.requestFileDrop([]string{folder})
	waitTransfer(t, a, tt)
	if a.project.workspace == nil || a.doc.Editor.Text != ": Opened" {
		t.Fatal("dropped project no longer opens")
	}
	a.requestFileDrop(paths)
	waitTransfer(t, a, tt)
	d := &a.files.transfer
	d.rows[0].ID = "../outside"
	a.importAssets()
	if d.problem == "" {
		t.Fatal("allowed traversal")
	}
	d.rows[0].ID = "dawn"
	d.rows[1].included = false
	a.importAssets()
	waitTransfer(t, a, tt)
	if d.open || !strings.Contains(a.files.toast.Text, "1") {
		t.Fatal("import into open project failed", d.problem, a.files.toast)
	}
	if _, err := os.Stat(filepath.Join(folder, "backgrounds", "dawn.jpg")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(folder, "backgrounds", "second.png")); !os.IsNotExist(err) {
		t.Fatal("ignored row copied")
	}
}

func TestTransferMenuHover(t *testing.T) {
	a, tt := openTestLab(t, ": Script", 900)
	t.Cleanup(a.closePreview)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	move := func(label string) {
		t.Helper()
		box, ok := tt.Find(label)
		if !ok {
			t.Fatal("missing", label, tt.Texts())
		}
		tt.Move(box.X+box.W/2, box.Y+box.H/2)
		tt.Advance(hoverSwitchDelay + time.Millisecond)
		tt.Frame()
	}
	dialogs := &testFileDialogs{}
	a.files.dialogs = dialogs
	box := a.chromeButtonRect(chromeFile)
	tt.Move(box.X+box.W/2, box.Y+box.H/2)
	tt.Advance(hoverOpenDelay + time.Millisecond)
	tt.Frame()
	move(tr("menuExport"))
	move(tr("commandFileExportWeb"))
	tt.Advance(hoverCloseDelay + time.Millisecond)
	if !a.menu.open || a.menu.child == nil || !a.menu.child.open {
		t.Fatal("pointer entering child closed the menu")
	}
	move(tr("menuImport"))
	move(tr("commandFileImportAssets"))
	clickOverview(t, tt, tr("commandFileImportAssets"))
	if a.menu.open || len(dialogs.openCalls) != 1 || !dialogs.openCalls[0].Multiple {
		t.Fatal("failed to switch submenus")
	}
}

func TestTransferOpenQueuePreservesUnsavedScript(t *testing.T) {
	a, tt := openTestLab(t, ": Original", 900)
	t.Cleanup(a.closePreview)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Type("dirty ")
	old := a.doc
	base := t.TempDir()
	script := writeOverviewFile(t, base, "next.KTR", ": Next")
	img := writeOverviewFile(t, base, "forest.jpg", "image")
	for _, answer := range []fileAnswer{fileCancel, fileDiscard} {
		a.queueOpenFiles(img)
		a.queueOpenFiles(script)
		tt.Frame()
		if a.files.confirm == nil || a.files.transfer.open || a.doc != old {
			t.Fatal("drop bypassed dirty confirmation")
		}
		a.answerFileConfirmation(answer)
		waitTransfer(t, a, tt)
		if answer == fileCancel {
			if a.doc != old || a.files.transfer.open || !old.Dirty() {
				t.Fatal("cancel lost edits or imported files")
			}
			continue
		}
		if a.doc.Path != script || !a.files.transfer.open || len(a.files.transfer.rows) != 1 {
			t.Fatal("expected new script then import")
		}
	}
	d := &a.files.transfer
	d.useCurrent = true
	a.importAssets()
	waitTransfer(t, a, tt)
	resolved, err := filepath.EvalSymlinks(script)
	if err != nil {
		t.Fatal(err)
	}
	if d.open || a.project.workspace == nil || !sameFilePath(a.doc.Path, resolved) || a.doc.Editor.Text != ": Next" {
		t.Fatal(d.problem, a.doc.Path)
	}
	if got := readOverviewFile(t, filepath.Join(base, "backgrounds", "forest.jpg")); got != "image" {
		t.Fatal(got)
	}
}

func TestTransferUntitledAndRetry(t *testing.T) {
	a := newLab(ktory.NewRecoveredDocument(": Recovered"))
	t.Cleanup(a.closePreview)
	tt := ui.NewTesterWith(a.view, 760, 520, ui.TesterOptions{Now: time.Unix(1, 0)})
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	root := t.TempDir()
	a.files.state.LastDirectory = root
	base := t.TempDir()
	for _, file := range []string{"cg/ending.webp", "voice/hello.mp3", "ambience/rain.wav"} {
		writeOverviewFile(t, base, file, "data")
	}
	a.queueOpenFiles(base)
	waitTransfer(t, a, tt)
	d := &a.files.transfer
	d.projectName = "Story"
	writeOverviewFile(t, root, "Story/original.txt", "keep")
	a.importAssets()
	waitTransfer(t, a, tt)
	if !d.open || d.problem == "" || !a.doc.Dirty() || a.doc.Path != "" {
		t.Fatal("new folder overwrote an existing one", d.problem)
	}
	d.projectName = "Story 2"
	a.importAssets()
	waitTransfer(t, a, tt)
	if d.open || a.doc.Dirty() || a.project.workspace == nil || filepath.Base(a.doc.Path) != "Story 2.ktr" {
		t.Fatal(d.problem, a.doc.Path)
	}
	if got := readOverviewFile(t, a.doc.Path); got != ": Recovered" {
		t.Fatal(got)
	}
	workspace := a.project.workspace.Root()
	assets := scanScriptAssets(workspace, a.stageConfig, scriptReferences{})
	if len(assets["background"]) != 1 || len(assets["audio"]) != 2 {
		t.Fatal(assets)
	}
	for _, tc := range []struct{ page, kind, tag string }{{"background", "cg", ".cg(ending)"}, {"audio", "voice", ".voice(hello)"}, {"audio", "ambience", ".playAmbience(rain)"}} {
		page := assets[tc.page]
		i := slices.IndexFunc(page, func(asset scriptAsset) bool { return assetPrimaryKind(asset) == tc.kind })
		if i < 0 {
			t.Fatal(tc.kind, page)
		}
		a.insertAsset(page[i], assetPrimaryKind(page[i]))
		if !strings.Contains(a.doc.Editor.Text, tc.tag) {
			t.Fatal(a.doc.Editor.Text)
		}
	}
	refs := collectScriptReferences(a.doc.Editor, workspace, a.stageConfig)
	if len(refs.assets) != 3 {
		t.Fatal("unrecognized stage references", refs.assets)
	}
	for _, ref := range refs.assets {
		if ref.file.path == "" {
			t.Fatal("unresolved imported reference", ref)
		}
	}
}

func TestTransferSinglePreviewAndScriptID(t *testing.T) {
	a, tt := openTestLab(t, ": Script", 880)
	t.Cleanup(a.closePreview)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.requestProjectPath(filepath.Dir(a.doc.Path))
	tt.Frame()
	root := a.project.workspace.Root()
	original := "[神奇海螺][对比图生成器][muadsic6].PNG"
	path := writeOverviewFile(t, t.TempDir(), original, readOverviewFile(t, "../../samples/phosphorescence/backgrounds/coast.png"))
	a.requestFileDrop([]string{path})
	waitTransfer(t, a, tt)
	d := &a.files.transfer
	ctx := d.previews.ctx
	if ctx == nil || len(d.rows) != 1 || d.rows[0].ID != strings.TrimSuffix(original, ".PNG") || tt.HasText("backgrounds/") || slices.Contains(tt.Texts(), original) || tt.HasText(tr("importSelectAll")) {
		t.Fatal("single import should show the ID once and no folder path", tt.Texts())
	}
	waitStageFrame(t, tt, func() bool {
		for key, entry := range d.previews.cache {
			select {
			case <-entry.done:
				if entry.image == nil || key.kind != "asset-preview" {
					t.Fatalf("no thumbnail: %v", entry.err)
				}
				return true
			default:
			}
		}
		return false
	})
	tt.Frame()
	field, found := tt.Find(messages().ImportIDFor(original))
	if !found || field.W < 360 || field.H < 34 {
		t.Fatal("ID field too small", field)
	}
	tt.Move(field.X-120, field.Y)
	tt.Advance(time.Second)
	tt.Frame()
	if !slices.Contains(tt.Texts(), original) || len(d.previews.cache) != 2 {
		t.Fatal("hover did not show original and enlarged preview", tt.Texts())
	}
	tt.Move(10, 10)
	for _, kind := range []string{"background", "portrait", "cg"} {
		clickOverview(t, tt, assetKindLabel(kind))
		if d.rows[0].Kind != kind || !tt.HasText(messages().ImportCopyTag(assetTagNames[kind])) {
			t.Fatal(kind, tt.Texts())
		}
	}
	changeID := func(value string) {
		t.Helper()
		clickOverview(t, tt, messages().ImportIDFor(original))
		tt.Command("selectAll")
		tt.Type(value)
	}
	changeID("intro/scene")
	writeOverviewFile(t, root, "cg/intro/scene.webp", "existing")
	clickOverview(t, tt, tr("importStartOne"))
	waitTransfer(t, a, tt)
	if !d.open || d.invalid != &d.rows[0] || d.problem != messages().ImportIDConflict("intro/scene") || ctx.Err() != nil {
		t.Fatal("conflict should identify ID and preserve the preview", d.problem)
	}
	if _, err := os.Stat(filepath.Join(root, "cg", "intro", "scene.PNG")); !os.IsNotExist(err) {
		t.Fatal("copied conflicting ID", err)
	}
	changeID("intro/黄昏 01")
	clickOverview(t, tt, messages().ImportCopyTag("cg"))
	if got := tt.Clipboard(); got != ".cg(\"intro/黄昏 01\")" {
		t.Fatal("wrong tag", got)
	}
	clickOverview(t, tt, messages().ImportIDFor(original))
	tt.Key(0, ui.KeyEnter)
	waitTransfer(t, a, tt)
	if d.open || ctx.Err() == nil {
		t.Fatal("single import should release its previews", d.problem)
	}
	refs := collectScriptReferences(ktory.NewEditor("#"+tt.Clipboard()), root, a.stageConfig)
	if len(refs.assets) != 1 || refs.assets[0].resource.id != "intro/黄昏 01" || refs.assets[0].file.path == "" {
		t.Fatalf("copied call did not resolve %+v", refs.assets)
	}
	assets := scanScriptAssets(root, a.stageConfig, refs)
	if !slices.ContainsFunc(assets["background"], func(asset scriptAsset) bool {
		return asset.primary == "cg" && asset.id == "intro/黄昏 01" && len(asset.lines) == 1
	}) {
		t.Fatal("browser ID differs from import ID", assets)
	}
}

func TestTransferCategoryMenus(t *testing.T) {
	a, tt := openTestLab(t, ": Script", 880)
	t.Cleanup(a.closePreview)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	dir := t.TempDir()
	for _, path := range []string{"backgrounds/day.png", "backgrounds/night.png", "backgrounds/snow.png"} {
		writeOverviewFile(t, dir, path, "thumbnail unavailable")
	}
	a.requestFileDrop([]string{dir})
	waitTransfer(t, a, tt)
	d := &a.files.transfer
	if len(d.rows) != 3 {
		t.Fatal("missing import rows", d.problem)
	}
	defer a.dismissTransfer()
	d.rows[1].included = false
	tt.Frame()
	clickOverview(t, tt, tr("importAllImages"))
	clickOverview(t, tt, assetKindLabel("cg"))
	if d.rows[0].Kind != "cg" || d.rows[1].Kind != "background" || d.rows[2].Kind != "cg" {
		t.Fatal("batch menu must change only selected rows")
	}
	clickOverview(t, tt, assetKindLabel("cg"))
	tt.Key(0, ui.KeyHome)
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyEnter)
	if !d.open || a.menu.open || d.rows[0].Kind != "portrait" || d.rows[2].Kind != "cg" {
		t.Fatalf("row menu changed the wrong selection: %s, %s", d.rows[0].Kind, d.rows[2].Kind)
	}
}

func TestTransferLargeBatchAndAudioPreview(t *testing.T) {
	a, tt := openTestLab(t, ": Script", 760)
	t.Cleanup(a.closePreview)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.SetSize(760, 520)
	dir := t.TempDir()
	for i := range 40 {
		writeOverviewFile(t, dir, fmt.Sprintf("portraits/hero/pose%02d.png", i), "bad image")
	}
	a.requestFileDrop([]string{dir})
	waitTransfer(t, a, tt)
	d := &a.files.transfer
	if len(d.rows) != 40 || d.rows[0].ID != "hero/pose00" || len(d.previews.cache) >= 40 {
		t.Fatal("virtual preview list", len(d.rows), len(d.previews.cache))
	}
	waitStageFrame(t, tt, func() bool { return tt.HasText(tr("importNoPreview")) })
	ctx := d.previews.ctx
	d.rows[36].ID = "hero/pose00"
	a.importAssets()
	waitTransfer(t, a, tt)
	tt.Advance(time.Second)
	if d.invalid != &d.rows[36] || !tt.HasText(messages().ImportIDFor("pose36.png")) {
		t.Fatal("didn't reveal conflicting row", d.problem, tt.Texts())
	}
	tt.Key(0, ui.KeyEscape)
	if ctx.Err() == nil {
		t.Fatal("decoders still active after cancel")
	}
	path := filepath.Join("..", "..", "samples", "phosphorescence", "audio", "phosphorescence.mp3")
	a.requestFileDrop([]string{path})
	waitTransfer(t, a, tt)
	if !tt.HasText(tr("assetsListen")) || tt.HasText(tr("assetsBackground")) || a.assetBrowser.audioOpen != nil || a.assetBrowser.player != nil {
		t.Fatal("audio preview should wait for the user", tt.Texts())
	}
	clickOverview(t, tt, tr("assetsVoice"))
	clickOverview(t, tt, messages().ImportCopyTag("voice"))
	if tt.Clipboard() != ".voice(\"phosphorescence\")" {
		t.Fatal(tt.Clipboard())
	}
	job := &stageStreamJob{ready: make(chan stageStream), cancel: make(chan struct{})}
	a.assetBrowser.audioOpen = job
	tt.Key(0, ui.KeyEscape)
	select {
	case <-job.cancel:
	default:
		t.Fatal("preview survived dismissal")
	}
}
