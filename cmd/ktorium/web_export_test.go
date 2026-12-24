package main

import (
	"bytes"
	"image"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
	"ktorium/internal/project"
)

func waitForWebExport(t *testing.T, tt *ui.Tester, ready func() bool) {
	t.Helper()
	deadline := time.Now().Add(8 * time.Second)
	for !ready() && time.Now().Before(deadline) {
		time.Sleep(10 * time.Millisecond)
		tt.Frame()
	}
	if !ready() {
		t.Fatalf("export did not reach expected state; visible text: %v", tt.Texts())
	}
	tt.Frame()
}

func TestWebExportWizardCoverOutputAndPreviewLifetime(t *testing.T) {
	a, tt := openTestLab(t, "@defaultLang: en\n: Welcome to the story.", 1120)
	t.Cleanup(a.closePreview)
	t.Cleanup(a.webExport.browser.Close)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	project := a.projectContext().root()
	var pngData bytes.Buffer
	if err := png.Encode(&pngData, image.NewRGBA(image.Rect(0, 0, 60, 30))); err != nil {
		t.Fatal(err)
	}
	cover := filepath.Join(t.TempDir(), "cover.png")
	if err := os.WriteFile(cover, pngData.Bytes(), 0644); err != nil {
		t.Fatal(err)
	}
	parent := t.TempDir()
	if err := os.Mkdir(filepath.Join(parent, "script-H5"), 0755); err != nil {
		t.Fatal(err)
	}
	a.files.location = filepath.Join(t.TempDir(), "state.json")
	dialogs := &testFileDialogs{openPath: cover}
	a.files.dialogs = dialogs
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("click %q: %v; visible text: %v", label, err, tt.Texts())
		}
		tt.Frame()
	}
	a.exportWeb()
	d := &a.webExport.dialog
	tt.Frame()
	waitForWebExport(t, tt, func() bool { return d.check == nil })
	if d.checkError != nil || len(d.blockers) != 0 || !tt.HasText("✓  "+tr("webExportCheckPassed")) ||
		d.plan.AssetCount != 0 {
		t.Fatalf("unexpected preflight: %v %+v %+v; visible text: %v", d.checkError, d.blockers, d.plan, tt.Texts())
	}
	if panel, found := tt.AccessByRole(ui.RoleDialog, ""); !found || panel.Bounds.W != 600 || panel.Bounds.H > 560 {
		t.Fatalf("wrong wizard dimensions: %+v", panel.Bounds)
	}
	if _, err := os.Stat(filepath.Join(project, "ktory.export.json")); !os.IsNotExist(err) {
		t.Fatalf("preflight touched the project export settings: %v", err)
	}
	click(tr("webExportNext"))
	if d.step != webAppearance {
		t.Fatalf("next went to step %d", d.step)
	}
	click(tr("webExportStepCheck"))
	if d.step != webCheck {
		t.Fatal("completed step did not support navigation")
	}
	click(tr("webExportNext"))
	click("4:3")
	click(tr("webExportThemePaper"))
	click(tr("webExportCover"))
	waitForWebExport(t, tt, func() bool { return d.cover == nil })
	if len(dialogs.openCalls) != 1 || dialogs.openCalls[0].Directory || len(dialogs.openCalls[0].Filters) != 1 {
		t.Fatalf("cover slot did not open the system image picker: %+v", dialogs.openCalls)
	}
	click(tr("webExportCoverClear"))
	if d.options.Cover != "" || d.coverImage != nil {
		t.Fatal("Clear did not restore the empty cover slot")
	}
	click(tr("webExportCover"))
	waitForWebExport(t, tt, func() bool { return d.cover == nil })
	if d.coverImage == nil || d.options.Cover != cover || d.aspect != 2 || d.options.Theme != "warm-paper" {
		t.Fatalf("appearance selection was not applied: %+v", d.options)
	}
	click(tr("webExportNext"))
	waitForWebExport(t, tt, func() bool { return d.step == webOutput })
	if d.plan.AssetCount != 1 {
		t.Fatalf("selected cover missing from output estimate: %+v", d.plan)
	}
	dialogs.openPath = parent
	click(tr("webExportChangeFolder"))
	state, err := loadFileState(a.files.location)
	if err != nil || state.LastWebExportDir != parent || !tt.HasText(filepath.Join(parent, "script-H5-2")+string(filepath.Separator)) {
		t.Fatalf("output folder was not saved or collision not displayed: parent=%q err=%v, text=%v", state.LastWebExportDir, err, tt.Texts())
	}
	click(tr("webExportStart"))
	waitForWebExport(t, tt, func() bool { return d.step == webFinished })
	if filepath.Base(d.result.Path) != "script-H5-2" {
		t.Fatalf("unexpected output: %+v", d.result)
	}
	if exported, err := os.ReadFile(filepath.Join(d.result.Path, "cover.png")); err != nil || !bytes.Equal(exported, pngData.Bytes()) {
		t.Fatalf("external cover did not make it into the export: %v", err)
	}
	tt.SetSize(820, 448)
	tt.Frame()
	if panel, found := tt.AccessByRole(ui.RoleDialog, ""); !found || panel.Bounds.H > 384.5 ||
		panel.Bounds.Y < 31.5 || panel.Bounds.Y+panel.Bounds.H > 416.5 {
		t.Fatalf("short-window wizard did not stay centered with a 32px margin: %+v", panel.Bounds)
	}
	// Start the same service as the Play action without opening the user's browser.
	address, err := a.webExport.browser.Open(d.result.Path)
	if err != nil {
		t.Fatal(err)
	}
	a.webExport.previewPath, a.webExport.previewURL = d.result.Path, address
	tt.Frame()
	click(tr("webExportDone"))
	if d.open || !tt.HasText(tr("webExportPreviewRunning")) {
		t.Fatalf("closing the wizard lost the preview status: %v", tt.Texts())
	}
	res, err := http.Get(address)
	if err != nil {
		t.Fatal(err)
	}
	_ = res.Body.Close()
	if res.StatusCode != http.StatusOK {
		t.Fatalf("preview returned %d after closing the dialog", res.StatusCode)
	}
	if reopened, err := a.webExport.browser.Open(d.result.Path); err != nil || reopened != address {
		t.Fatalf("preview address changed when reopened: %q (%v)", reopened, err)
	}
	click(tr("webExportPreviewStop"))
	if a.webExport.previewURL != "" || tt.HasText(tr("webExportPreviewRunning")) {
		t.Fatal("stopping preview left its status active")
	}
}

