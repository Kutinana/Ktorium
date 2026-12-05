package main

import "strings"

// The order here is also the order in the settings panel. Only tag names are
// editable; positional and named arguments belong to the built-in effect.
type stageBinding struct {
	Effect, label, aliases, hint string
	Params                       []string
}

var stageEffects = [...]stageBinding{
	{"background", "换背景", "bg, background", "bg(资源名, 秒数)", []string{"id", "seconds"}},
	{"portrait", "立绘", "portrait", "portrait(资源名, 位置)", []string{"id", "side"}},
	{"playMusic", "放配乐", "playBgm", "playBgm(曲名, 音量, 循环)", []string{"track", "volume", "loop"}},
	{"musicVolume", "配乐音量", "setBgmVolume", "setBgmVolume(音量, 秒数)", []string{"volume", "seconds"}},
	{"pauseMusic", "暂停配乐", "pauseBgm", "pauseBgm()", nil},
	{"stopMusic", "停配乐", "stopBgm", "stopBgm(秒数)", []string{"seconds"}},
	{"playSound", "音效", "playSe, se", "playSe(资源名, 音量)", []string{"id", "volume"}},
	{"shake", "晃动", "shake", "shake(强度, 秒数)", []string{"strength", "seconds"}},
	{"flash", "闪白", "flash", "flash(秒数)", []string{"seconds"}},
}

var stageFolders = [...]struct{ kind, label, defaults string }{
	{"background", "背景", "backgrounds"}, {"portrait", "立绘", "portraits"},
	{"music", "配乐", "audio, bgm"}, {"sound", "音效", "audio, se"},
}

var stageAspects = [...]float32{16.0 / 9, 16.0 / 10, 4.0 / 3}

type stagePan struct {
	enabled   bool
	direction int
	seconds   float64
}

type stagePlacement struct {
	scale, vertical, horizontal float64 // percent of default height, H and W
}

type stageConfig struct {
	aspect     int
	pan        stagePan
	all        stagePlacement
	portraits  map[string]stagePlacement
	folderText [len(stageFolders)]string
	aliases    [len(stageEffects)]string
	Folders    map[string][]string
	Tags       map[string]*stageBinding
}

func defaultStageConfig() *stageConfig {
	cfg := &stageConfig{pan: stagePan{enabled: true, seconds: 40}, all: stagePlacement{scale: 100}, portraits: map[string]stagePlacement{}}
	for i, row := range stageFolders {
		cfg.folderText[i] = row.defaults
	}
	for i, effect := range stageEffects {
		cfg.aliases[i] = effect.aliases
	}
	cfg.updateNames()
	return cfg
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

func (cfg *stageConfig) updateNames() {
	cfg.Folders = make(map[string][]string, len(stageFolders))
	for i, row := range stageFolders {
		cfg.Folders[row.kind] = stageList(cfg.folderText[i])
	}
	cfg.Tags = make(map[string]*stageBinding)
	for i, aliases := range cfg.aliases {
		for _, name := range stageList(aliases) {
			cfg.Tags[strings.ToLower(name)] = &stageEffects[i]
		}
	}
}
