package main

import (
	"path/filepath"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
)

func TestSyncScriptOverviewNonBlockingAndAppliesAfterInvalidation(t *testing.T) {
	a, tt := openTestLab(t, "#.bg(sea)\n: text", 1000)
	t.Cleanup(a.closePreview)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	base := filepath.Dir(a.doc.Path)
	writeOverviewFile(t, base, "backgrounds/sea.png", "")

	started := make(chan struct{}, 4)
	release := make(chan struct{})
	var calls atomic.Int32
	a.assetBrowser.runScan = func(text, dir string, config *stageConfig, includePages bool) (scriptReferences, map[string][]scriptAsset) {
		calls.Add(1)
		started <- struct{}{}
		<-release
		refs := collectScriptReferencesFromText(text, dir, config)
		var pages map[string][]scriptAsset
		if includePages {
			pages = scanScriptAssets(dir, config, refs)
		}
		return refs, pages
	}

	a.openSettingsPage("assets", "")
	start := time.Now()
	tt.Frame()
	if elapsed := time.Since(start); elapsed > 200*time.Millisecond {
		t.Fatalf("syncScriptOverview blocked UI thread for %v", elapsed)
	}
	select {
	case <-started:
	case <-time.After(2 * time.Second):
		t.Fatal("background asset scan did not start")
	}
	if a.assetBrowser.scan == nil {
		t.Fatal("expected in-flight asset scan channel")
	}
	if len(a.assetBrowser.pages["background"]) != 0 {
		t.Fatalf("pages populated before worker finished: %+v", a.assetBrowser.pages)
	}

	// Single-flight: subsequent UI frames while in flight must not spawn a second worker.
	tt.Frame()
	tt.Frame()
	if got := calls.Load(); got != 1 {
		t.Fatalf("expected single-flight worker count 1, got %d", got)
	}

	close(release)
	waitAssetScan(t, a, tt)
	if len(a.assetBrowser.pages["background"]) != 1 || a.assetBrowser.pages["background"][0].id != "sea" {
		t.Fatalf("refreshed pages not applied after invalidation: %+v", a.assetBrowser.pages)
	}
	if !tt.HasText("sea") {
		t.Fatalf("UI did not display refreshed asset after invalidation: %v", tt.Texts())
	}
}

func TestAssetScanDiscardsStaleSnapshotOnTextEdit(t *testing.T) {
	a, tt := openTestLab(t, "#.bg(old)\n: text", 1000)
	t.Cleanup(a.closePreview)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	base := filepath.Dir(a.doc.Path)
	writeOverviewFile(t, base, "backgrounds/old.png", "")
	writeOverviewFile(t, base, "backgrounds/new.png", "")

	firstStarted := make(chan struct{}, 1)
	releaseFirst := make(chan struct{})
	secondStarted := make(chan struct{}, 1)
	var calls atomic.Int32
	a.assetBrowser.runScan = func(text, dir string, config *stageConfig, includePages bool) (scriptReferences, map[string][]scriptAsset) {
		n := calls.Add(1)
		if n == 1 {
			firstStarted <- struct{}{}
			<-releaseFirst
		} else if n == 2 {
			secondStarted <- struct{}{}
		}
		refs := collectScriptReferencesFromText(text, dir, config)
		var pages map[string][]scriptAsset
		if includePages {
			pages = scanScriptAssets(dir, config, refs)
		}
		return refs, pages
	}

	a.openSettingsPage("assets", "")
	tt.Frame()
	select {
	case <-firstStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("first scan did not start")
	}

	// Edit script text while the first scan is in flight.
	e := a.doc.Editor
	e.ApplyScriptSettingsEdits(ktory.ScriptSettingsEdit{Start: 0, End: len("#.bg(old)"), Text: "#.bg(new)"})

	close(releaseFirst)
	// Drain the stale snapshot; it must be discarded and trigger a fresh follow-up scan.
	select {
	case <-secondStarted:
	case <-time.After(2 * time.Second):
		// Pump frames so drainAssetScan receives the stale result and schedules the second scan.
		deadline := time.Now().Add(2 * time.Second)
		for calls.Load() < 2 {
			if time.Now().After(deadline) {
				t.Fatalf("stale snapshot did not trigger a follow-up scan (calls=%d)", calls.Load())
			}
			time.Sleep(time.Millisecond)
			tt.Frame()
		}
	}
	waitAssetScan(t, a, tt)

	if a.assetBrowser.text != e.Text {
		t.Fatalf("browser text = %q, want %q", a.assetBrowser.text, e.Text)
	}
	if len(a.assetBrowser.references.assets) != 1 || a.assetBrowser.references.assets[0].resource.id != "new" {
		t.Fatalf("references did not reflect latest edit: %+v", a.assetBrowser.references.assets)
	}
}