func TestWebExportWizardRechecksBlockingScript(t *testing.T) {
	a, tt := openTestLab(t, "-> missing", 860)
	t.Cleanup(a.closePreview)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.exportWeb()
	d := &a.webExport.dialog
	waitForWebExport(t, tt, func() bool { return d.check == nil })
	if len(d.blockers) == 0 || !tt.HasText(d.scriptName+":1") || !tt.HasText(tr("webExportRecheck")) {
		t.Fatalf("missing blocking diagnostic: %+v (%v), %v", d.blockers, d.checkError, tt.Texts())
	}
	if err := tt.Click(tr("webExportNext")); err == nil {
		tt.Frame()
	}
	if d.step != webCheck {
		t.Fatal("blocking script could advance")
	}
	source := a.doc.Editor.Text
	if !a.doc.Editor.ReplaceSearchText(source, []ktory.TextRange{{Start: 0, End: len(source)}}, ": Ready.") {
		t.Fatal("could not replace the blocking script")
	}
	if err := tt.Click(tr("webExportRecheck")); err != nil {
		t.Fatal(err)
	}
	waitForWebExport(t, tt, func() bool { return d.check == nil })
	if len(d.blockers) > 0 || d.checkError != nil || !tt.HasText("✓  "+tr("webExportCheckPassed")) {
		t.Fatalf("recheck ignored the current script: %+v, %v", d.blockers, d.checkError)
	}
}

