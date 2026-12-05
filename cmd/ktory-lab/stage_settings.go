package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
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
		a.preview.stage = &stageView{script: a.doc.Path, muted: a.stageMuted}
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
		a.stageSettings(mygo.Shell.OpenPath)
	}
	return true
}

func (a *lab) stageSettings(openPath func(string) error) {
	if a.doc.Path == "" {
		a.showFileToast("先保存剧本，舞台才知道去哪里找图片和声音")
		return
	}
	base, file := findStageConfig(a.doc.Path)
	open := func(path string) {
		if err := openPath(path); err != nil {
			a.showFileToast("无法打开舞台配置：" + err.Error())
		}
	}
	if file.path != "" {
		open(file.path)
		return
	}
	path := filepath.Join(base, stageConfigName)
	a.files.confirm = &fileConfirmation{Title: "在剧本所在的文件夹新建 ktory.stage.json？", Primary: "新建", run: func() {
		err := createStageTemplate(path)
		if err != nil && !errors.Is(err, os.ErrExist) {
			a.showFileToast("无法新建舞台配置：" + err.Error())
			return
		}
		open(path)
	}}
	a.ui.Invalidate()
}

func createStageTemplate(path string) error {
	cfg := defaultStageConfig()
	cfg.Tags = map[string]*stageBinding{}
	data, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0666)
	if err != nil {
		return err
	}
	_, err = f.Write(append(data, '\n'))
	err = errors.Join(err, f.Close())
	if err != nil {
		os.Remove(path)
	}
	return err
}