func TestAssetScanDiscardsStaleSnapshotOnFolderRevisionChange(t *testing.T) {
	a, tt := openTestLab(t, ": text", 1000)
	t.Cleanup(a.closePreview)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	base := filepath.Dir(a.doc.Path)
	writeOverviewFile(t, base, "backgrounds/first.png", "")
	writeOverviewFile(t, base, "extra/second.png", "")

	firstStarted := make(chan struct{}, 1)
	releaseFirst := make(chan struct{})
	var calls atomic.Int32
	a.assetBrowser.runScan = func(text, dir string, config *stageConfig, includePages bool) (scriptReferences, map[string][]scriptAsset) {
		if calls.Add(1) == 1 {
			firstStarted <- struct{}{}
			<-releaseFirst
		}
		refs := collectScriptReferencesFromText(text, dir, config)
		var pages map[string][]scriptAsset
		if includePages {
			pages = scanScriptAssets(dir, config, refs)
		}
		return refs, pages
	}

	a.openSettingsPage("assets", "")
	tt.Frame()
	select {
	case <-firstStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("first scan did not start")
	}

	// Mutate stageConfig.Folders and bump folderRevision while scan 1 is in flight.
	a.stageConfig.Folders["background"] = append(a.stageConfig.Folders["background"], "extra")
	a.stageConfig.folderRevision++
	a.refreshAssetFolders()

	close(releaseFirst)
	deadline := time.Now().Add(2 * time.Second)
	for calls.Load() < 2 || a.assetBrowser.scan != nil {
		if time.Now().After(deadline) {
			t.Fatalf("folder revision change did not trigger a fresh scan (calls=%d, scan=%v)", calls.Load(), a.assetBrowser.scan != nil)
		}
		time.Sleep(time.Millisecond)
		tt.Frame()
	}
	tt.Frame()

	if a.assetBrowser.folderRevision != a.stageConfig.folderRevision {
		t.Fatalf("folderRevision = %d, want %d", a.assetBrowser.folderRevision, a.stageConfig.folderRevision)
	}
	bg := a.assetBrowser.pages["background"]
	if len(bg) != 2 || !slices.ContainsFunc(bg, func(item scriptAsset) bool { return item.id == "second" }) {
		t.Fatalf("updated folder assets missing after superseding stale scan: %+v", bg)
	}
}

func TestSyncProblemsUpdatesMissingAssetsAsyncDuringStagePoll(t *testing.T) {
	a, tt := openTestLab(t, "#.bg(sea)\n: text", 1050)
	t.Cleanup(a.closePreview)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	base := filepath.Dir(a.doc.Path)
	a.setStageMode(true)
	waitAssetScan(t, a, tt)

	_, warnings, _ := a.problems.counts()
	if warnings != 1 {
		t.Fatalf("expected 1 missing-asset warning initially, got %d (%+v)", warnings, a.problems.visible)
	}

	// Create the missing asset on disk and advance to the next 750ms Stage Preview poll.
	writeOverviewFile(t, base, "backgrounds/sea.png", "")
	tt.Advance(stagePoll)
	waitAssetScan(t, a, tt)

	_, warnings, _ = a.problems.counts()
	if warnings != 0 {
		t.Fatalf("expected missing-asset warning to clear after background poll, got %d (%+v)", warnings, a.problems.visible)
	}
}

