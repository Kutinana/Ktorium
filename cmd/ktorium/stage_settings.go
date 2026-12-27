package main

import "time"

func (a *lab) setStageMode(stage bool) {
	if a.stageMode == stage {
		return
	}
	a.stageMode = stage
	a.syncStageVisibility()
	a.persistFileState()
	a.ui.Invalidate()
}

func (a *lab) setStageAspect(aspect int) {
	if a.stageConfig.aspect == aspect {
		return
	}
	a.stageConfig.aspect = aspect
	if stage := a.preview.stage; stage != nil {
		stage.settingsChanged = true
	}
	a.ui.Invalidate()
}

func (a *lab) syncStageVisibility() {
	if !a.stageMode || !a.splitShown {
		a.closeStage()
		return
	}
	project := a.projectContext()
	if a.preview.stage != nil && a.preview.stage.project != project {
		a.closeStage()
	}
	if a.preview.stage == nil {
		s := &stageView{
			project: project, cfg: a.stageConfig, muted: a.stageMuted,
			assets: stageAssets{recovery: a.recovery},
			audio:  stageAudio{recovery: a.recovery},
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
		a.preview.backgroundAt, a.preview.cgAt = time.Time{}, time.Time{}
		s.finishEffects()
	case "mute":
		a.stageMuted = !a.stageMuted
		s.muted = a.stageMuted
		s.pending = nil
		a.persistFileState()
	case "cues":
		s.cues.Expanded = !s.cues.Expanded
	case "issues":
		s.expanded = !s.expanded
	case "backlog":
		if s.backlogOpen {
			s.closeBacklog()
		} else {
			a.setPreviewActive(false, a.now)
			s.openBacklog()
		}
		a.ui.Invalidate()
	}
	return true
}
