package main

import "slices"

var stageAspects = [...]struct {
	label string
	ratio float32
}{{"16:9", 16.0 / 9}, {"16:10", 16.0 / 10}, {"4:3", 4.0 / 3}}

type stageConfig struct {
	aspect         int
	folderRevision uint64
	Folders        map[string][]string
}

func (c *stageConfig) clone() *stageConfig {
	if c == nil {
		return nil
	}
	folders := make(map[string][]string, len(c.Folders))
	for kind, dirs := range c.Folders {
		folders[kind] = slices.Clone(dirs)
	}
	return &stageConfig{
		aspect:         c.aspect,
		folderRevision: c.folderRevision,
		Folders:        folders,
	}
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
