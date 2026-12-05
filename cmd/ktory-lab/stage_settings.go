package main

import (
	"path/filepath"
	"time"
)

func (a *lab) setStageMode(stage bool) {
	if a.stageMode == stage {
		return
	}
	a.stageMode = stage
	a.syncStageVisibility()
	a.persistFileState()
	a.ui.Invalidate()
}

func (a *lab) syncStageVisibility() {
	if !a.stageMode || !a.splitShown {
		a.closeStage()
		return
	}
	if a.preview.stage != nil && a.preview.stage.script != a.doc.Path {
		a.closeStage()
	}
	if a.preview.stage == nil {
		s := &stageView{script: a.doc.Path, cfg: a.stageConfig, muted: a.stageMuted}
		if s.script != "" {
			s.base = filepath.Dir(s.script)
		}
		a.preview.stage = s
		a.preview.reflow = true
	}
}

func (a *lab) closeStage() {
	if s := a.preview.stage; s != nil {
		s.audio.close()
		if s.assets.cancel != nil {
			s.assets.cancel()
		}
		a.preview.stage = nil
		a.preview.reflow = true
	}
}

func (a *lab) handleStageControl(control string) bool {
	s := a.preview.stage
	if s == nil || control == "" {
		return false
	}
	switch control {
	case "reveal":
		s.stopTyping()
	case "mute":
		a.stageMuted = !a.stageMuted
		s.muted = a.stageMuted
		s.pending = nil
		a.persistFileState()
	case "issues":
		s.expanded = !s.expanded
	case "settings":
		s.panelOpen = !s.panelOpen
		s.revealPanel = s.panelOpen
		s.check = time.Time{}
	}
	return true
}
