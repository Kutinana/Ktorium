package main

import (
	"os"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
)

func requireAutospaceNear(t *testing.T, label string, got, want float32) {
	t.Helper()
	if abs(got-want) > .02 {
		t.Errorf("%s = %g, want %g", label, got, want)
	}
}

func requireAutospaceWidth(t *testing.T, text paperText, gaps int) {
	t.Helper()
	if text.layout == nil || len(text.lines) != 1 {
		t.Fatalf("expected one line for %q, got %v", text.value, text.lines)
	}
	base, _ := ui.ShapeText(text.value, text.font, 0).Size()
	requireAutospaceNear(t, text.value, text.width, base+float32(gaps)*text.font.Size/4)
}

func autospaceField(t *testing.T, row *paperRow, field ktory.Field) paperText {
	t.Helper()
	for _, item := range row.texts {
		if item.field == field {
			return item
		}
	}
	t.Fatalf("line %d has no field %v", row.lineIndex+1, field)
	return paperText{}
}

func TestAutospaceWritingWidths(t *testing.T) {
	lines := []string{"用Ktory写剧本", "第3章", "v2の仕様", "v2の仕様A", "Ktory，剧本", "50%的人", "Ktory 剧本"}
	wantGaps := []int{2, 2, 1, 2, 0, 0, 0}
	a, tt := openTestLab(t, ": "+strings.Join(lines, "\n: "), 1040)
	for _, zoom := range []float32{1, 1.5} {
		a.zoomPercent = int(zoom * 100)
		tt.Frame()
		for i, value := range lines {
			pos := positionAt(t, a, i, ktory.BodyField, 0)
			item := autospaceField(t, a.paper.byID[pos.Block], pos.Field)
			if item.value != value || item.font.Size != paperFontSize*zoom {
				t.Fatalf("line %d at zoom %g = %q in %gpt", i+1, zoom, item.value, item.font.Size)
			}
			requireAutospaceWidth(t, item, wantGaps[i])
		}
	}
}

func TestAutospaceWritingCaretAndKeys(t *testing.T) {
	const value = "用Ktory写剧本"
	a, tt := openTestLab(t, ": "+value, 1040)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	boundary := positionAt(t, a, 0, ktory.BodyField, len("用"))
	place(t, a, tt, 0, ktory.BodyField, boundary.Offset)
	row := a.paper.byID[boundary.Block]
	item := autospaceField(t, row, ktory.BodyField)
	base := ui.ShapeText(value, item.font, item.room)
	gapStart := item.x + row.shiftX() + base.Caret(1).X
	gap := item.font.Size / 4
	wantX := gapStart + gap/2
	requireAutospaceNear(t, "drawn caret", float32(a.paper.caretX.Value), wantX)
	caret, _ := a.paper.caret(boundary)
	for _, fraction := range []float32{0, .1, .5, .9, 1} {
		pos, ok := a.paper.hit(gapStart+fraction*gap, caret.Y+caret.H/2)
		if !ok || pos != boundary {
			t.Errorf("hit at %g of the gap = %+v, want %+v", fraction, pos, boundary)
		}
	}
	tt.ClickAt(gapStart+.9*gap, a.paper.viewportTop+caret.Y+caret.H/2)
	if a.doc.Editor.Cursor != boundary {
		t.Fatalf("click gave %+v, want %+v", a.doc.Editor.Cursor, boundary)
	}
	for _, step := range []struct {
		key ui.Key
		end int
	}{{ui.KeyRight, len("用K")}, {ui.KeyLeft, len("用")}, {ui.KeyLeft, 0}, {ui.KeyEnd, len(value)}, {ui.KeyHome, 0}} {
		tt.Key(0, step.key)
		want := ktory.Position{Block: boundary.Block, Field: boundary.Field, Offset: step.end}
		if got := a.doc.Editor.Cursor; got != want {
			t.Errorf("%v gave %+v, want %+v", step.key, got, want)
		}
	}
}

