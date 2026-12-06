package main

import "strings"

var stageFolders = [...]struct{ kind, label, defaults string }{
	{"background", "stageFolderBackground", "backgrounds"}, {"portrait", "stageFolderPortrait", "portraits"},
	{"music", "stageFolderMusic", "audio, bgm"}, {"sound", "stageFolderSound", "audio, se"},
}

var stageAspects = [...]float32{16.0 / 9, 16.0 / 10, 4.0 / 3}

type stageConfig struct {
	aspect     int
	folderText [len(stageFolders)]string
	Folders    map[string][]string
}

func defaultStageConfig() *stageConfig {
	cfg := &stageConfig{}
	cfg.resetFolders()
	return cfg
}

func (cfg *stageConfig) resetFolders() {
	for i, row := range stageFolders {
		cfg.folderText[i] = row.defaults
	}
	cfg.updateFolders()
}

func stageList(value string) []string {
	var names []string
	for _, part := range strings.FieldsFunc(value, func(r rune) bool { return r == ',' || r == '、' || r == '，' }) {
		if name := strings.TrimSpace(part); name != "" {
			names = append(names, name)
		}
	}
	return names
}

func (cfg *stageConfig) updateFolders() {
	cfg.Folders = make(map[string][]string, len(stageFolders))
	for i, row := range stageFolders {
		cfg.Folders[row.kind] = stageList(cfg.folderText[i])
	}
}
