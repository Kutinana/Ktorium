package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func stageJSON(t *testing.T, data string) coreReply {
	t.Helper()
	var reply coreReply
	if err := json.Unmarshal([]byte(data), &reply); err != nil {
		t.Fatal(err)
	}
	return reply
}
func stageFixture(t *testing.T, name string) []byte {
	t.Helper()
	data, err := os.ReadFile(filepath.Join("..", "..", "testdata", "stage", name))
	if err != nil {
		t.Fatal(err)
	}
	return data
}
func TestStageFolderList(t *testing.T) {
	cfg := defaultStageConfig()
	cfg.folderText[0] = " 场景, art/bg 、 backgrounds ， , "
	cfg.updateFolders()
	if !slices.Equal(cfg.Folders["background"], []string{"场景", "art/bg", "backgrounds"}) {
		t.Fatal(cfg.Folders)
	}
}

func TestStageFolderPrecedence(t *testing.T) {
	dir := t.TempDir()
	cfg := defaultStageConfig()
	for _, test := range []struct {
		kind, id string
		expected []string
	}{
		{"music", "sub/sea", []string{"audio/sub/sea.ogg", "audio/sub/sea.mp3", "audio/sub/sea.wav", "bgm/sub/sea.ogg", "bgm/sub/sea.mp3", "bgm/sub/sea.wav"}},
		{"portrait", "person", []string{"portraits/person.webp", "portraits/person.png", "portraits/person.jpg", "portraits/person.jpeg"}},
		{"sound", "sea.ogg", []string{"audio/sea.ogg", "se/sea.ogg"}},
	} {
		p := stageCandidates(dir, cfg, stageResource{test.kind, test.id})
		for i := range test.expected {
			test.expected[i] = filepath.Join(dir, test.expected[i])
		}
		if !slices.Equal(p, test.expected) {
			t.Fatal(p)
		}
	}
	for _, name := range []string{"bgm/sub/sea.ogg", "audio/sub/sea.wav", "audio/sub/sea.mp3"} {
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, stageFixture(t, "wave.wav"), 0600); err != nil {
			t.Fatal(err)
		}
	}
	r := stageResource{"music", "sub/sea"}
	if got := locateStageResource(dir, cfg, r).file.path; got != filepath.Join(dir, "audio", "sub", "sea.mp3") {
		t.Fatal(got)
	}
	if got := locateStageResource("", cfg, r); got.file.path != "" || !strings.Contains(got.issue, "先保存") {
		t.Fatal(got)
	}
}
