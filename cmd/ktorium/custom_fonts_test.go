package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/egoist/mygo/ui"
	"golang.org/x/image/font/gofont/gobold"
	"golang.org/x/image/font/gofont/goitalic"
	"golang.org/x/image/font/gofont/gomono"
	ktory "ktorium"
	"ktorium/internal/storyfont"
)

func TestWritingAndProjectFontsStayIndependent(t *testing.T) {
	a, tester := openTestLab(t, "@defaultLang: en\n: iiiiWWWW", 1150)
	t.Cleanup(a.closePreview)
	t.Cleanup(a.closeStage)
	path := a.projectContext().root()
	external := t.TempDir()
	write := func(name string, bytes []byte) string {
		t.Helper()
		filename := filepath.Join(external, name)
		if err := os.WriteFile(filename, bytes, 0600); err != nil {
			t.Fatal(err)
		}
		return filename
	}
	writer := write("Author.ttf", goitalic.TTF)
	if err := a.setPaperFont(writer); err != nil {
		t.Fatal(err)
	}
	for _, item := range []struct {
		role storyfont.Role
		file string
	}{
		{storyfont.Speaker, write("Speaker.ttf", gomono.TTF)},
		{storyfont.Content, write("Content.ttf", gobold.TTF)},
	} {
		if err := a.setProjectFont(path, item.role, item.file); err != nil {
			t.Fatal(err)
		}
	}
	a.setStageMode(true)
	tester.Frame()
	stage := a.preview.stage
	if stage == nil {
		t.Fatal("stage was not opened")
	}
	nameFont := stage.fonts.speakerFont("en", "", 21)
	bodyFont := stage.fonts.contentFont("en", "", 21)
	paperFont := a.paper.proseStyle("en", 21, 26, 400)
	if !strings.HasPrefix(paperFont.Family, a.fonts.paper.face.Family+",") || !paperFont.Italic ||
		a.files.state.Settings.PaperFontFile != writer || nameFont.Family == bodyFont.Family || bodyFont.Weight != 600 {
		t.Fatalf("wrong font assignment for writer=%+v, speaker=%+v, content=%+v", paperFont, nameFont, bodyFont)
	}
	block := a.doc.Editor.Blocks[0]
	for _, candidate := range a.doc.Editor.Blocks {
		if candidate.Kind == ktory.Dialogue || candidate.Kind == ktory.Narration {
			block = candidate
			break
		}
	}
	row := a.paper.byID[block.ID]
	writerIsUsed := false
	if row != nil {
		for _, text := range row.texts {
			if text.field == ktory.BodyField && text.font.Italic && text.font.Family == paperFont.Family {
				writerIsUsed = true
			}
		}
	}
	if !writerIsUsed {
		t.Fatal("writing canvas did not lay out the body using the requested font")
	}
	// Real shaping must pick the custom monospaced face and give i and W identical advances.
	glyphs := ui.Shape("iW", nameFont)
	if len(glyphs) != 2 || glyphs[0].Advance <= 0 || glyphs[0].Advance != glyphs[1].Advance {
		t.Fatalf("stage speaker font did not shape with the selected face: %+v", glyphs)
	}
	if err := a.setProjectFont(path, storyfont.Speaker, ""); err != nil {
		t.Fatal(err)
	}
	tester.Frame()
	if stage.fonts.speaker.Family != "" || stage.fonts.content.Family == "" ||
		a.paper.customFont.Family == "" || a.files.state.Settings.PaperFontFile != writer {
		t.Fatal("resetting Speaker changed the writer or Content font")
	}
	a.doc.Path = filepath.Join(t.TempDir(), "different.ktr")
	tester.Frame()
	if a.preview.stage == nil || a.preview.stage.fonts != (stageFonts{}) || a.paper.customFont.Family == "" {
		t.Fatal("project fonts leaked to another project or writer font was cleared")
	}
}