func TestAutospaceSelectionAndSoftWrap(t *testing.T) {
	p := paper{}
	font := scriptFont("zh")
	const value = "用K"
	base := ui.ShapeText(value, font, 0)
	width, _ := base.Size()
	gap := font.Size / 4
	item := p.manuscript(value, font, width+gap+1, 0, 0, ui.Color{}, ktory.BodyField)
	start := base.Caret(1).X
	mid := start + gap/2
	for _, a := range []ui.TextAffinity{ui.TextUpstream, ui.TextDownstream} {
		bound, _ := item.bound(len("用"), a)
		requireAutospaceNear(t, "boundary caret", bound.X, mid)
	}
	for _, sel := range []struct {
		start, end  int
		left, right float32
	}{
		{0, len("用"), 0, mid},
		{len("用"), len(value), mid, width + gap},
		{0, len(value), 0, width + gap},
	} {
		rects := item.selectionRects(sel.start, sel.end)
		if len(rects) != 1 {
			t.Fatalf("selection %d..%d yielded %v", sel.start, sel.end, rects)
		}
		requireAutospaceNear(t, "selection left", rects[0].X, sel.left)
		requireAutospaceNear(t, "selection right", rects[0].X+rects[0].W, sel.right)
	}

	room := width + gap/2 // Both glyphs fit at this width before spacing.
	if lines := ui.ShapeText(value, font, room).Lines(); len(lines) != 1 {
		t.Fatalf("plain fixture should fit, got %v", lines)
	}
	wrapped := p.manuscript(value, font, room, 0, 0, ui.Color{}, ktory.BodyField)
	if len(wrapped.lines) != 2 || wrapped.lines[0].End != 1 || wrapped.lines[1].Start != 1 {
		t.Fatalf("expected a wrap at 用|K, got %v", wrapped.lines)
	}
	for i, part := range []string{"用", "K"} {
		w, _ := ui.ShapeText(part, font, 0).Size()
		requireAutospaceNear(t, "wrapped line width", wrapped.lines[i].Rect.W, w)
	}
	end, _ := wrapped.bound(len("用"), ui.TextUpstream)
	begin, _ := wrapped.bound(len("用"), ui.TextDownstream)
	requireAutospaceNear(t, "line end", end.X, wrapped.lines[0].Rect.W)
	requireAutospaceNear(t, "next line start", begin.X, 0)
	if end.Y >= begin.Y || wrapped.height != wrapped.lines[1].Rect.Y+wrapped.lines[1].Rect.H {
		t.Errorf("wrapped carets or height disagree with line geometry: %+v %+v", end, begin)
	}
}

func TestAutospaceSupplementaryCharacterHit(t *testing.T) {
	p := paper{}
	font := scriptFont("zh")
	const value = "𠀀K"
	item := p.manuscript(value, font, 0, 0, 0, ui.Color{}, ktory.BodyField)
	requireAutospaceWidth(t, item, 1)
	box, _ := item.bound(len("𠀀"), ui.TextDownstream)
	if pos, _ := item.position(1, ui.Point{X: box.X, Y: box.Y + box.H/2}); pos.Offset != len("𠀀") {
		t.Errorf("hit after supplementary character = byte %d, want %d", pos.Offset, len("𠀀"))
	}
}

func TestAutospaceAcrossSeveralWrappedLines(t *testing.T) {
	p := paper{}
	font := scriptFont("zh")
	const word = "用K"
	value := strings.Repeat(word, 12)
	w, _ := ui.ShapeText(word, font, 0).Size()
	gap := font.Size / 4
	// Each row can hold two repetitions with the three internal gaps.
	room := 2*w + 3*gap + 1
	item := p.manuscript(value, font, room, 0, 0, ui.Color{}, ktory.BodyField)
	if len(item.lines) != 6 {
		t.Fatalf("got %d lines, want 6", len(item.lines))
	}
	for i, line := range item.lines {
		if line.Start != 4*i || line.End != 4*(i+1) {
			t.Errorf("line %d range = %d..%d, want %d..%d", i+1, line.Start, line.End, 4*i, 4*(i+1))
		}
		requireAutospaceNear(t, "wrapped line width", line.Rect.W, 2*w+3*gap)
	}
}

