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
