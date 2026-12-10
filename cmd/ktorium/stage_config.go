package main

var stageAspects = [...]struct {
	label string
	ratio float32
}{{"16:9", 16.0 / 9}, {"16:10", 16.0 / 10}, {"4:3", 4.0 / 3}}

type stageConfig struct {
	aspect         int
	folderRevision uint64
	Folders        map[string][]string
}

func defaultStageConfig() *stageConfig {
	return &stageConfig{Folders: map[string][]string{
		"background": {"backgrounds"},
		"portrait":   {"portraits"},
		"music":      {"audio", "bgm"},
		"sound":      {"audio", "se"},
		"cg":         {"cg", "backgrounds"},
		"ambience":   {"audio", "ambience", "bgm"},
		"voice":      {"audio", "voice"},
	}}
}