func TestAssetPageInvalidatesStaleCardsOnRootSwitchWhileScanBlocked(t *testing.T) {
	oldDir := t.TempDir()
	newDir := t.TempDir()
	writeOverviewFile(t, oldDir, "backgrounds/OldPic.png", "")
	writeOverviewFile(t, newDir, "backgrounds/NewPic.png", "")

	a, tt := openTestLab(t, ": text", 1000)
	t.Cleanup(a.closePreview)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.doc.Path = filepath.Join(oldDir, "story.ktr")

	a.openSettingsPage("assets", "")
	waitAssetScan(t, a, tt)
	if !tt.HasText("OldPic") {
		t.Fatalf("expected OldPic card initially, got %v", tt.Texts())
	}
	oldAsset := a.assetBrowser.pages["background"][0]

	scanStarted := make(chan struct{}, 2)
	releaseScan := make(chan struct{})
	a.assetBrowser.runScan = func(text, dir string, config *stageConfig, includePages bool) (scriptReferences, map[string][]scriptAsset) {
		scanStarted <- struct{}{}
		<-releaseScan
		refs := collectScriptReferencesFromText(text, dir, config)
		var pages map[string][]scriptAsset
		if includePages {
			pages = scanScriptAssets(dir, config, refs)
		}
		return refs, pages
	}

	// Switch to a folder without OldPic and hold the replacement scan open.
	a.doc.Path = filepath.Join(newDir, "story.ktr")

	// Even clicking the old card before the next frame clears it must leave the document unchanged.
	_ = tt.Click("OldPic")
	if a.doc.Editor.Text != ": text" {
		t.Fatalf("stale card click mutated document: %q", a.doc.Editor.Text)
	}

	tt.Frame()
	select {
	case <-scanStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("replacement asset scan did not start")
	}
	if a.assetBrowser.scan == nil {
		t.Fatal("expected replacement scan to remain in flight")
	}
	if len(a.assetBrowser.pages) != 0 || tt.HasText("OldPic") {
		t.Fatalf("stale cards were not cleared immediately: pages=%+v texts=%v", a.assetBrowser.pages, tt.Texts())
	}
	if err := tt.Click("OldPic"); err == nil {
		t.Fatal("expected OldPic card to be absent while replacement scan is blocked")
	}
	a.insertAsset(oldAsset, assetPrimaryKind(oldAsset))
	if a.doc.Editor.Text != ": text" {
		t.Fatalf("direct insertion during mismatched snapshot mutated document: %q", a.doc.Editor.Text)
	}

	// Release the worker and verify the new folder's cards appear and insert normally.
	close(releaseScan)
	waitAssetScan(t, a, tt)
	if tt.HasText("OldPic") || !tt.HasText("NewPic") {
		t.Fatalf("expected only NewPic after scan completed, got %v", tt.Texts())
	}
	clickOverview(t, tt, "NewPic")
	if got := a.doc.Editor.Text; got != ": text\n#.bg(NewPic)" {
		t.Fatalf("clicking new card produced %q, want %q", got, ": text\n#.bg(NewPic)")
	}
}

func TestAssetPageInvalidatesStaleCardsOnEditorAndFolderRevisionChange(t *testing.T) {
	t.Run("editor", func(t *testing.T) {
		a, tt := openTestLab(t, ": first", 1000)
		t.Cleanup(a.closePreview)
		tt.SetPreferences(ui.Preferences{ReduceMotion: true})
		base := filepath.Dir(a.doc.Path)
		writeOverviewFile(t, base, "backgrounds/OldPic.png", "")

		a.openSettingsPage("assets", "")
		waitAssetScan(t, a, tt)
		if !tt.HasText("OldPic") {
			t.Fatalf("expected OldPic card initially, got %v", tt.Texts())
		}

		scanStarted := make(chan struct{}, 2)
		releaseScan := make(chan struct{})
		a.assetBrowser.runScan = func(text, dir string, config *stageConfig, includePages bool) (scriptReferences, map[string][]scriptAsset) {
			scanStarted <- struct{}{}
			<-releaseScan
			refs := collectScriptReferencesFromText(text, dir, config)
			var pages map[string][]scriptAsset
			if includePages {
				pages = scanScriptAssets(dir, config, refs)
			}
			return refs, pages
		}

		firstEditor := a.doc.Editor
		a.doc.Editor = ktory.NewEditor(": second")

		_ = tt.Click("OldPic")
		if firstEditor.Text != ": first" || a.doc.Editor.Text != ": second" {
			t.Fatalf("stale click after editor switch mutated text: first=%q second=%q", firstEditor.Text, a.doc.Editor.Text)
		}

		tt.Frame()
		select {
		case <-scanStarted:
		case <-time.After(2 * time.Second):
			t.Fatal("replacement scan did not start after editor switch")
		}
		if len(a.assetBrowser.pages) != 0 || tt.HasText("OldPic") {
			t.Fatalf("stale cards not cleared after editor switch: pages=%+v texts=%v", a.assetBrowser.pages, tt.Texts())
		}

		close(releaseScan)
		waitAssetScan(t, a, tt)
		clickOverview(t, tt, "OldPic")
		if got := a.doc.Editor.Text; got != ": second\n#.bg(OldPic)" {
			t.Fatalf("clicking refreshed card produced %q, want %q", got, ": second\n#.bg(OldPic)")
		}
	})

	t.Run("folderRevision", func(t *testing.T) {
		a, tt := openTestLab(t, ": text", 1000)
		t.Cleanup(a.closePreview)
		tt.SetPreferences(ui.Preferences{ReduceMotion: true})
		base := filepath.Dir(a.doc.Path)
		writeOverviewFile(t, base, "backgrounds/OldPic.png", "")
		writeOverviewFile(t, base, "alt/AltPic.png", "")

		a.openSettingsPage("assets", "")
		waitAssetScan(t, a, tt)
		if !tt.HasText("OldPic") {
			t.Fatalf("expected OldPic card initially, got %v", tt.Texts())
		}

		scanStarted := make(chan struct{}, 2)
		releaseScan := make(chan struct{})
		a.assetBrowser.runScan = func(text, dir string, config *stageConfig, includePages bool) (scriptReferences, map[string][]scriptAsset) {
			scanStarted <- struct{}{}
			<-releaseScan
			refs := collectScriptReferencesFromText(text, dir, config)
			var pages map[string][]scriptAsset
			if includePages {
				pages = scanScriptAssets(dir, config, refs)
			}
			return refs, pages
		}

		a.stageConfig.Folders["background"] = []string{"alt"}
		a.stageConfig.folderRevision++
		a.refreshAssetFolders()
		if len(a.assetBrowser.pages) != 0 {
			t.Fatalf("refreshAssetFolders did not clear stale pages immediately: %+v", a.assetBrowser.pages)
		}

		_ = tt.Click("OldPic")
		if a.doc.Editor.Text != ": text" {
			t.Fatalf("stale click after folderRevision change mutated document: %q", a.doc.Editor.Text)
		}

		tt.Frame()
		select {
		case <-scanStarted:
		case <-time.After(2 * time.Second):
			t.Fatal("replacement scan did not start after folderRevision change")
		}
		if tt.HasText("OldPic") {
			t.Fatalf("stale card remained visible after folderRevision change: %v", tt.Texts())
		}

		close(releaseScan)
		waitAssetScan(t, a, tt)
		if !tt.HasText("AltPic") {
			t.Fatalf("expected AltPic after scan completed, got %v", tt.Texts())
		}
		clickOverview(t, tt, "AltPic")
		if got := a.doc.Editor.Text; got != ": text\n#.bg(AltPic)" {
			t.Fatalf("clicking new folder card produced %q, want %q", got, ": text\n#.bg(AltPic)")
		}
	})
}

