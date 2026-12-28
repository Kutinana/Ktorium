package main

import (
	"bytes"
	"image"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func openAssetTestMenu(t *testing.T, tt *ui.Tester, id string) {
	t.Helper()
	r, ok := tt.Find(id)
	if !ok {
		t.Fatal("missing asset", id, tt.Texts())
	}
	tt.Move(r.X+r.W/2, r.Y+r.H/2)
	clickOverview(t, tt, "…")
	clickOverview(t, tt, tr("assetsEdit"))
	tt.Frame()
}

func setAssetName(t *testing.T, tt *ui.Tester, name string) {
	t.Helper()
	clickOverview(t, tt, tr("assetsEditID"))
	tt.Command("selectAll")
	tt.Type(name)
	tt.Frame()
}

func TestAssetVersionFollowsMovedFileNotReusedName(t *testing.T) {
	base := t.TempDir()
	path := writeOverviewFile(t, base, "original.png", "first")
	v, ok := readAssetVersion(path)
	if !ok {
		t.Fatal("could not snapshot asset")
	}
	moved := filepath.Join(base, "moved.png")
	if err := os.Rename(path, moved); err != nil {
		t.Fatal(err)
	}
	// Reusing the name, size and timestamp must not fool identity checks.
	writeOverviewFile(t, base, "original.png", "other")
	if err := os.Chtimes(path, v.file.modified, v.file.modified); err != nil {
		t.Fatal(err)
	}
	if v.current() {
		t.Fatal("accepted a different file at the old path")
	}
	v.file.path = moved
	if !v.current() {
		t.Fatal("lost the original file identity after moving it")
	}
}

func TestAssetEditorRenameReferencesAndHistory(t *testing.T) {
	const source = "@speaker p: en=Hero\n  .portrait(id='face', side=right)\n#.bg(face)\np: Hello .portrait(face.png, left) // .portrait(face)\n: face"
	a, tt := openTestLab(t, source, 1100)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	base := filepath.Dir(a.doc.Path)
	old := writeOverviewFile(t, base, "portraits/face.png", "portrait")
	bg := writeOverviewFile(t, base, "backgrounds/face.png", "background")
	taken := writeOverviewFile(t, base, "portraits/other.jpg", "other")
	a.openSettingsPage("assets", "")
	waitAssetScan(t, a, tt)
	clickOverview(t, tt, tr("assetsPortrait"))
	openAssetTestMenu(t, tt, "face")
	if !a.files.transfer.open || a.files.transfer.edit == nil {
		t.Fatal("no editor", tt.Texts())
	}
	setAssetName(t, tt, "other")
	clickOverview(t, tt, tr("commandFileSave"))
	if a.files.transfer.problem != messages().ImportIDConflict("other") || readOverviewFile(t, taken) != "other" {
		t.Fatal("collision", a.files.transfer.problem, tt.Texts())
	}
	setAssetName(t, tt, "new face")
	tt.Key(0, ui.KeyEnter)
	waitAssetScan(t, a, tt)
	if a.files.transfer.open || !a.settingsPage.open {
		t.Fatal("save should return to assets", tt.Texts(), a.files.transfer.problem)
	}
	next := filepath.Join(base, "portraits/new face.png")
	if readOverviewFile(t, next) != "portrait" || readOverviewFile(t, bg) != "background" {
		t.Fatal("wrong file renamed")
	}
	expected := strings.Replace(source, "id='face'", "id='new face'", 1)
	expected = strings.Replace(expected, "face.png", `"new face.png"`, 1)
	requireSource(t, a, expected)
	e := a.doc.Editor
	if !e.Undo() || readOverviewFile(t, old) != "portrait" {
		t.Fatal("file undo failed")
	}
	requireSource(t, a, source)
	if !e.Redo() || readOverviewFile(t, next) != "portrait" {
		t.Fatal("file redo failed")
	}
	requireSource(t, a, expected)
	writeOverviewFile(t, base, "portraits/face.png", "later import")
	if e.Undo() || readOverviewFile(t, old) != "later import" || readOverviewFile(t, next) != "portrait" {
		t.Fatal("undo overwrote a different file")
	}
	requireSource(t, a, expected)
}

func assetTestTrash(t *testing.T, a *lab) {
	t.Helper()
	a.assetBrowser.trashItem = func(src string) (string, error) {
		dst := filepath.Join(t.TempDir(), filepath.Base(src))
		return dst, os.Rename(src, dst)
	}
}

func TestAssetEditorReplacePreviewAndUndo(t *testing.T) {
	for _, ext := range []string{".png", ".jpg"} {
		t.Run(ext, func(t *testing.T) {
			source := "#.bg(folder/sky)\n#.bg(id='folder/sky" + ext + "')\n: Test"
			a, tt := openTestLab(t, source, 1100)
			tt.SetPreferences(ui.Preferences{ReduceMotion: true})
			base := filepath.Dir(a.doc.Path)
			old := writeOverviewFile(t, base, "backgrounds/folder/sky"+ext, "original")
			var buf bytes.Buffer
			if err := png.Encode(&buf, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
				t.Fatal(err)
			}
			picked := writeOverviewFile(t, t.TempDir(), "replacement.png", buf.String())
			dialogs := &testFileDialogs{openPath: picked}
			a.files.dialogs = dialogs
			assetTestTrash(t, a)
			a.openSettingsPage("assets", "")
			waitAssetScan(t, a, tt)
			openAssetTestMenu(t, tt, "folder/sky")
			clickOverview(t, tt, tr("assetsReplaceFile"))
			if a.files.transfer.rows[0].Path != picked || readOverviewFile(t, old) != "original" {
				t.Fatal("replacement must be staged")
			}
			clickOverview(t, tt, tr("assetsKeepOriginal"))
			if a.files.transfer.rows[0].Path != old {
				t.Fatal("reset failed")
			}
			clickOverview(t, tt, tr("assetsReplaceFile"))
			clickOverview(t, tt, tr("commandFileSave"))
			waitTransfer(t, a, tt)
			waitAssetScan(t, a, tt)
			if a.files.transfer.open {
				t.Fatal(a.files.transfer.problem, tt.Texts())
			}
			dst := filepath.Join(base, "backgrounds/folder/sky.png")
			if readOverviewFile(t, dst) != buf.String() || readOverviewFile(t, picked) != buf.String() {
				t.Fatal("incorrect replacement")
			}
			requireSource(t, a, strings.Replace(source, ext, ".png", 1))
			if len(a.files.toast.Actions) != 1 {
				t.Fatal("did not offer undo")
			}
			a.files.toast.Actions[0].Run()
			if got := a.files.toast.Text; got != tr("assetsEditRestored") {
				t.Fatalf("replacement undo failed: %s", got)
			}
			if readOverviewFile(t, old) != "original" {
				t.Fatal("did not restore original")
			}
			requireSource(t, a, source)
			if !a.doc.Editor.Redo() || readOverviewFile(t, dst) != buf.String() {
				t.Fatal("format change redo failed", a.files.toast.Text)
			}
		})
	}
}

func TestAssetEditorSingleDeleteAndCancel(t *testing.T) {
	const source = "#.playBgm(track=echo)\n: Test"
	a, tt := openTestLab(t, source, 1100)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	base := filepath.Dir(a.doc.Path)
	file := writeOverviewFile(t, base, "bgm/echo.wav", "sound")
	assetTestTrash(t, a)
	a.openSettingsPage("assets", "")
	waitAssetScan(t, a, tt)
	clickOverview(t, tt, tr("assetsAudio"))
	clickOverview(t, tt, tr("assetsManageFolders"))
	clickOverview(t, tt, "echo")
	clickOverview(t, tt, tr("assetsEditShort"))
	clickOverview(t, tt, tr("assetsDelete"))
	clickOverview(t, tt, tr("settingsCancel"))
	if !a.files.transfer.open || readOverviewFile(t, file) != "sound" {
		t.Fatal("cancel did not return to editing")
	}
	clickOverview(t, tt, tr("assetsDelete"))
	clickOverview(t, tt, tr("assetsTrash"))
	waitAssetScan(t, a, tt)
	if _, err := os.Stat(file); !os.IsNotExist(err) || len(a.files.toast.Actions) != 1 {
		t.Fatal("delete did not move file to trash", tt.Texts())
	}
	a.files.toast.Actions[0].Run()
	if readOverviewFile(t, file) != "sound" {
		t.Fatal("single delete undo failed")
	}
	requireSource(t, a, source)
}

func TestAssetEditorKeyboardAudioRename(t *testing.T) {
	const source = "#.playBgm(volume=0.5, track='echo')\n#.playSe(echo)\n#.playAmbience(echo)\n: Test"
	a, tt := openTestLab(t, source, 1100)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	base := filepath.Dir(a.doc.Path)
	writeOverviewFile(t, base, "bgm/echo.wav", "music")
	sound := writeOverviewFile(t, base, "se/echo.wav", "sound")
	a.openSettingsPage("assets", "")
	waitAssetScan(t, a, tt)
	clickOverview(t, tt, tr("assetsAudio"))
	clickOverview(t, tt, tr("assetsSearch"))
	tt.Key(0, ui.KeyDown)
	tt.Key(0, ui.KeyF2)
	tt.Frame()
	if !a.files.transfer.open || a.files.transfer.edit.file.folder != "bgm" || !tt.HasText(tr("assetsListen")) {
		t.Fatal("F2 did not open audio editor", tt.Texts())
	}
	if !tt.Focused(messages().ImportIDFor("echo")) {
		t.Fatal("the browser stole keyboard focus from the audio ID field")
	}
	tt.Command("selectAll")
	tt.Type("night")
	tt.Frame()
	clickOverview(t, tt, tr("commandFileSave"))
	waitAssetScan(t, a, tt)
	requireSource(t, a, "#.playBgm(volume=0.5, track='night')\n#.playSe(echo)\n#.playAmbience(night)\n: Test")
	if readOverviewFile(t, sound) != "sound" || readOverviewFile(t, filepath.Join(base, "bgm/night.wav")) != "music" {
		t.Fatal("audio rename chose the wrong file")
	}
}

func TestAssetEditorRejectsInvalidStaleAndCancelledChanges(t *testing.T) {
	const source = "#.bg(sky)\n: Test"
	a, tt := openTestLab(t, source, 1100)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	base := filepath.Dir(a.doc.Path)
	file := writeOverviewFile(t, base, "backgrounds/sky.png", "original")
	a.openSettingsPage("assets", "")
	waitAssetScan(t, a, tt)
	openAssetTestMenu(t, tt, "sky")
	d := &a.files.transfer
	setAssetName(t, tt, "../bad")
	clickOverview(t, tt, tr("commandFileSave"))
	if d.problem != tr("assetsEditInvalid") {
		t.Fatal("accepted relative path", d.problem)
	}
	tt.Key(0, ui.KeyEscape)
	tt.Frame()
	if d.open || !a.settingsPage.open || readOverviewFile(t, file) != "original" {
		t.Fatal("cancel changed asset or closed browser")
	}
	openAssetTestMenu(t, tt, "sky")
	dialogs := &testFileDialogs{openPath: writeOverviewFile(t, t.TempDir(), "wrong.mp3", "wrong")}
	a.files.dialogs = dialogs
	clickOverview(t, tt, tr("assetsReplaceFile"))
	if d.problem != tr("assetsEditFormat") || d.rows[0].Path != file {
		t.Fatal("accepted audio in image category")
	}
	dialogs.openPath = writeOverviewFile(t, t.TempDir(), "corrupt.png", "broken")
	clickOverview(t, tt, tr("assetsReplaceFile"))
	clickOverview(t, tt, tr("commandFileSave"))
	waitTransfer(t, a, tt)
	if d.problem == "" || !d.open || readOverviewFile(t, file) != "original" {
		t.Fatal("corrupt replacement changed original")
	}
	if files, _ := os.ReadDir(filepath.Dir(file)); len(files) != 1 {
		t.Fatal("abandoned staged files", files)
	}
	clickOverview(t, tt, tr("assetsKeepOriginal"))
	setAssetName(t, tt, "new")
	writeOverviewFile(t, base, "backgrounds/sky.png", "external change")
	clickOverview(t, tt, tr("commandFileSave"))
	if d.problem != tr("assetsEditStale") || readOverviewFile(t, file) != "external change" {
		t.Fatal("overwrote changed asset", d.problem)
	}
	requireSource(t, a, source)
}

func TestAssetEditorReplacementCannotRedirectBareID(t *testing.T) {
	const script = "#.bg(sky)\n: Test"
	a, tt := openTestLab(t, script, 1100)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	base := filepath.Dir(a.doc.Path)
	old := writeOverviewFile(t, base, "backgrounds/sky.webp", "first")
	other := writeOverviewFile(t, base, "backgrounds/sky.png", "second")
	a.openSettingsPage("assets", "")
	waitAssetScan(t, a, tt)
	openAssetTestMenu(t, tt, "sky")
	temp, ok := readAssetVersion(writeOverviewFile(t, base, "backgrounds/.test", "replacement"))
	if !ok {
		t.Fatal("missing staging file")
	}
	// With the WEBP removed, PNG wins lookup before JPG.
	a.commitAssetEdit(a.files.transfer.edit, filepath.Join(base, "backgrounds/sky.jpg"), temp)
	if a.files.transfer.problem != messages().ImportIDConflict("sky") || readOverviewFile(t, old) != "first" || readOverviewFile(t, other) != "second" {
		t.Fatal("replacement redirected sky")
	}
	requireSource(t, a, script)
}

func TestAssetEditorFailedTrashPreservesOriginal(t *testing.T) {
	base := t.TempDir()
	old, _ := readAssetVersion(writeOverviewFile(t, base, "old.png", "original"))
	next, _ := readAssetVersion(writeOverviewFile(t, base, ".staged", "new"))
	for _, target := range []string{old.file.path, filepath.Join(base, "new.png")} {
		change := assetChange{base: base, active: old, alternate: next, target: target}
		err := change.swap(func(string) (string, error) { return "", os.ErrPermission })
		files, _ := os.ReadDir(base)
		if err == nil || !old.current() || !next.current() || len(files) != 2 {
			t.Fatal("trash failure left a partial edit", err, files)
		}
	}
}
