package ktory

import (
	"bytes"
	"crypto/sha256"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSaveUneditedSamples(t *testing.T) {
	for _, name := range []string{"lab.ktr", "scarborough.ktr"} {
		t.Run(name, func(t *testing.T) {
			before, err := os.ReadFile(filepath.Join("testdata", name))
			if err != nil {
				t.Fatal(err)
			}
			doc := openTestDocument(t, name, string(before))
			if doc.Dirty() {
				t.Fatal("opening a sample marked it dirty")
			}

			want := sha256.Sum256(before)
			serialized := sha256.New()
			if _, err := serialized.Write([]byte(doc.Editor.Text)); err != nil {
				t.Fatal(err)
			}
			if got := serialized.Sum(nil); !bytes.Equal(got, want[:]) {
				t.Fatalf("buffer serialization hash = %x, want %x", got, want)
			}
			if err := doc.Save(); err != nil {
				t.Fatal(err)
			}
			after, err := os.ReadFile(doc.Path)
			if err != nil {
				t.Fatal(err)
			}
			if got := sha256.Sum256(after); got != want {
				t.Fatalf("file hash after save = %x, want %x", got, want)
			}
		})
	}
}

func TestSaveEditedSourcePreservesUntouchedBytes(t *testing.T) {
	const before = "\xef\xbb\xbf// 头部  \r\n\r小明: 原文  \n: 旁白\t"
	doc := openTestDocument(t, "mixed.ktr", before)
	e := doc.Editor
	gotoField(t, e, 2, BodyField, 0)
	e.ReplaceWithinCell(0, len("原文"), "新文", time.Time{})
	if !doc.Dirty() {
		t.Fatal("editing didn't mark the document dirty")
	}
	if err := doc.Save(); err != nil {
		t.Fatal(err)
	}
	if doc.Dirty() {
		t.Fatal("successful save left the document dirty")
	}
	got, err := os.ReadFile(doc.Path)
	if err != nil {
		t.Fatal(err)
	}
	if want := strings.Replace(before, "原文", "新文", 1); string(got) != want {
		t.Fatalf("saved text = %q, want %q", got, want)
	}
	if !doc.Editor.Undo() || !doc.Dirty() {
		t.Fatal("undo after save should restore the original text and mark it dirty")
	}
	if !doc.Editor.Redo() || doc.Dirty() {
		t.Fatal("redo to the saved state should make the document clean")
	}
}

func TestRestoreSnapshotPublishesDirtyState(t *testing.T) {
	const saved = ": 原稿"
	const edited = ": 修改"
	doc := openTestDocument(t, "restore.ktr", saved)
	e := doc.Editor
	if !e.ApplyScriptSettingsEdits(ScriptSettingsEdit{End: len(saved), Text: edited}) {
		t.Fatal("failed to prepare unsaved edits")
	}
	var observed []bool
	e.SetTextObserver(func(text string) {
		if text != e.Text {
			t.Fatalf("callback delivered stale text %q, current %q", text, e.Text)
		}
		observed = append(observed, doc.Dirty())
	})
	if !doc.RestoreSnapshot(saved) || e.Text != saved || !doc.Dirty() {
		t.Fatal("restoring the saved bytes should require a save")
	}
	if len(observed) != 2 || !observed[0] || !observed[1] {
		t.Fatalf("observer saw incorrect dirty states: %v", observed)
	}
	if !e.Undo() || e.Text != edited || !doc.Dirty() {
		t.Fatal("undo should restore the prior edit")
	}
	if !e.Undo() || e.Text != saved || doc.Dirty() {
		t.Fatal("undoing both edits should leave the original document clean")
	}
	if !e.Redo() || !e.Redo() || e.Text != saved || !doc.Dirty() {
		t.Fatal("redo should restore the pending-save state")
	}
	if err := doc.Save(); err != nil || doc.Dirty() {
		t.Fatalf("saving the restored snapshot should clear dirty state, err = %v", err)
	}
}

func TestSaveAsCreatesAndReplacesFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "new.ktr")
	doc := NewDocument()
	if doc.Dirty() || doc.Path != "" || doc.Editor.Text != "" {
		t.Fatal("fresh untitled document isn't clean and empty")
	}
	doc.Editor.Handle(KeyInput{Key: Tab})
	doc.Editor.Type("海", time.Time{})
	const want = ": 海"
	if got := doc.Editor.Text; got != want {
		t.Fatalf("new beat = %q, want %q", got, want)
	}
	if err := doc.SaveAs(path); err != nil {
		t.Fatal(err)
	}
	if doc.Dirty() || doc.Path != path {
		t.Fatalf("SaveAs left document dirty or unnamed: %+v", doc)
	}
	reopened, err := OpenDocument(path)
	if err != nil || reopened.Editor.Text != want {
		t.Fatalf("reopened %v, error %v", reopened, err)
	}
	reopened.Editor.Type("风", time.Time{})
	if err := reopened.SaveAs(path); err != nil {
		t.Fatal(err)
	}
	if text, err := os.ReadFile(path); err != nil || string(text) != reopened.Editor.Text {
		t.Fatalf("disk text = %q, editor = %q, error %v", text, reopened.Editor.Text, err)
	}
	if files, err := os.ReadDir(dir); err != nil || len(files) != 1 {
		t.Fatalf("temporary files survived save: %v, error %v", files, err)
	}
}

func TestSaveAsFailureKeepsOriginalAndDirtyState(t *testing.T) {
	doc := openTestDocument(t, "original.ktr", ": before")
	doc.Editor.Type("edited", time.Time{})
	firstPath := doc.Path
	target := filepath.Join(filepath.Dir(firstPath), "missing", "new.ktr")
	if err := doc.SaveAs(target); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("SaveAs to missing directory returned %v", err)
	}
	if doc.Path != firstPath || !doc.Dirty() {
		t.Fatal("failed SaveAs changed document identity or cleared edits")
	}
	if raw, err := os.ReadFile(firstPath); err != nil || string(raw) != ": before" {
		t.Fatalf("failed SaveAs changed the original file: %q, %v", raw, err)
	}
}

func TestDetectExternalContentDespiteMatchingMetadata(t *testing.T) {
	doc := openTestDocument(t, "change.ktr", ": old")
	info, err := os.Stat(doc.Path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(doc.Path, []byte(": new"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(doc.Path, info.ModTime(), info.ModTime()); err != nil {
		t.Fatal(err)
	}
	external, err := doc.ReadExternal()
	if err != nil || external == nil || external.Editor.Text != ": new" {
		t.Fatalf("didn't detect content change: %v, %v", external, err)
	}
	doc.KeepEditsAgainst(external)
	if !doc.Dirty() {
		t.Fatal("explicitly retaining the old text must leave the document dirty")
	}
	if err := doc.Save(); err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(doc.Path); err != nil || string(raw) != ": old" {
		t.Fatalf("retaining changes left wrong bytes: %q, %v", raw, err)
	}
}

func TestOpenDocumentRejectsBinaryData(t *testing.T) {
	for _, contents := range []string{"abc\x00def", "\xff\xfe\xff"} {
		path := filepath.Join(t.TempDir(), "not text.ktr")
		if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := OpenDocument(path); !errors.Is(err, ErrNotText) {
			t.Fatalf("binary contents %q returned %v", contents, err)
		}
	}
}

func openTestDocument(t *testing.T, name, text string) *Document {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
	doc, err := OpenDocument(path)
	if err != nil {
		t.Fatal(err)
	}
	return doc
}