func TestAssetPageDisablesStaleReferenceJumpsAfterTextChange(t *testing.T) {
	a, tt := openTestLab(t, "#.bg(OldPic)\n#.bg(MissingPic)\n: body", 1000)
	t.Cleanup(a.closePreview)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	base := filepath.Dir(a.doc.Path)
	writeOverviewFile(t, base, "backgrounds/OldPic.png", "")

	a.openSettingsPage("assets", "")
	waitAssetScan(t, a, tt)
	clickOverview(t, tt, counted("assetsMissing", 1))
	tt.Frame()
	if !tt.HasText("MissingPic") || !tt.HasText(assetUseLabel(1)) {
		t.Fatalf("expected missing and usage jump buttons, got %v", tt.Texts())
	}

	scanStarted := make(chan struct{}, 2)
	releaseScan := make(chan struct{})
	a.assetBrowser.runScan = func(text, dir string, config *stageConfig, includePages bool) (scriptReferences, map[string][]scriptAsset) {
		scanStarted <- struct{}{}
		<-releaseScan
		refs := collectScriptReferencesFromText(text, dir, config)
		var pages map[string][]scriptAsset
		if includePages {
			pages = scanScriptAssets(dir, config, refs)
		}
		return refs, pages
	}

	// Shift all reference lines down by 2 while holding the rescan open.
	e := a.doc.Editor
	e.ApplyScriptSettingsEdits(ktory.ScriptSettingsEdit{Start: 0, End: 0, Text: ": line0\n: line1\n"})
	a.paper.problemLine = 0
	a.overviewJumps = nil

	tt.Frame()
	select {
	case <-scanStarted:
	case <-time.After(2 * time.Second):
		t.Fatal("rescan did not start after text edit")
	}

	// Both missing-asset and card-usage reference jumps must be disabled while references are stale.
	_ = tt.Click("MissingPic")
	_ = tt.Click(assetUseLabel(1))
	if a.paper.problemLine != 0 || len(a.overviewJumps) != 0 {
		t.Fatalf("stale reference jump fired during blocked rescan: problemLine=%d jumps=%v", a.paper.problemLine, a.overviewJumps)
	}

	// Release the worker and verify fresh jumps land on the updated line numbers (2 and 3).
	close(releaseScan)
	waitAssetScan(t, a, tt)

	clickOverview(t, tt, "MissingPic")
	if want := e.SourceLineID(3); a.paper.problemLine != want {
		t.Fatalf("missing jump targeted lineID %d, want %d (line 3)", a.paper.problemLine, want)
	}
	clickOverview(t, tt, assetUseLabel(1))
	if want := e.SourceLineID(2); a.paper.problemLine != want {
		t.Fatalf("usage jump targeted lineID %d, want %d (line 2)", a.paper.problemLine, want)
	}
}
