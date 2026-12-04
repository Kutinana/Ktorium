package main

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	ktory "ktory-lab"
)

func TestCoreRequestUsesSampleChoicePathAndSection(t *testing.T) {
	editor := sampleCoreEditor(t)
	moveCoreCursor(t, editor, 51, ktory.BodyField)
	req := coreRequestAt(editor)
	if req.TargetLine != 51 || req.EntryBlock != nil || !slices.Equal(req.ChoicePath, []int{48}) {
		t.Fatalf("说不用了 branch: %+v", req)
	}

	moveCoreCursor(t, editor, 48, ktory.OptionField)
	req = coreRequestAt(editor)
	if req.TargetLine != 48 || !slices.Equal(req.ChoicePath, []int{48}) {
		t.Fatalf("option text: %+v", req)
	}
	moveCoreCursor(t, editor, 59, ktory.BodyField)
	req = coreRequestAt(editor)
	if req.TargetLine != 59 || req.EntryBlock == nil || *req.EntryBlock != "Watch" || len(req.ChoicePath) != 0 {
		t.Fatalf("Watch: %+v", req)
	}

	editor.SetMode(ktory.Performance)
	moveCoreCursor(t, editor, 52, ktory.RawField)
	req = coreRequestAt(editor)
	if req.TargetLine != 51 || req.EntryBlock != nil || !slices.Equal(req.ChoicePath, []int{48}) {
		t.Fatalf("branch translation: %+v", req)
	}
	moveCoreCursor(t, editor, 50, ktory.RawField)
	req = coreRequestAt(editor)
	if req.TargetLine != 48 || !slices.Equal(req.ChoicePath, []int{48}) {
		t.Fatalf("option translation: %+v", req)
	}
	moveCoreCursor(t, editor, 4, ktory.RawField)
	if req := coreRequestAt(editor); req.TargetLine != 3 {
		t.Fatalf("speaker attachment: %+v", req)
	}
}

func TestCoreRequestExcludesDraftAndUsesRootAfterExitingSection(t *testing.T) {
	editor := sampleCoreEditor(t)
	moveCoreCursor(t, editor, 65, ktory.StopField)
	source := editor.Text
	editor.Handle(ktory.KeyInput{Key: ktory.Enter})
	req := coreRequestAt(editor)
	if req.Text != source || req.TargetLine != 62 || req.EntryBlock == nil || *req.EntryBlock != "Watch" {
		t.Fatalf("section draft: %+v", req)
	}
	editor.Handle(ktory.KeyInput{Key: ktory.Enter})
	req = coreRequestAt(editor)
	if req.Text != source || req.TargetLine != 62 || req.EntryBlock != nil {
		t.Fatalf("root draft: %+v", req)
	}
	editor.Handle(ktory.KeyInput{Key: ktory.Tab})
	editor.Type("根层级", time.Now())
	req = coreRequestAt(editor)
	if req.EntryBlock != nil || req.TargetLine != 66 || !strings.Contains(req.Text, "\n: 根层级") {
		t.Fatalf("persisted root beat: %+v", req)
	}
}

func TestCoreRequestUsesNestedChoicesInSourceOrder(t *testing.T) {
	editor := ktory.NewEditor("#choice\n  * [@zh: \"外层\"]\n    #choice\n      * [@zh: \"内层\"]\n        : 台词\n: 根")
	moveCoreCursor(t, editor, 5, ktory.BodyField)
	req := coreRequestAt(editor)
	if req.TargetLine != 5 || !slices.Equal(req.ChoicePath, []int{2, 4}) {
		t.Fatalf("nested branch: %+v", req)
	}
	editor.Handle(ktory.KeyInput{Key: ktory.End})
	editor.Handle(ktory.KeyInput{Key: ktory.Enter})
	req = coreRequestAt(editor)
	if req.TargetLine != 5 || !slices.Equal(req.ChoicePath, []int{2, 4}) {
		t.Fatalf("nested branch draft: %+v", req)
	}
	editor.Handle(ktory.KeyInput{Key: ktory.Enter})
	req = coreRequestAt(editor)
	if req.TargetLine != 5 || !slices.Equal(req.ChoicePath, []int{2}) {
		t.Fatalf("outer branch draft: %+v", req)
	}
}

func sampleCoreEditor(t *testing.T) *ktory.Editor {
	t.Helper()
	source, err := os.ReadFile(filepath.Join("..", "..", "samples", "lab.ktr"))
	if err != nil {
		t.Fatal(err)
	}
	return ktory.NewEditor(string(source))
}

func moveCoreCursor(t *testing.T, editor *ktory.Editor, line int, field ktory.Field) {
	t.Helper()
	for _, block := range editor.Blocks {
		if block.LineIndex+1 == line {
			if _, ok := block.Cell(field); ok {
				editor.SetCursor(ktory.Position{Block: block.ID, Field: field}, false)
				return
			}
		}
	}
	t.Fatalf("no cursor stop at line %d field %d", line, field)
}