func TestAutospaceCopyPasteSearchAndSave(t *testing.T) {
	const value = "用Ktory写剧本"
	const source = "// 原稿\r\n: " + value + "\r\n: 结尾"
	a, tt := openTestLab(t, source, 1040)
	place(t, a, tt, 1, ktory.BodyField, 0)
	if got, want := a.doc.Editor.WordCount(), utf8.RuneCountInString(value+"结尾"); got != want {
		t.Errorf("word count = %d, want %d", got, want)
	}
	tt.Key(ui.Shift, ui.KeyEnd)
	tt.Key(ui.Ctrl, ui.KeyC)
	if got := tt.Clipboard(); got != value {
		t.Fatalf("clipboard = %q, want %q", got, value)
	}
	tt.Key(ui.Ctrl, ui.KeyS)
	if disk, err := os.ReadFile(a.doc.Path); err != nil || string(disk) != source || a.doc.Dirty() {
		t.Fatalf("clean save = %q, error %v, dirty %v", disk, err, a.doc.Dirty())
	}
	place(t, a, tt, 2, ktory.BodyField, -1)
	tt.Key(ui.Ctrl, ui.KeyV)
	requireSource(t, a, source+value)
	search := searchState{open: true, query: value}
	search.update(a.doc.Editor)
	if len(search.matches) != 2 || search.matches[1].start != len("结尾") ||
		search.matches[1].end != len("结尾")+len(value) {
		t.Fatalf("literal search gave %+v", search.matches)
	}
}

func TestAutospaceManuscriptViews(t *testing.T) {
	const source = `@defaultLang: zh
@speaker yue: zh=月A | ja=月B
yue: 用K .voice(音A)
  @ja: 第3章
: 第3章
#choice
  * [@zh: "选A"]
    [@ja: "選B"]
    : 分支
=== 节A ===`
	a, tt := openTestLab(t, source, 1200)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	rowAt := func(line int, field ktory.Field) *paperRow {
		return a.paper.byID[positionAt(t, a, line, field, 0).Block]
	}
	check := func(line int, cell, field ktory.Field, want string, gaps int) {
		t.Helper()
		item := autospaceField(t, rowAt(line, cell), field)
		if item.value != want {
			t.Fatalf("line %d, field %v = %q, want %q", line+1, field, item.value, want)
		}
		requireAutospaceWidth(t, item, gaps)
	}

	check(2, ktory.BodyField, ktory.SpeakerField, "月A", 0)
	check(2, ktory.BodyField, ktory.BodyField, "用K", 1)
	check(6, ktory.OptionField, ktory.OptionField, "选A", 1)
	tt.Key(ui.Ctrl, ui.Key2)
	check(4, ktory.BodyField, ktory.BodyField, "第3章", 2)
	check(6, ktory.RawField, ktory.RawField, "选A", 1)
	check(7, ktory.RawField, ktory.RawField, "選B", 1)

	row := rowAt(2, ktory.BodyField)
	body := autospaceField(t, row, ktory.BodyField)
	if len(row.chips) != 1 || !body.inlineObjects || row.height < body.height {
		t.Fatalf("inline prose and tag did not share the row layout: %+v", row.paperRowLayout)
	}
	plainCaret := ui.ShapeText(body.value, body.font, 0).Caret(1)
	requireAutospaceNear(t, "body caret before inline tag", body.layout.Caret(1).X, plainCaret.X+body.font.Size/8)
	chip := row.chips[0].label
	tagFont := a.paper.style(a.paper.font, 12, 19, 400)
	plainTagWidth, _ := ui.ShapeText(".voice(音A)", tagFont, 0).Size()
	requireAutospaceNear(t, "tag chip text", chip.width, plainTagWidth)
	place(t, a, tt, 2, ktory.TagField, 0)
	rawBody := autospaceField(t, rowAt(2, ktory.BodyField), ktory.BodyField)
	if !rawBody.hasSuffix || !strings.Contains(rawBody.value, "音A") {
		t.Fatal("fixture did not expose raw tag syntax")
	}
	unspaced := shapeProse([]ui.Span{
		{Text: rawBody.value[:rawBody.suffix]},
		{Text: rawBody.value[rawBody.suffix:], Font: "monospace", Size: a.paper.s(14)},
	}, rawBody.font, 0, ui.Start, nil)
	wantWidth, _ := unspaced.Size()
	requireAutospaceNear(t, "mixed body and tag source spacing", rawBody.width, wantWidth+rawBody.font.Size/4)
	place(t, a, tt, 9, ktory.RawField, 0)
	check(9, ktory.RawField, ktory.RawField, "=== 节A ===", 0)

	tt.Key(ui.Ctrl, ui.Key3)
	a.doc.Editor.SetTranslationLanguages("zh", "ja")
	tt.Frame()
	check(1, ktory.TranslationField, originalField, "月A", 0)
	check(1, ktory.TranslationField, ktory.TranslationField, "月B", 0)
	check(2, ktory.TranslationField, originalField, "用K", 1)
	check(2, ktory.TranslationField, ktory.TranslationField, "第3章", 2)
	check(6, ktory.TranslationField, originalField, "选A", 1)
	check(6, ktory.TranslationField, ktory.TranslationField, "選B", 1)
	tt.Key(ui.Ctrl, ui.Key4)
	check(2, ktory.RawField, ktory.RawField, "yue: 用K .voice(音A)", 0)
}

