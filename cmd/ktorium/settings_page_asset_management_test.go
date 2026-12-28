package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
)

func TestAssetAddTileOpensContextualImporter(t *testing.T) {
	a, tt := openTestLab(t, ": text", 1100)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	base := filepath.Dir(a.doc.Path)
	path := writeOverviewFile(t, t.TempDir(), "new.png", "")
	dialogs := &testFileDialogs{openPath: path}
	a.files.dialogs = dialogs
	writeOverviewFile(t, base, "backgrounds/old.png", "")
	a.openSettingsPage("assets", "")
	waitAssetScan(t, a, tt)
	add := settingsButtonBounds(t, tt, tr("assetsAdd"))
	old := settingsButtonBounds(t, tt, "old")
	if add.X >= old.X || add.Y != old.Y {
		t.Fatalf("add tile and first image not aligned: %+v / %+v", add, old)
	}
	clickOverview(t, tt, tr("assetsPortrait"))
	clickOverview(t, tt, tr("assetsAdd"))
	waitTransfer(t, a, tt)
	if len(dialogs.openCalls) != 1 || !dialogs.openCalls[0].Multiple || len(a.files.transfer.rows) != 1 || a.files.transfer.rows[0].Kind != "portrait" {
		t.Fatal("empty portrait grid did not open the portrait importer", tt.Texts())
	}
}

func TestAssetManagementMultiSelectTrashAndUndo(t *testing.T) {
	const script = "#.bg(sea)\n: words"
	a, tt := openTestLab(t, script, 1100)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	base := filepath.Dir(a.doc.Path)
	sea := writeOverviewFile(t, base, "backgrounds/sea.png", "sea")
	sky := writeOverviewFile(t, base, "backgrounds/sky.png", "sky")
	keep := writeOverviewFile(t, base, "backgrounds/tree.png", "keep")
	writeOverviewFile(t, base, "bgm/song.wav", "audio")
	trash := t.TempDir()
	a.assetBrowser.trashItem = func(path string) (string, error) {
		dst := filepath.Join(trash, filepath.Base(path))
		return dst, os.Rename(path, dst)
	}
	a.openSettingsPage("assets", "")
	waitAssetScan(t, a, tt)
	clickOverview(t, tt, tr("assetsManageFolders"))
	clickOverview(t, tt, tr("assetsSearch"))
	tt.Key(0, ui.KeyDown)
	if !tt.Focused("sea") {
		t.Fatal("management skipped its first file")
	}
	tt.Key(0, ui.KeySpace)
	clickOverview(t, tt, "sky")
	if len(a.settingsPage.assetSelection) != 2 || a.assetBrowser.audioOpen != nil {
		t.Fatal("selecting inserted or played a file")
	}
	requireSource(t, a, script)
	clickOverview(t, tt, counted("assetsRemoveSelected", 2))
	if a.files.confirm == nil || !strings.Contains(a.files.confirm.Detail, counted("assetsTrashUsed", 1)) {
		t.Fatal("did not warn about the referenced file")
	}
	clickOverview(t, tt, tr("settingsCancel"))
	if readOverviewFile(t, sea) != "sea" || len(a.settingsPage.assetSelection) != 2 {
		t.Fatal("cancel discarded selection or file")
	}
	clickOverview(t, tt, counted("assetsRemoveSelected", 2))
	clickOverview(t, tt, tr("assetsTrash"))
	waitAssetScan(t, a, tt)
	if _, err := os.Stat(sea); !os.IsNotExist(err) || readOverviewFile(t, keep) != "keep" || len(a.assetBrowser.pages["background"]) != 1 || len(a.files.toast.Actions) != 1 {
		t.Fatal("deletion did not refresh the correct files", tt.Texts())
	}
	writeOverviewFile(t, base, "backgrounds/sky.png", "new")
	a.files.toast.Actions[0].Run()
	waitAssetScan(t, a, tt)
	if readOverviewFile(t, sea) != "sea" || readOverviewFile(t, sky) != "new" || readOverviewFile(t, filepath.Join(trash, "sky.png")) != "sky" {
		t.Fatal("restore must not overwrite a later import")
	}
	clickOverview(t, tt, tr("assetsSelectAll"))
	if len(a.settingsPage.assetSelection) != 3 {
		t.Fatal("select all failed")
	}
	clickOverview(t, tt, tr("assetsAudio"))
	if len(a.settingsPage.assetSelection) != 0 {
		t.Fatal("selection leaked between categories")
	}
	clickOverview(t, tt, "song")
	if len(a.settingsPage.assetSelection) != 1 || a.assetBrowser.audioOpen != nil {
		t.Fatal("management played audio")
	}
	clickOverview(t, tt, tr("assetsManageFolders"))
	if len(a.settingsPage.assetSelection) != 0 {
		t.Fatal("selection persisted after leaving management")
	}
	requireSource(t, a, script)
}

func TestAssetTrashRejectsExternalAndChangedFiles(t *testing.T) {
	a, _ := openTestLab(t, ": text", 1100)
	base := filepath.Dir(a.doc.Path)
	outside := existingStageFile(writeOverviewFile(t, t.TempDir(), "outside.png", "external"))
	old := existingStageFile(writeOverviewFile(t, base, "backgrounds/changed.png", "old"))
	writeOverviewFile(t, base, "backgrounds/changed.png", "replacement")
	a.assetBrowser.trashItem = func(path string) (string, error) { t.Fatalf("unexpected trash call %s", path); return "", nil }
	a.trashAssets(base, []stageFile{outside, old})
	if len(a.files.toast.Actions) != 0 {
		t.Fatal("undo offered for failed removal")
	}
}

func TestAssetManagementSelectAllHonorsFilter(t *testing.T) {
	a, tt := openTestLab(t, "#.bg(sea)\n: text", 1100)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	base := filepath.Dir(a.doc.Path)
	writeOverviewFile(t, base, "backgrounds/sea.png", "sea")
	sky := writeOverviewFile(t, base, "backgrounds/sky.png", "sky")
	a.openSettingsPage("assets", "")
	waitAssetScan(t, a, tt)
	clickOverview(t, tt, tr("assetsAll"))
	clickOverview(t, tt, tr("assetsUnused"))
	clickOverview(t, tt, tr("assetsManageFolders"))
	clickOverview(t, tt, tr("assetsSelectAll"))
	if len(a.settingsPage.assetSelection) != 1 || a.settingsPage.assetSelection[sky].path != sky {
		t.Fatal("select all included hidden assets")
	}
	clickOverview(t, tt, tr("assetsUnused"))
	clickOverview(t, tt, tr("assetsAll"))
	if len(a.settingsPage.assetSelection) != 0 {
		t.Fatal("filter change kept old selection")
	}
}
