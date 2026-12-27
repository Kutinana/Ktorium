package main

import (
	"io/fs"
	"maps"
	"os"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
	"ktorium/internal/project"
)

const (
	projectScanInterval = 2 * time.Second
	projectRefreshTurn  = 480 * time.Millisecond
)

type projectScanResult struct {
	listing project.Listing
	symbols map[string]project.FileSymbols
	err     error
}

func (a *lab) syncProjectFiles(c *ui.Context) {
	p := &a.project
	if p.workspace == nil {
		return
	}
	if showAll := a.files.state.Settings.ShowAllProjectFiles; showAll != p.showAllFiles {
		p.showAllFiles = showAll
		if !showAll {
			p.selectedFile = ""
		}
		p.rebuildProjectRows()
	}
	now := c.Now()
	if p.scan != nil {
		select {
		case result := <-p.scan:
			p.scan = nil
			p.nextScan = now.Add(projectScanInterval)
			if result.err == nil {
				a.applyProjectScan(result.listing, result.symbols)
			} else if p.refreshing {
				a.showFileToast(openErrorMessage(result.err))
			}
			p.finishRefresh(now)
		default:
			return
		}
	}
	if p.nextScan.IsZero() {
		p.nextScan = now.Add(projectScanInterval)
	}
	if now.Before(p.nextScan) {
		c.After(p.nextScan.Sub(now))
		return
	}
	p.nextScan = now.Add(projectScanInterval)
	a.startProjectScan(false)
}

func (a *lab) startProjectScan(force bool) {
	p := &a.project
	workspace := p.workspace
	var prevInfo map[string]fs.FileInfo
	var prevSymbols map[string]project.FileSymbols
	if !force {
		prevInfo = p.scriptInfo
		prevSymbols = maps.Clone(p.diskSymbols)
	}
	done := make(chan projectScanResult, 1)
	p.scan = done
	invalidate := a.ui.Invalidate
	go func() {
		defer invalidate()
		done <- scanProject(workspace, prevInfo, prevSymbols)
	}()
}

func (a *lab) requestProjectRefresh() {
	p := &a.project
	if p.workspace == nil {
		return
	}
	p.refreshPress.Snap(1)
	if !p.refreshing {
		if p.refreshAt.IsZero() || !p.refreshUntil.After(a.now) {
			p.refreshAt = a.now
		}
		p.refreshing, p.refreshUntil = true, time.Time{}
		a.startProjectScan(true)
	}
	a.ui.Invalidate()
}

func (p *projectSession) finishRefresh(now time.Time) {
	if !p.refreshing {
		return
	}
	p.refreshing = false
	// A fast refresh still shows one turn. A longer refresh lands back
	// at the icon's resting orientation after its current turn.
	turns := max(1, (now.Sub(p.refreshAt)+projectRefreshTurn-1)/projectRefreshTurn)
	p.refreshUntil = p.refreshAt.Add(turns * projectRefreshTurn)
}

func (p *projectSession) refreshAngle(now time.Time) (float32, bool) {
	if p.refreshAt.IsZero() || !p.refreshing && !p.refreshUntil.After(now) {
		return 0, false
	}
	elapsed := now.Sub(p.refreshAt) % projectRefreshTurn
	return 360 * float32(elapsed) / float32(projectRefreshTurn), true
}

func scanProject(workspace *project.Workspace, prevInfo map[string]fs.FileInfo, prevSymbols map[string]project.FileSymbols) projectScanResult {
	listing, err := workspace.Explore()
	if err != nil {
		return projectScanResult{err: err}
	}
	symbols := make(map[string]project.FileSymbols, len(listing.Scripts))
	var changed []project.Script
	for _, script := range listing.Scripts {
		current, previous := listing.ScriptInfo[script.Path], prevInfo[script.Path]
		indexed, ok := prevSymbols[script.Path]
		if !ok || previous == nil || current == nil || !os.SameFile(previous, current) || previous.Mode() != current.Mode() ||
			previous.Size() != current.Size() || !previous.ModTime().Equal(current.ModTime()) {
			changed = append(changed, script)
		} else {
			symbols[script.Path] = indexed
		}
	}
	maps.Copy(symbols, workspace.ReadFileSymbols(changed))
	return projectScanResult{listing: listing, symbols: symbols}
}

func (a *lab) applyProjectScan(listing project.Listing, symbols map[string]project.FileSymbols) {
	p := &a.project
	p.scripts, p.scriptInfo = listing.Scripts, listing.ScriptInfo
	if !slices.Equal(p.entries, listing.Entries) {
		p.entries = listing.Entries
		p.rebuildProjectRows()
	}
	if !maps.EqualFunc(p.diskSymbols, symbols, func(a, b project.FileSymbols) bool {
		return a.Source == b.Source && a.Equal(b)
	}) {
		p.indexChanged = true
		p.diskRevision++
		a.previewSession.recalculate = true
	}
	p.diskSymbols = symbols
}
