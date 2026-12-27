package main

import (
	"errors"
	"os"
	"path/filepath"
	"strconv"
	"testing"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	ktory "ktorium"
)

type testFileDialogs struct {
	openPath, savePath string
	openCalls          []mygo.OpenDialogOptions
	saveCalls          []mygo.SaveDialogOptions
}

func (d *testFileDialogs) Open(options mygo.OpenDialogOptions) ([]string, error) {
	d.openCalls = append(d.openCalls, options)
	if d.openPath == "" {
		return nil, nil
	}
	return []string{d.openPath}, nil
}

func (d *testFileDialogs) Save(options mygo.SaveDialogOptions) (string, error) {
	d.saveCalls = append(d.saveCalls, options)
	return d.savePath, nil
}

func TestNewSaveAndOpenThroughWindowShortcuts(t *testing.T) {
	a, tt := openTestLab(t, ": 原稿", 1000)
	dir := filepath.Dir(a.doc.Path)
	a.files.state.recordFile(a.doc.Path, 1)
	dialogs := &testFileDialogs{savePath: filepath.Join(dir, "新剧本")}
	a.files.dialogs = dialogs

	tt.Key(ui.Ctrl, ui.KeyN)
	if a.doc.Path != "" || a.doc.Dirty() || a.doc.Editor.Text != "" {
		t.Fatal("New did not create an empty untitled document")
	}
	if block, ok := a.doc.Editor.CursorBlock(); !ok || !block.Draft {
		t.Fatalf("new writing document doesn't show a draft: %+v", block)
	}
	tt.Key(0, ui.KeyTab)
	tt.Type("海")
	tt.Key(ui.Ctrl, ui.KeyS)
	if len(dialogs.saveCalls) != 1 || dialogs.saveCalls[0].DefaultPath != filepath.Join(dir, "未命名.ktr") {
		t.Fatalf("save dialog options = %+v", dialogs.saveCalls)
	}
	path := dialogs.savePath + ".ktr"
	if got, err := os.ReadFile(path); err != nil || string(got) != ": 海" || a.doc.Path != path || a.doc.Dirty() {
		t.Fatalf("saved path %q, data %q, dirty %v, error %v", a.doc.Path, got, a.doc.Dirty(), err)
	}

	tt.Key(ui.Ctrl, ui.KeyN)
	dialogs.openPath = path
	tt.Key(ui.Ctrl, ui.KeyO)
	requireSource(t, a, ": 海")
	if len(dialogs.openCalls) != 1 || dialogs.openCalls[0].DefaultPath != dir || len(dialogs.openCalls[0].Filters) != 2 {
		t.Fatalf("open dialog options = %+v", dialogs.openCalls)
	}
	if a.doc.Editor.Undo() {
		t.Fatal("opening a file kept the previous undo history")
	}
}

func TestOpenAndCloseProtectDirtyDocument(t *testing.T) {
	a, tt := openTestLab(t, ": 原稿", 1000)
	firstPath := a.doc.Path
	secondPath := filepath.Join(t.TempDir(), "target.ktr")
	writeTestScript(t, secondPath, ": 第二份")
	dialogs := &testFileDialogs{openPath: secondPath}
	a.files.dialogs = dialogs
	tt.Type("改")
	changed := a.doc.Editor.Text

	tt.Key(ui.Ctrl, ui.KeyO)
	if a.files.confirm == nil || len(dialogs.openCalls) != 0 {
		t.Fatal("dirty open didn't wait at confirmation before giving the file picker")
	}
	tt.Key(0, ui.KeyEscape)
	if a.files.confirm != nil || a.doc.Editor.Text != changed || a.doc.Path != firstPath {
		t.Fatal("cancel changed the current document")
	}

	tt.Key(ui.Ctrl, ui.KeyO)
	tt.Key(0, ui.KeyEnter)
	if a.doc.Path != secondPath || len(dialogs.openCalls) != 1 {
		t.Fatal("save didn't continue to the picker")
	}
	if raw, err := os.ReadFile(firstPath); err != nil || string(raw) != changed {
		t.Fatalf("dirty file wasn't saved before open: %q, %v", raw, err)
	}

	var didClose bool
	a.files.close = func() { didClose = true }
	tt.Type("改")
	if a.requestFileClose() || a.files.confirm == nil {
		t.Fatal("dirty close wasn't intercepted")
	}
	a.answerFileConfirmation(fileCancel)
	if didClose || !a.doc.Dirty() {
		t.Fatal("canceling close lost changes or closed")
	}
	a.requestFileClose()
	a.answerFileConfirmation(fileDiscard)
	if !didClose {
		t.Fatal("discard didn't close")
	}
	if raw, err := os.ReadFile(secondPath); err != nil || string(raw) != ": 第二份" {
		t.Fatalf("discard changed disk text: %q, %v", raw, err)
	}
}