func TestAutospacePreviewProse(t *testing.T) {
	a, tt := openTestLab(t, ": 一拍", 1200)
	if a.previewSession.client != nil {
		a.previewSession.client.close()
	}
	a.previewSession = previewSession{started: true, client: newPreviewTestClient()}
	p := &a.preview
	const name, line, secondary, choice, secondaryChoice = "月A", "用Ktory写剧本", "v2の仕様", "第3章", "選B"
	p.apply(coreReply{OK: true, Locale: "zh", SecondaryLocale: new("ja"), CurrentIndex: 1, Items: []coreItem{
		{Kind: "line", Text: line, SpeakerName: new(name), ActualLocale: "zh", RequestedLocale: "en", SecondaryText: new(secondary), SecondaryLocale: "ja"},
		{Kind: "choice", Pending: true, Options: []coreOption{{Text: choice, SecondaryText: new(secondaryChoice), SecondaryLocale: "ja"}}},
	}})
	tt.Frame()
	for _, spec := range []struct {
		label previewText
		value string
		font  ui.Font
		gaps  int
	}{
		{p.rows[0].name, name, styled(scriptFont("zh"), 13, 18, 500), 0},
		{p.rows[0].line, line, styled(scriptFont("zh"), 17, 17*1.8, 400), 2},
		{p.rows[0].secondary, secondary, styled(scriptFont("ja"), 14, 14*1.7, 400), 1},
		{p.pending.options[0].previewText, choice, italic(styled(scriptFont("zh"), 15, 24, 400)), 2},
		{p.pending.options[0].secondary, secondaryChoice, italic(styled(scriptFont("ja"), 13, 13*1.7, 400)), 1},
	} {
		w, _ := ui.ShapeText(spec.value, spec.font, 0).Size()
		requireAutospaceNear(t, spec.value, spec.label.box.W, w+float32(spec.gaps)*spec.font.Size/4)
	}
	row := p.rows[0]
	requireAutospaceNear(t, "preview badge after spaced line", row.badge.bounds.X, row.line.box.X+row.line.box.W+6)
	requireAutospaceNear(t, "preview row height", row.height, row.secondary.box.Y+row.secondary.box.H)
	if pos := p.pending.options[0].box; p.choiceAt(pos.X+pos.W/2, p.historyY+p.pending.y+pos.Y+pos.H/2-p.scrollY()) != 0 {
		t.Fatal("spaced choice is outside its hit target")
	}
}

