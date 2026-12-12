package project

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"unicode/utf8"

	ktory "ktorium"
)

// ReadFileSymbols reads on-disk sources and indexes for the supplied manuscripts.
// An unreadable or non-text file does not prevent indexing the rest of the project.
func (w *Workspace) ReadFileSymbols(scripts []Script) map[string]FileSymbols {
	files := make(map[string]FileSymbols, len(scripts))
	if len(scripts) == 0 {
		return files
	}
	root, err := w.openRoot()
	if err != nil {
		return files
	}
	defer root.Close()
	for _, script := range scripts {
		relative := filepath.FromSlash(script.Relative)
		if !isScript(relative) || !filepath.IsLocal(relative) || script.Path != filepath.Join(w.root, relative) {
			continue
		}
		source, ok := readScriptSource(root, relative)
		if !ok {
			continue
		}
		parsed := ktory.Parse(source)
		files[script.Path] = collectSymbols(script.Path, source, parsed, ktory.ParseSpeakerDeclarations(source, parsed))
	}
	return files
}

func readScriptSource(root *os.Root, path string) (string, bool) {
	info, err := root.Lstat(path)
	if err != nil || !info.Mode().IsRegular() {
		return "", false
	}
	file, err := root.Open(path)
	if err != nil {
		return "", false
	}
	defer file.Close()
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) {
		return "", false
	}
	data, err := io.ReadAll(file)
	if err != nil || !utf8.Valid(data) || bytes.IndexByte(data, 0) >= 0 {
		return "", false
	}
	return string(data), true
}