func TestCanceledSaveAsCancelsPendingOpenAndClose(t *testing.T) {
	a, tt := openTestLab(t, ": 原稿", 1000)
	a.requestNew()
	tt.Type("新")
	dialogs := &testFileDialogs{}
	a.files.dialogs = dialogs
	a.requestOpen()
	a.answerFileConfirmation(fileProceed)
	if len(dialogs.saveCalls) != 1 || len(dialogs.openCalls) != 0 || !a.doc.Dirty() || a.doc.Path != "" {
		t.Fatal("canceling Save As advanced the pending open")
	}
	var didClose bool
	a.files.close = func() { didClose = true }
	a.requestFileClose()
	a.answerFileConfirmation(fileProceed)
	if didClose || len(dialogs.saveCalls) != 2 || !a.doc.Dirty() || a.doc.Path != "" {
		t.Fatal("canceling Save As advanced the pending close")
	}
}

func TestSaveErrorKeepsChangesAndRetryUsesSamePath(t *testing.T) {
	a, tt := openTestLab(t, ": 原稿", 1000)
	dir := filepath.Join(t.TempDir(), "missing")
	savePath := filepath.Join(dir, "新.ktr")
	a.files.dialogs = &testFileDialogs{savePath: savePath}
	a.requestNew()
	tt.Type("新")
	tt.Key(ui.Ctrl, ui.KeyS)
	notice := a.files.notice
	if !a.doc.Dirty() || notice == nil || !notice.Error || !notice.Dismissible || len(notice.Actions) != 2 ||
		notice.Text != "未能保存：原文件夹不存在，请改用“另存为”。" {
		t.Fatalf("wrong save failure state: %+v", notice)
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	notice.Actions[0].Run()
	if a.doc.Dirty() || a.doc.Path != savePath || a.files.notice != nil {
		t.Fatal("retry didn't save or clear failure")
	}
}

func TestExternalFileChangesUntilReloadKeepOrRecreate(t *testing.T) {
	a, tt := openTestLab(t, ": 原稿\n: 第二句", 1000)
	path := a.doc.Path
	place(t, a, tt, 1, ktory.BodyField, 0)
	writeTestScript(t, path, ": 外部改稿\n: 第二句")
	a.checkExternalFile()
	if a.doc.Editor.Text != ": 外部改稿\n: 第二句" || fileCursorLine(a.doc.Editor) != 2 ||
		a.files.toast.Text != "剧本有更改，已重新载入" {
		t.Fatalf("clean reload: line %v, toast %+v", fileCursorLine(a.doc.Editor), a.files.toast)
	}

	tt.Type("本地")
	local := a.doc.Editor.Text
	writeTestScript(t, path, ": 再改一次")
	a.checkExternalFile()
	notice := a.files.notice
	if a.doc.Editor.Text != local || notice == nil || !notice.conflict {
		t.Fatal("external edit replaced local changes without asking")
	}
	notice.Actions[0].Run()
	a.answerFileConfirmation(fileCancel)
	if a.doc.Editor.Text != local || a.files.notice == nil {
		t.Fatal("canceling reload changed a dirty document")
	}
	notice.Actions[0].Run()
	a.answerFileConfirmation(fileProceed)
	if a.doc.Editor.Text != ": 再改一次" || a.doc.Dirty() || a.files.notice != nil {
		t.Fatal("confirmed reload didn't use disk contents")
	}

	tt.Type("保留")
	local = a.doc.Editor.Text
	writeTestScript(t, path, ": 第三次")
	a.checkExternalFile()
	a.files.notice.Actions[1].Run()
	if a.files.notice != nil || a.doc.Editor.Text != local || !a.doc.Dirty() {
		t.Fatal("keep local didn't clear the conflict or lost local changes")
	}
	a.saveFile()
	if raw, err := os.ReadFile(path); err != nil || string(raw) != local {
		t.Fatalf("saving kept local edits wrote %q, error %v", raw, err)
	}

	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	a.checkExternalFile()
	if notice := a.files.notice; notice == nil || !notice.missing || !a.doc.Dirty() {
		t.Fatal("removed file wasn't marked dirty and offered recreation")
	}
	a.files.notice.Actions[0].Run()
	if raw, err := os.ReadFile(path); err != nil || string(raw) != local || a.doc.Dirty() {
		t.Fatalf("file recreation wrote %q, error %v", raw, err)
	}
}

func TestSaveAsUsesCurrentNameAndLeavesOriginalBytes(t *testing.T) {
	a, tt := openTestLab(t, ": 原稿", 1000)
	source := a.doc.Path
	path := filepath.Join(t.TempDir(), "副本.custom")
	dialogs := &testFileDialogs{savePath: path}
	a.files.dialogs = dialogs
	tt.Type("新")
	want := a.doc.Editor.Text
	tt.Key(ui.Ctrl|ui.Shift, ui.KeyS)
	if len(dialogs.saveCalls) != 1 || dialogs.saveCalls[0].DefaultPath != source || a.doc.Path != path || a.doc.Dirty() {
		t.Fatal("Save As didn't copy to the chosen filename and keep using it")
	}
	if current, err := os.ReadFile(path); err != nil || string(current) != want {
		t.Fatalf("Save As wrote %q, error %v", current, err)
	}
	if original, err := os.ReadFile(source); err != nil || string(original) != ": 原稿" {
		t.Fatalf("Save As changed the old file: %q, error %v", original, err)
	}
}

func TestSaveDetectsExternalChangeBeforeOverwriting(t *testing.T) {
	a, tt := openTestLab(t, ": 原稿", 1000)
	tt.Type("本地")
	writeTestScript(t, a.doc.Path, ": 外部改稿")
	tt.Key(ui.Ctrl, ui.KeyS)
	if !a.doc.Dirty() || a.files.notice == nil || !a.files.notice.conflict {
		t.Fatal("save didn't check for an external change")
	}
	if raw, err := os.ReadFile(a.doc.Path); err != nil || string(raw) != ": 外部改稿" {
		t.Fatalf("save without resolving the conflict wrote %q, error %v", raw, err)
	}
}

func TestSamePathSaveAsRetryProtectsUnreadableExternalContents(t *testing.T) {
	a, tt := openTestLab(t, ": 原稿", 1000)
	tt.Type("本地")
	path, local := a.doc.Path, a.doc.Editor.Text
	writeTestScript(t, path, "\xff\x00")
	a.retrySavePath(path)
	if notice := a.files.notice; notice == nil || !notice.conflict || !a.doc.Dirty() {
		t.Fatal("retrying Save As didn't ask before replacing a changed non-text file")
	}
	if raw, err := os.ReadFile(path); err != nil || string(raw) != "\xff\x00" {
		t.Fatalf("retry overwrote a changed non-text file: %q, error %v", raw, err)
	}
	a.files.notice.Actions[1].Run()
	a.retrySavePath(path)
	if raw, err := os.ReadFile(path); err != nil || string(raw) != local || a.doc.Dirty() {
		t.Fatalf("keeping local edits failed to write %q: %q, error %v", local, raw, err)
	}
}

func TestRecentFilesPersistCursorAndMissingFileIsRemoved(t *testing.T) {
	a, tt := openTestLab(t, ": 原稿\n: 第二句\n: 第三句", 1000)
	firstPath := a.doc.Path
	statePath := filepath.Join(t.TempDir(), "settings", "state-mygo.json")
	a.applyFileState(defaultFileState(), statePath, "")
	place(t, a, tt, 2, ktory.BodyField, 0)
	a.requestNew()

	state, err := loadFileState(statePath)
	if err != nil || state.LastPath != firstPath || state.recentLine(firstPath) != 3 {
		t.Fatalf("persisted state = %+v, error %v", state, err)
	}
	relaunched := newLab(ktory.NewDocument())
	relaunched.applyFileState(state, statePath, "")
	relaunched.requestRecent(firstPath)
	if relaunched.doc.Path != firstPath || fileCursorLine(relaunched.doc.Editor) != 3 {
		t.Fatal("recent file didn't restore last line")
	}
	if err := os.Remove(firstPath); err != nil {
		t.Fatal(err)
	}
	relaunched.requestRecent(firstPath)
	if len(relaunched.files.state.Recent) != 0 ||
		relaunched.files.toast.Text != messages().FileMissingRecent(filepath.Base(firstPath)) {
		t.Fatalf("missing recent: list = %+v, toast = %q", relaunched.files.state.Recent, relaunched.files.toast.Text)
	}
	for i := range recentLimit + 2 {
		state.recordFile(filepath.Join(t.TempDir(), strconv.Itoa(i)+".ktr"), i+1)
	}
	if len(state.Recent) != recentLimit || state.Recent[0].Line != recentLimit+2 {
		t.Fatalf("recent list didn't enforce cap or order: %+v", state.Recent)
	}
}

func TestDropAndOpenFailureDoNotReplaceDocument(t *testing.T) {
	a, tt := openTestLab(t, ": 原稿", 1000)
	original, dir := a.doc, t.TempDir()
	noScript := filepath.Join(dir, "ignored.txt")
	bad := filepath.Join(dir, "binary.ktr")
	valid := filepath.Join(dir, "dropped.KTR")
	writeTestScript(t, noScript, ": 忽略")
	writeTestScript(t, bad, "\x00")
	writeTestScript(t, valid, ": 拖入")

	a.requestFileDrop([]string{noScript, bad})
	if a.doc != original || a.files.toast.Text != "未能打开：该文件不是文本文件。" {
		t.Fatal("binary file drop replaced the script or gave the wrong error")
	}
	tt.Type("改")
	a.requestFileDrop([]string{valid})
	if a.files.confirm == nil || a.doc != original {
		t.Fatal("drop didn't ask before abandoning edits")
	}
	a.answerFileConfirmation(fileDiscard)
	if a.doc.Path != valid || a.doc.Editor.Text != ": 拖入" {
		t.Fatal("accepted drop didn't open the script")
	}
}

func TestStateRoundTripRestoresSettingsAndTransientTheme(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state-mygo.json")
	state := defaultFileState()
	state.Zoom, state.PreviewFraction = 130, .55
	state.Appearance, state.Mode = mygo.ThemeLight, ktory.TranslationMode
	state.TranslateFrom, state.TranslateTo = "ja", "en"
	state.PreviewClosed, state.Focus, state.HideChrome, state.Typewriter = true, true, false, false
	window := mygo.WindowState{X: 45, Y: 40, Width: 1120, Height: 820, Maximized: true}

	a, _ := openTestLab(t, "@defaultLang: zh\n: 原稿\n  @ja: 本文", 1000)
	a.applyFileState(state, path, mygo.ThemeDark)
	if a.appearance != mygo.ThemeDark || a.doc.Editor.Mode != ktory.TranslationMode {
		t.Fatal("launch didn't apply current mode and temporary theme")
	}
	a.persistFileState()
	if err := a.files.SaveWindowStates(map[string]mygo.WindowState{"main": window}); err != nil {
		t.Fatal(err)
	}
	got, err := loadFileState(path)
	if err != nil || got.Appearance != mygo.ThemeLight || got.Mode != state.Mode ||
		got.TranslateFrom != state.TranslateFrom || got.TranslateTo != state.TranslateTo ||
		got.PreviewFraction != state.PreviewFraction || got.Zoom != state.Zoom ||
		got.PreviewClosed != state.PreviewClosed || got.Focus != state.Focus ||
		got.HideChrome != state.HideChrome || got.Typewriter != state.Typewriter || got.Windows["main"] != window {
		t.Fatalf("persisted settings = %+v, error %v", got, err)
	}
}

func TestStartupSelectsRequestedRecentOrUntitled(t *testing.T) {
	dir := t.TempDir()
	explicit := filepath.Join(dir, "explicit.ktr")
	recent := filepath.Join(dir, "recent.ktr")
	missing := filepath.Join(dir, "missing.ktr")
	writeTestScript(t, explicit, ": 显式")
	writeTestScript(t, recent, ": 最近")
	for _, row := range []struct {
		path, recent, want string
		wantError          error
	}{
		{explicit, recent, explicit, nil},
		{"", recent, recent, nil},
		{"", missing, "", nil},
		{"", "", "", nil},
		{missing, recent, "", os.ErrNotExist},
	} {
		doc, err := startupDocument(row.path, row.recent)
		if !errors.Is(err, row.wantError) || !sameFilePath(doc.Path, row.want) {
			t.Fatalf("opened %q, error %v, want %q, %v", doc.Path, err, row.want, row.wantError)
		}
		if row.want == "" && doc.Editor.SourceText() != "" {
			t.Fatalf("untitled startup loaded unexpected text %q", doc.Editor.SourceText())
		}
	}
	options, err := parseLaunchOptions([]string{"--theme=dark", "--snapshot", explicit})
	if err != nil || options.path != explicit || options.theme != mygo.ThemeDark || !options.snapshot {
		t.Fatalf("launch flags = %+v, error %v", options, err)
	}
}

func TestLaunchOptionsAllowScriptPathBetweenFlags(t *testing.T) {
	const script = `C:\剧本\我的 剧本.ktr`
	// Windows file association activation supplies the path as one argv entry.
	if got, err := parseLaunchOptions([]string{script}); err != nil || got.path != script {
		t.Fatalf("file association launch = %+v, %v", got, err)
	}
	want := launchOptions{path: script, theme: mygo.ThemeLight, snapshot: true}
	for _, args := range [][]string{
		{script, "--theme=light", "--snapshot"},
		{"--snapshot", script, "-theme", "light"},
	} {
		got, err := parseLaunchOptions(args)
		if err != nil || got != want {
			t.Errorf("parseLaunchOptions(%q) = %+v, %v; want %+v", args, got, err, want)
		}
	}

	wantLiteral := launchOptions{path: "--snapshot.ktr", theme: mygo.ThemeDark}
	got, err := parseLaunchOptions([]string{"--theme=dark", "--", "--snapshot.ktr"})
	if err != nil || got != wantLiteral {
		t.Errorf("launch options for a path after -- = %+v, %v; want %+v", got, err, wantLiteral)
	}
	if _, err := parseLaunchOptions([]string{"first.ktr", "--theme=light", "second.ktr"}); err == nil || err.Error() != messages().CliSingleSource() {
		t.Errorf("launch error for two paths = %v", err)
	}
}

func writeTestScript(t *testing.T, path, text string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}