func TestWebExportWizardProjectTitleAndFreshFileCheck(t *testing.T) {
	a, tt := openTestLab(t, ": Opening.\n=> chapters/shop.ktr#market", 1120)
	t.Cleanup(a.closePreview)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	root := filepath.Dir(a.doc.Path)
	header := `@entry: script.ktr
@defaultLang: ja
@title: ja="燐光" | en="Phosphorescence"`
	if err := os.WriteFile(filepath.Join(root, "_project.ktr"), []byte(header), 0644); err != nil {
		t.Fatal(err)
	}
	workspace, err := project.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	a.project.workspace = workspace
	a.exportWeb()
	d := &a.webExport.dialog
	waitForWebExport(t, tt, func() bool { return d.check == nil })
	if len(d.blockers) == 0 || d.blockers[0].Params.Path != "script.ktr" || d.blockers[0].Line != 2 {
		t.Fatalf("cross-file diagnostic did not locate its source: %+v (%v)", d.blockers, d.checkError)
	}
	chapter := filepath.Join(root, "chapters/shop.ktr")
	if err := os.Mkdir(filepath.Dir(chapter), 0755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(chapter, []byte("=== market ===\n  : Arrived.\n  -> return"), 0644); err != nil {
		t.Fatal(err)
	}
	// Rechecking reads from disk independently of the project sidebar index.
	a.checkWebExport()
	waitForWebExport(t, tt, func() bool { return d.check == nil })
	analysis := d.options.Analysis
	if d.checkError != nil || len(d.blockers) != 0 || analysis.EntryPath != "script.ktr" ||
		webScriptCount(analysis.Files) != 2 || d.title != "燐光" || analysis.Titles["en"] != "Phosphorescence" {
		t.Fatalf("wrong project preflight: %+v %v %+v title=%q", analysis, d.checkError, d.blockers, d.title)
	}
}

func TestWebExportWizardZipToggleAndFinishedOutput(t *testing.T) {
	a, tt := openTestLab(t, "@defaultLang: en\n: Hello zip.", 1120)
	t.Cleanup(a.closePreview)
	t.Cleanup(a.webExport.browser.Close)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})

	parent := t.TempDir()
	if err := os.WriteFile(filepath.Join(parent, "script-H5.zip"), []byte("existing zip"), 0644); err != nil {
		t.Fatal(err)
	}
	a.files.location = filepath.Join(t.TempDir(), "state.json")
	a.files.dialogs = &testFileDialogs{openPath: parent}
	click := func(label string) {
		t.Helper()
		if err := tt.Click(label); err != nil {
			t.Fatalf("click %q: %v; visible text: %v", label, err, tt.Texts())
		}
		tt.Frame()
	}

	a.exportWeb()
	d := &a.webExport.dialog
	tt.Frame()
	waitForWebExport(t, tt, func() bool { return d.check == nil })
	if !d.options.CreateZip {
		t.Fatal("CreateZip should default to true")
	}
	click(tr("webExportNext"))
	click(tr("webExportNext"))
	waitForWebExport(t, tt, func() bool { return d.step == webOutput })
	click(tr("webExportChangeFolder"))

	wantZip := filepath.Join(parent, "script-H5-2.zip")
	if !tt.HasText(speakerMessage("webExportZipPreview", map[string]any{"path": wantZip})) {
		t.Fatalf("missing sibling zip preview %q in %v", wantZip, tt.Texts())
	}

	// Toggling ZIP off hides the .zip preview and lets script-H5 folder be used.
	click(tr("webExportCreateZip"))
	if d.options.CreateZip {
		t.Fatal("clicking ZIP checkbox did not disable CreateZip")
	}
	if tt.HasText(speakerMessage("webExportZipPreview", map[string]any{"path": wantZip})) ||
		!tt.HasText(filepath.Join(parent, "script-H5")+string(filepath.Separator)) {
		t.Fatalf("disabling CreateZip did not update preview: %v", tt.Texts())
	}

	// Re-enable ZIP and run export.
	click(tr("webExportCreateZip"))
	if !d.options.CreateZip {
		t.Fatal("clicking ZIP checkbox again did not re-enable CreateZip")
	}
	click(tr("webExportStart"))
	waitForWebExport(t, tt, func() bool { return d.step == webFinished })
	if d.result.ZipPath != wantZip || d.result.ZipBytes <= 0 {
		t.Fatalf("unexpected zip result: %+v", d.result)
	}
	if !tt.HasText(tr("webExportRevealZip")) ||
		!tt.HasText(speakerMessage("webExportFinishedZip", map[string]any{"name": "script-H5-2.zip", "size": webSize(d.result.ZipBytes)})) ||
		!tt.HasText(speakerMessage("webExportUsagePublish", map[string]any{"name": "script-H5-2", "zip": "script-H5-2.zip"})) {
		t.Fatalf("Step 4 missing zip filename, Reveal ZIP button, or publish copy: %v", tt.Texts())
	}

	// Also verify folder-only Step 4 output when CreateZip is toggled off.
	click(tr("webExportBack"))
	click(tr("webExportCreateZip"))
	click(tr("webExportStart"))
	waitForWebExport(t, tt, func() bool { return d.step == webFinished })
	if d.result.ZipPath != "" || tt.HasText(tr("webExportRevealZip")) ||
		!tt.HasText(speakerMessage("webExportUsagePublishFolder", map[string]any{"name": "script-H5"})) {
		t.Fatalf("folder-only export showed zip UI or wrong publish copy: result=%+v texts=%v", d.result, tt.Texts())
	}
}