func TestAutospaceCompositionAndPairFrames(t *testing.T) {
	const committed = "用K「第3章」"
	a, tt := openTestLab(t, ": "+committed, 1040)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	place(t, a, tt, 0, ktory.BodyField, len("用K"))
	tt.Key(0, ui.KeyDelete)
	row := a.paper.byID[a.doc.Editor.Cursor.Block]
	item := autospaceField(t, row, ktory.BodyField)
	base := ui.ShapeText(committed, item.font, 0)
	for i, span := range []ui.TextInputRange{{Start: 2, End: 3}, {Start: 6, End: 7}} {
		original, ok := base.InkBounds(span)
		frame := a.paper.pairCues.deletion.frames[i]
		if !ok || a.paper.pairCues.deletion.opacity.Value != 1 || frame.W == 0 {
			t.Fatal("pair confirmation did not record symbol geometry")
		}
		// InkBounds measures raster coverage, which can move by half a DIP
		// when the glyph's origin is fractional.
		want := item.x + row.shiftX() + original.X + original.W/2 + float32(1+2*i)*item.font.Size/4
		if abs(frame.X+frame.W/2-want) > .5 {
			t.Errorf("pair frame %d center = %g, want %g", i, frame.X+frame.W/2, want)
		}
	}
	tt.Compose("あB", 2)
	if a.paper.composed == nil || a.paper.composed.value != "用KあB「第3章」" {
		t.Fatal("IME fixture did not produce composed prose")
	}
	requireAutospaceWidth(t, *a.paper.composed, 3) // The three committed boundaries remain.
	requireSource(t, a, ": "+committed)
}

func TestAutospaceWrappedTranslationKeepsRowAndTypewriterGeometry(t *testing.T) {
	const viewport = 860
	font := styled(scriptFont("zh"), 15, 25, 400)
	room := manuscriptWidth(viewport)*.78 - paperGap
	var value string
	for n := 1; n <= 50; n++ {
		candidate := strings.Repeat("用K", n)
		w, _ := ui.ShapeText(candidate, font, 0).Size()
		if w <= room && w+float32(2*n-1)*font.Size/4 > room+1 {
			value = candidate
			break
		}
	}
	if value == "" {
		t.Fatal("could not find a line that wraps due to spacing")
	}
	a, tt := openTestLab(t, "@defaultLang: zh\n: "+value+"\n: 后一行", viewport)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	tt.Key(ui.Ctrl, ui.Key3)
	a.doc.Editor.SetTranslationLanguages("zh", "ja")
	place(t, a, tt, 1, ktory.TranslationField, 0)
	e := a.doc.Editor
	row := a.paper.byID[e.Cursor.Block]
	original, translated := autospaceField(t, row, originalField), autospaceField(t, row, ktory.TranslationField)
	plain := ui.ShapeText(value, original.font, original.room)
	if len(plain.Lines()) != 1 || len(original.lines) != 2 || row.untranslated.Value != 1 {
		t.Fatalf("untranslated row should have one additional visual line: plain %v, original %v", plain.Lines(), original.lines)
	}
	for _, line := range original.lines {
		if line.Rect.W > original.room+.02 {
			t.Errorf("wrapped line width %g exceeded %g", line.Rect.W, original.room)
		}
	}
	requireAutospaceNear(t, "translation position", translated.y, original.height+4)
	requireAutospaceNear(t, "untranslated mark height", float32(row.heightSpring.Value)-row.trailing, translated.y+translated.height)
	_, mid, ok := a.paper.documentGeometry(e.Cursor)
	if !ok {
		t.Fatal("missing translated caret geometry")
	}
	requireAutospaceNear(t, "typewriter line center", mid-a.paper.scrollY(), a.paper.viewportHeight/2)
}
