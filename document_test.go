package ktory

import (
	"bytes"
	"crypto/sha256"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSaveUneditedSamples(t *testing.T) {
	for _, name := range []string{"lab.ktr", "scarborough.ktr"} {
		t.Run(name, func(t *testing.T) {
			before, err := os.ReadFile(filepath.Join("samples", name))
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
