package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
)

func setupBenchmarkAssetProject(b *testing.B, assetCount int) *lab {
	b.Helper()
	dir := b.TempDir()
	folders := []struct {
		dir, ext string
	}{
		{"backgrounds", ".png"},
		{"portraits", ".png"},
		{"audio", ".ogg"},
		{"bgm", ".ogg"},
		{"se", ".wav"},
	}
	for _, f := range folders {
		if err := os.MkdirAll(filepath.Join(dir, f.dir), 0755); err != nil {
			b.Fatal(err)
		}
	}
	for i := range assetCount {
		f := folders[i%len(folders)]
		path := filepath.Join(dir, f.dir, fmt.Sprintf("asset_%04d%s", i, f.ext))
		if err := os.WriteFile(path, nil, 0600); err != nil {
			b.Fatal(err)
		}
	}
	var sb strings.Builder
	sb.WriteString("@speaker p: zh=磷光\n")
	for i := range 20 {
		fmt.Fprintf(&sb, "#.bg(asset_%04d)\n", i*len(folders))
		fmt.Fprintf(&sb, "p: line %d .portrait(asset_%04d)\n", i, i*len(folders)+1)
		fmt.Fprintf(&sb, "#.playBgm(asset_%04d)\n", i*len(folders)+3)
		fmt.Fprintf(&sb, "#.playSe(missing_%02d)\n", i)
	}
	doc := ktory.NewRecoveredDocument(sb.String())
	doc.Path = filepath.Join(dir, "script.ktr")
	a := newLab(doc)
	b.Cleanup(a.closePreview)
	return a
}

func BenchmarkSyncScriptOverviewPoll500Assets(b *testing.B) {
	a := setupBenchmarkAssetProject(b, 550)
	a.settingsPage.open = true
	a.settingsPage.category = "assets"
	tt := ui.NewTesterWith(func(c *ui.Context) {
		a.ui = c.Services()
		a.syncScriptOverview(c)
	}, 960, 720, ui.TesterOptions{Now: time.Unix(1, 0)})
	tt.Frame()
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		tt.Advance(stagePoll)
		tt.Frame()
	}
}

func BenchmarkSyncProblemsPoll500Assets(b *testing.B) {
	a := setupBenchmarkAssetProject(b, 550)
	a.preview.stage = &stageView{cfg: a.stageConfig}
	tt := ui.NewTesterWith(func(c *ui.Context) {
		a.ui = c.Services()
		a.syncProblems(c)
	}, 960, 720, ui.TesterOptions{Now: time.Unix(1, 0)})
	tt.Frame()
	b.ReportAllocs()
	b.ResetTimer()
	for b.Loop() {
		a.preview.stage.check = time.Time{}
		tt.Advance(stagePoll)
		tt.Frame()
	}
}
