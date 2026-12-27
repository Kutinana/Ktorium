package main

import (
	"cmp"
	"encoding/binary"
	"math"
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
	"ktorium/internal/locale"
)

const (
	paperFontSize float32 = 19
	tagSourceSize float32 = 14
	beatLine      float32 = 34
	beatSpacing   float32 = 10
	branchSize    float32 = 16
	branchLine    float32 = 28
	branchSpacing float32 = 6
	rhythmLine    float32 = 20
	rhythmPadding float32 = 8
	choiceIndent  float32 = 32
	choiceInset   float32 = 14
	choicePad     float32 = 16
	choiceLoopPad float32 = 12
	choiceGap     float32 = 14
	choiceMargin  float32 = 18
	paperGap      float32 = 20
	paperMargin   float32 = chromeWorkspaceInset + previewMarkerOffset
)

const tagSourceFamily = "monospace"

func manuscriptWidth(viewport float32) float32 {
	return manuscriptWidthFor(viewport, ktory.Writing)
}

func manuscriptWidthFor(viewport float32, mode ktory.Mode, widths ...string) float32 {
	limit := float32(680)
	if mode == ktory.ScriptMode {
		limit = 880
	}
	if len(widths) > 0 {
		switch widths[0] {
		case "narrow":
			limit -= 80
		case "wide":
			limit += 120
		}
	}
	return max(0, min(limit, viewport-2*paperMargin))
}

func manuscriptLeft(viewport, width float32) float32 { return (viewport - width) / 2 }

const (
	originalField ktory.Field = 250 + iota
	multilineHintField
)

type ink struct{ fill, text ui.Color }
type scriptInk struct {
	speaker ui.Color
	tags    [5]ui.Color
}

type palette struct {
	dark                                               bool
	paper, text, speaker, muted, rule, tint, selection ui.Color
	tags                                               [5]ink
	script                                             scriptInk
}

func colors(dark bool) palette {
	p := palette{dark: dark}
	var tagColors [5][2]string
	var scriptTagColors [5]string
	if dark {
		p.paper, p.text, p.speaker = ui.Hex("#1C1B19"), ui.Hex("#E6E1D8"), ui.Hex("#A39B8E")
		p.tint, p.selection = ui.Hex("#322E28"), ui.Hex("#A6BCDA").Alpha(.27)
		tagColors = [5][2]string{{"#353D36", "#BDCEB6"}, {"#2F3945", "#B6C8E1"}, {"#45382A", "#DBC19E"}, {"#413749", "#D5BDE0"}, {"#3E3936", "#C5BAB1"}}
		p.script.speaker = ui.Hex("#E79A78")
		scriptTagColors = [5]string{ktory.Visual: "#8FC287", ktory.Audio: "#86B2E3", ktory.Timing: "#E2B26A", ktory.Flow: "#C59BE3", ktory.Other: "#BFB2A6"}
	} else {
		p.paper, p.text, p.speaker = ui.Hex("#F7F4EE"), ui.Hex("#2B2925"), ui.Hex("#6B645A")
		p.tint, p.selection = ui.Hex("#EBE5D9"), ui.Hex("#718CAC").Alpha(.23)
		tagColors = [5][2]string{{"#E2E9DC", "#455B43"}, {"#E1E9F1", "#3B5674"}, {"#F0E4D0", "#735431"}, {"#EBE2EF", "#624B73"}, {"#EAE4DF", "#665950"}}
		p.script.speaker = ui.Hex("#A8492B")
		scriptTagColors = [5]string{ktory.Visual: "#3E7A3A", ktory.Audio: "#2F6496", ktory.Timing: "#93600F", ktory.Flow: "#7A4C9C", ktory.Other: "#6E6259"}
	}
	p.muted, p.rule = p.speaker.Alpha(.78), p.text.Alpha(.12)
	for i, pair := range tagColors {
		p.tags[i] = ink{ui.Hex(pair[0]), ui.Hex(pair[1])}
		p.script.tags[i] = ui.Hex(scriptTagColors[i])
	}
	return p
}

func (p palette) choiceFill() ui.Color {
	if p.dark {
		return p.text.Alpha(.05)
	}
	return p.text.Alpha(.04)
}

func scriptFont(language string) ui.Font {
	family := "Noto Serif SC, Source Han Serif SC, Source Han Serif, Yu Mincho, SimSun, Songti SC, serif"
	language = locale.Normalize(language)
	switch {
	case locale.IsTraditionalChinese(language):
		family = "Noto Serif TC, Source Han Serif TC, Source Han Serif, PingFang TC, PMingLiU, Songti TC, serif"
	case locale.Primary(language) == "ja":
		family = "Noto Serif JP, Source Han Serif, Yu Mincho, SimSun, serif"
	}
	return ui.Font{Family: family, Lang: language, Size: paperFontSize, Weight: 400, LineHeight: beatLine / paperFontSize}
}

func (p *paper) manuscriptFont(language string) ui.Font {
	font := scriptFont(language)
	if p.settings.PaperFont == "sans" {
		font.Family = "Noto Sans SC, Source Han Sans SC, Microsoft YaHei UI, PingFang SC, sans-serif"
		switch {
		case locale.IsTraditionalChinese(font.Lang):
			font.Family = "Noto Sans TC, Source Han Sans TC, Microsoft JhengHei UI, PingFang TC, sans-serif"
		case locale.Primary(font.Lang) == "ja":
			font.Family = "Noto Sans JP, Source Han Sans, Yu Gothic UI, Meiryo, sans-serif"
		}
	}
	return font
}

type textSpec struct {
	text       string
	font       ui.Font
	width      float32
	align      ui.Align
	spacingEnd int
}

type shapedText struct {
	layout        *ui.TextLayout
	lines         []ui.TextLine
	width, height float32
}

type cachedText struct {
	text  string
	shape shapedText
}

type chipLayoutSpec struct {
	text       string
	spacingEnd int
	hasBody    bool
	font       ui.Font
	room       float32
	descent    float32
	count      int
	dims       [4][2]float32
	extraDims  string
}

type cachedChipLayout struct {
	text      string
	extraDims string
	shape     shapedText
	boxes     []ui.Rect
}

type paperText struct {
	shapedText
	value      string
	x, y, room float32
	font       ui.Font
	align      ui.Align
	color      ui.Color
	field      ktory.Field
	spacingEnd int // byte offset where eligible prose ends
	script     *scriptTextLayout
	wraps      []scriptWrap
	// origin is the offset of the display substring inside its source cell.
	// suffix is the byte position where an expanded inline tag cell starts.
	origin, suffix int
	hasSuffix      bool
	inlineObjects  bool
	atomic         bool
	sourceLen      int
}

type paperChip struct {
	label  shapedText
	box    ui.Rect
	ink    ink
	field  ktory.Field
	offset int
}

type paperRowLayout struct {
	id, owner, sectionID      int
	lineIndex                 int
	kind                      ktory.Kind
	x, right, body, height    float32
	indent, spacing, trailing float32
	choice                    ktory.ChoiceMarker
	choiceID                  int
	choiceOutside             float32
	texts                     []paperText
	chips                     []paperChip
	rule, section, stop       bool
	sectionNameRange          ktory.TextRange
	raw                       bool
	missing                   bool
	sourceBadge               *paperSourceBadge
	flow                      paperFlow
	transfer                  paperTransfer
	multilineLink             ui.Rect
	loopCaption               paperText
	loop, repeat              bool
	repeatIcon                ui.Rect
	lineNumber                paperText
	flowName                  paperFlowName
	choiceInput               bool
}

type paperPreedit struct {
	Text       string
	Start, End int
	Caret      int
}

// italic is how option text is set (spec §4). CJK serif faces have no italic,
// so the platform text engine slants the upright glyphs.
func italic(font ui.Font) ui.Font {
	font.Italic = true
	return font
}

func styled(font ui.Font, size, line float32, weight int) ui.Font {
	font.Size, font.LineHeight, font.Weight = size, line/size, weight
	return font
}

func (p *paper) s(px float32) float32 {
	if p.zoom == 0 {
		return px
	}
	return px * p.zoom
}

func (p *paper) style(font ui.Font, size, line float32, weight int) ui.Font {
	return styled(font, p.s(size), p.s(line), weight)
}

func (p *paper) leading(px float32) float32 {
	switch p.settings.LineSpacing {
	case "compact":
		return p.s(px) * .9
	case "loose":
		return p.s(px) * 1.12
	default:
		return p.s(px)
	}
}

func (p *paper) proseStyle(locale string, size, line float32, weight int) ui.Font {
	return applyFontFace(styled(p.manuscriptFont(locale), p.s(size), p.leading(line), weight), p.customFont)
}

// A localized name may use a different script than the body. Keep its
// existing metrics and user-selected typeface when switching the fallback.
func (p *paper) speakerFont(font ui.Font, language string) ui.Font {
	if language != "" && language != font.Lang {
		face := applyFontFace(p.manuscriptFont(language), p.customFont)
		font.Family, font.Lang = face.Family, face.Lang
	}
	return font
}

func (p *paper) shape(value string, font ui.Font, width float32, align ui.Align) shapedText {
	return p.shapeThrough(value, font, width, align, 0)
}

func shapeProse(spans []ui.Span, font ui.Font, width float32, align ui.Align, gaps []int) *ui.TextLayout {
	return ui.ShapeRichTextWithGaps(spans, font, width, align, gaps, font.Size*.25)
}

func (p *paper) shapeThrough(value string, font ui.Font, width float32, align ui.Align, spacingEnd int) shapedText {
	spec := textSpec{value, font, width, align, spacingEnd}
	if cached, ok := p.layouts[spec]; ok {
		return cached.shape
	}
	cached, ok := p.previousLayouts[spec]
	if !ok {
		// A layout can survive many edits. Give its span and cache key
		// an owned copy of just the shaped text.
		value = strings.Clone(value)
		layout := shapeProse([]ui.Span{{Text: value}}, font, width, align, autospaceOffsets(nil, value[:spacingEnd], 0))
		w, h := layout.Size()
		cached = cachedText{value, shapedText{layout: layout, lines: layout.Lines(), width: w, height: h}}
	}
	if p.layouts == nil {
		p.layouts = make(map[textSpec]cachedText)
	}
	spec.text = cached.text
	p.layouts[spec] = cached
	return cached.shape
}

type cachedTagText struct {
	spec  textSpec
	ink   ui.Color
	shape shapedText
}

func (p *paper) tagSourceSpan(text string) ui.Span {
	return ui.Span{Text: text, Font: tagSourceFamily, Size: p.s(tagSourceSize), Color: p.palette.muted}
}

func (p *paper) shapeTagText(body, tags string, font ui.Font, width float32) shapedText {
	spec := textSpec{body + tags, font, width, ui.Start, len(body)}
	ink := p.palette.muted
	if p.tagText.spec == spec && p.tagText.ink == ink {
		return p.tagText.shape
	}
	// The active row is usually the only expanded tag source. Keep this
	// layout separate from the manuscript cache used by ordinary typing.
	layout := shapeProse([]ui.Span{{Text: body}, p.tagSourceSpan(tags)}, font, width, ui.Start,
		autospaceOffsets(nil, body, 0))
	w, h := layout.Size()
	shape := shapedText{layout: layout, lines: layout.Lines(), width: w, height: h}
	p.tagText = cachedTagText{spec, ink, shape}
	return shape
}

func (p *paper) text(value string, font ui.Font, width, x, y float32, align ui.Align, color ui.Color, field ktory.Field) paperText {
	return p.textThrough(value, font, width, x, y, align, color, field, 0)
}

func (p *paper) manuscript(value string, font ui.Font, width, x, y float32, color ui.Color, field ktory.Field) paperText {
	return p.textThrough(value, font, width, x, y, ui.Start, color, field, len(value))
}

func manuscriptText(value string, font ui.Font, width, x, y float32, color ui.Color, field ktory.Field) paperText {
	return paperText{
		value: value, spacingEnd: len(value),
		x: x, y: y, room: width, font: font, align: ui.Start, color: color, field: field, sourceLen: len(value),
	}
}

func (p *paper) textThrough(value string, font ui.Font, width, x, y float32, align ui.Align, color ui.Color, field ktory.Field, spacingEnd int) paperText {
	return paperText{
		shapedText: p.shapeThrough(value, font, width, align, spacingEnd), value: value, spacingEnd: spacingEnd,
		x: x, y: y, room: width, font: font, align: align, color: color, field: field, sourceLen: len(value),
	}
}

func (t paperText) index(pos ktory.Position) (int, bool) {
	switch {
	case t.hasSuffix && pos.Field == ktory.TagField:
		return t.suffix + min(max(pos.Offset, 0), len(t.value)-t.suffix), true
	case pos.Field != t.field:
		return 0, false
	case t.atomic:
		if pos.Offset <= t.origin && t.sourceLen > 0 {
			return 0, true
		}
		return len(t.value), true
	default:
		end := len(t.value)
		if t.hasSuffix {
			end = t.suffix
		}
		return min(end, max(0, pos.Offset-t.origin)), true
	}
}

func (t paperText) bound(byteOffset int, affinity ui.TextAffinity) (ui.Rect, float32) {
	offset := t.displayIndex(byteOffset, affinity)
	rect := t.layout.CaretAt(t.visualCaret(offset, affinity))
	if t.field == ktory.SpeakerField && t.value == "" {
		rect.X = t.room
	}
	h := t.font.Size * 25 / 19
	for _, line := range t.lines {
		if math.Abs(float64(line.Rect.Y-rect.Y)) < .1 {
			return ui.Rect{X: t.x + rect.X, Y: t.y + line.Baseline - h*.78, W: 2, H: h},
				t.y + line.Rect.Y + line.Rect.H/2
		}
	}
	return ui.Rect{X: t.x + rect.X, Y: t.y + rect.Y, W: 2, H: h}, t.y + rect.Y + rect.H/2
}

func (t paperText) visualCaret(offset int, affinity ui.TextAffinity) ui.TextCaretPosition {
	if t.inlineObjects && offset == ui.UTF16Len(t.value) {
		// At a soft boundary between prose and decoration, keep the
		// editable body's endpoint with the prose.
		affinity = ui.TextUpstream
	}
	return ui.TextCaretPosition{Index: offset, Affinity: affinity}
}

func (t paperText) position(id int, point ui.Point) (ktory.Position, ui.TextAffinity) {
	hit := t.layout.PositionAt(ui.Point{X: point.X - t.x, Y: point.Y - t.y})
	return t.sourcePosition(id, hit.Index), hit.Affinity
}

func (t paperText) sourcePosition(id, index int) ktory.Position {
	field := t.field
	offset := t.sourceOffset(index)
	switch {
	case t.atomic:
		if offset > 0 {
			offset = t.sourceLen
		}
		offset += t.origin
	case t.hasSuffix && offset > t.suffix:
		field, offset = ktory.TagField, offset-t.suffix
	default:
		offset += t.origin
	}
	return ktory.Position{Block: id, Field: field, Offset: offset}
}

func lineSlice(e *ktory.Editor, start, end int) string {
	if start < 0 || end < start || end > len(e.Text) {
		return ""
	}
	return e.Text[start:end]
}

func (p *paper) ellipsize(value string, font ui.Font, width float32) string {
	if p.shape(value, font, 0, ui.Start).width <= width {
		return value
	}
	var offsets []int
	for i := range value {
		offsets = append(offsets, i)
	}
	keep := sort.Search(len(offsets), func(i int) bool {
		return p.shape(value[:offsets[i]]+"…", font, 0, ui.Start).width > width
	})
	keep = max(0, min(keep-1, len(offsets)-1))
	return value[:offsets[keep]] + "…"
}

func (p *paper) block(e *ktory.Editor, block ktory.Block, owners map[int]int, sectionIndent int) paperRowLayout {
	line := block.Line
	owner := block.ID
	if id, ok := owners[line.Owner]; ok && !block.Draft && !block.Rule {
		owner = id
	}
	row := paperRowLayout{id: block.ID, owner: owner, kind: block.Kind, right: p.left + p.width, lineIndex: block.LineIndex}
	if line.Kind == ktory.Section {
		row.sectionNameRange = ktory.TextRange{Start: line.BodyStart - line.Start, End: line.BodyEnd - line.Start}
	}
	if e.Mode == ktory.ScriptMode {
		return p.scriptRow(e, block, row)
	}
	if !block.Rule {
		row.sectionID = owners[line.SectionStart]
	}
	width := p.width
	depth := float32(block.Depth) * p.s(choiceIndent)
	if e.Mode == ktory.Performance {
		// In the source view beats use indentation relative to their section.
		// Raw cells draw their original leading whitespace directly.
		depth = float32(max(0, line.Indent-sectionIndent)) * p.s(9)
	}
	row.indent = depth
	row.x = p.left + min(depth, max(0, width*.78-p.s(paperGap+72)))
	row.body = row.x + width*.22 + p.s(paperGap)
	room := max(1, row.right-row.body)
	if block.Rule {
		row.rule, row.choice, row.choiceID = true, block.Choice, block.ChoiceID
		row.height = p.s(choicePad)
		if block.Choice == ktory.ChoiceGap {
			row.height = p.s(choiceGap)
		}
		row.loop = block.ChoiceLoop
		if row.loop && e.Mode != ktory.Performance {
			row.height += p.s(choiceLoopPad)
			row.loopCaption = p.text(choiceLoopLabel(block.ChoiceLoopLimit), interfaceFont(p.s(12), p.s(16), 400),
				0, 0, p.s(6), ui.Start, p.palette.speaker.Alpha(.6), ktory.StopField)
			row.loopCaption.x = row.right - row.loopCaption.width
		}
		return row
	}
	if block.Kind == ktory.Option && e.Mode != ktory.Performance {
		row.repeat = block.RepeatOption
		row.repeatIcon = ui.Rect{X: row.body - p.s(paperGap+12), Y: p.s(11), W: p.s(12), H: p.s(12)}
	}
	if e.Mode == ktory.TranslationMode && (line.IsBeat() || block.Kind == ktory.Option || block.Kind == ktory.SpeakerDeclaration) {
		return p.translationRow(e, block, row)
	}
	if block.Draft && block.Kind == ktory.Option {
		row.choiceInput = true
		return p.optionRow(block, row, room)
	}
	if block.Flow != 0 {
		return p.flowNameRow(e, block, row)
	}
	if block.Draft || line.IsBeat() {
		return p.beat(e, block, row)
	}
	pal := p.palette
	rawActive := e.Cursor.Block == block.ID || e.InSelection(block.ID) || p.search.rawPerformance(block.ID)
	if line.IsTransfer() && (e.Mode != ktory.Performance || !rawActive) {
		return p.transferRow(e, block, row, room)
	}
	if e.Mode != ktory.Performance {
		if _, ok := block.Cell(ktory.OptionField); ok {
			return p.optionRow(block, row, room)
		}
		row.stop = true
		switch block.Kind {
		case ktory.Option:
			row.height = p.s(beatLine)
			p.addOptionTransfer(&row, paperText{}, block.Line.OptionTransfer)
		case ktory.Section:
			font := p.style(p.font, 14, 25, 500)
			available := max(1, width-p.s(88))
			var suffix paperText
			if e.Mode == ktory.Writing && !locale.Equal(line.OriginalLocale, e.Script.Language) {
				language := " · " + scriptLanguageName(line.OriginalLocale)
				suffix = p.text(language, p.style(p.font, 12, 25, 400), 0, 0, p.s(28), ui.Start, pal.speaker.Alpha(.60), ktory.StopField)
				available = max(1, available-suffix.width)
			}
			name := p.ellipsize(lineSlice(e, line.BodyStart, line.BodyEnd), font, available)
			label := p.text(name, font, 0, 0, p.s(28), ui.Start, pal.muted, ktory.StopField)
			label.x = p.left + (width-label.width-suffix.width)/2
			row.texts, row.height, row.section = []paperText{label}, p.s(28+25+14), true
			if suffix.value != "" {
				suffix.x = label.x + label.width
				if len(label.lines) != 0 && len(suffix.lines) != 0 {
					suffix.y += label.lines[0].Baseline - suffix.lines[0].Baseline
				}
				row.texts = append(row.texts, suffix)
			}
			row.x = p.left
		case ktory.Command:
			names := make([]string, 0, len(line.Tags))
			for _, tag := range line.Tags {
				names = append(names, tag.Name)
			}
			label := strings.Join(names, " · ")
			if label == "" {
				label = lineSlice(e, line.BodyStart, line.BodyEnd)
			}
			p.addMarker(&row, "#", rhythmLine)
			font := p.style(p.font, 12, 20, 400)
			label = p.ellipsize(label, font, room)
			padding := p.s(rhythmPadding)
			row.texts[0].y = padding
			row.texts = append(row.texts, p.text(label, font, 0, row.body, padding, ui.Start, pal.speaker.Alpha(.60), ktory.StopField))
			row.height = p.s(rhythmLine) + 2*padding
		default:
			row.height = p.s(rhythmLine)
		}
		return row
	}

	cell, _ := block.Cell(ktory.RawField)
	active := rawActive
	row.raw = active
	if !active {
		switch block.Kind {
		case ktory.Command, ktory.Attachment:
			if len(line.Tags) > 0 {
				if block.Kind == ktory.Command {
					p.addMarker(&row, "#", rhythmLine)
				}
				p.addChips(&row, e, line.Tags, nil, cell.Start, ktory.RawField)
				return row
			}
		case ktory.Option:
			p.addMarker(&row, lineSlice(e, line.ContentStart, line.ContentStart+1), beatLine)
			value, start, end := e.OriginalOption(block)
			font := italic(p.proseStyle(cmp.Or(block.SourceLocale, line.OriginalLocale), paperFontSize, beatLine, 400))
			var label paperText
			if len(line.Tags) > 0 {
				label = manuscriptText(value, font, room, row.body, 0, pal.text, ktory.RawField)
			} else {
				label = p.manuscript(value, font, room, row.body, 0, pal.text, ktory.RawField)
			}
			label.atomic = block.OptionLine != block.LineIndex
			if label.atomic {
				start, end = line.BodyStart, line.BodyEnd
			}
			label.origin, label.sourceLen = start-cell.Start, end-start
			row.height = max(p.leading(beatLine), label.height)
			if len(line.Tags) > 0 {
				p.addChips(&row, e, line.Tags, &label, cell.Start, ktory.RawField)
			} else {
				row.texts = append(row.texts, label)
			}
			return row
		case ktory.Translation, ktory.OptionTranslation:
			code := line.Language
			font := p.style(p.font, 11, 21, 600)
			textFont, height := p.proseStyle(code, 14, 24, 400), p.leading(24)
			if block.Kind == ktory.OptionTranslation {
				textFont, height = italic(p.proseStyle(code, branchSize, branchLine, 400)), p.leading(branchLine)
			}
			name := p.ellipsize(scriptLanguageName(code), font, max(1, room*.45-p.s(12)))
			badge := p.shape(name, font, 0, ui.Start)
			badgeW := badge.width + p.s(12)
			row.chips = []paperChip{{label: badge, box: ui.Rect{X: row.body, Y: (height - p.s(20)) / 2, W: badgeW, H: p.s(20)},
				ink: ink{pal.tint, pal.muted}, field: ktory.RawField, offset: max(0, line.BodyStart-cell.Start)}}
			label := p.manuscript(lineSlice(e, line.BodyStart, line.BodyEnd),
				textFont, max(1, room-badgeW-p.s(9)), row.body+badgeW+p.s(9), 0, pal.muted, ktory.RawField)
			label.origin = max(0, line.BodyStart-cell.Start)
			row.texts, row.height = []paperText{label}, max(height, label.height)
			return row
		}
	}

	font, color := p.style(p.font, 15, 27, 400), pal.text
	content := lineSlice(e, line.ContentStart, line.End)
	switch {
	case block.Kind == ktory.Command || block.Kind == ktory.Attachment ||
		block.Kind == ktory.SpeakerDeclaration && line.Owner >= 0 ||
		block.Kind == ktory.Unknown && (strings.HasPrefix(content, ".") || strings.HasPrefix(content, "#")):
		// A new tag line can stay unclassified until editing is finished.
		font, color = p.style(ui.Font{Family: tagSourceFamily, Lang: p.font.Lang}, tagSourceSize, 27, 400), pal.muted
	case block.Kind == ktory.Header || block.Kind == ktory.LanguageDeclaration || block.Kind == ktory.SpeakerDeclaration:
		font, color = p.style(p.font, 13, 23, 400), pal.muted
	case block.Kind == ktory.Blank:
		font = p.style(p.font, 15, 16, 400)
	}
	// The bytes in a raw cell include its indentation already.
	row.x = p.left
	row.body = row.x + width*.22 + p.s(paperGap)
	label := p.text(cell.Text, font, max(1, row.right-row.body), row.body, 0, ui.Start, color, ktory.RawField)
	row.texts, row.height = []paperText{label}, max(font.Size*font.LineHeight, label.height)
	return row
}

func (p *paper) optionRow(block ktory.Block, row paperRowLayout, room float32) paperRowLayout {
	cell, _ := block.Cell(ktory.OptionField)
	font := italic(p.proseStyle(cmp.Or(block.SourceLocale, block.Line.OriginalLocale), paperFontSize, beatLine, 400))
	label := p.manuscript(cell.Text, font, room, row.body, 0, p.palette.text, ktory.OptionField)
	row.texts, row.height = []paperText{label}, max(p.leading(beatLine), label.height)
	p.addOptionTransfer(&row, label, block.Line.OptionTransfer)
	if row.choiceInput && cell.Text == "" {
		placeholder := p.text(block.Flow.Placeholder(), font, room, row.body, 0, ui.Start,
			p.palette.text.Alpha(.26), ktory.StopField)
		row.texts = append(row.texts, placeholder)
	}
	return row
}

func choiceLoopLabel(limit int) string {
	if limit > 0 {
		return messages().PaperLoopLimit(limit)
	}
	return messages().PaperLoop()
}

func (p *paper) addMarker(row *paperRowLayout, marker string, height float32) {
	label := p.text(marker, p.style(p.font, 12, height, 500), p.width*.22, row.x, 0, ui.End,
		p.palette.speaker.Alpha(.48), ktory.StopField)
	row.texts = append(row.texts, label)
}

func (p *paper) beat(e *ktory.Editor, block ktory.Block, row paperRowLayout) paperRowLayout {
	room := max(1, row.right-row.body)
	speaker, _ := block.Cell(ktory.SpeakerField)
	body, _ := block.Cell(ktory.BodyField)
	typing := e.SpeakerTyping && e.Cursor.Block == block.ID && e.Cursor.Field == ktory.SpeakerField
	locale := block.Line.OriginalLocale
	font, lineHeight := p.proseStyle(locale, paperFontSize, beatLine, 400), p.leading(beatLine)
	row.spacing = p.leading(beatSpacing)
	if block.Depth > 0 {
		font, lineHeight = p.proseStyle(locale, branchSize, branchLine, 400), p.leading(branchLine)
		row.spacing = p.leading(branchSpacing)
	}
	nameFont := p.speakerFont(font, block.SpeakerLocale)
	name := p.text(speaker.Text, styled(nameFont, font.Size, lineHeight, 600), p.width*.22, row.x, 0, ui.End,
		p.palette.speaker, ktory.SpeakerField)
	name.atomic, name.sourceLen = !typing, max(0, speaker.End-speaker.Start)
	row.texts = append(row.texts, name)
	row.height = max(lineHeight, name.height)
	if e.Mode == ktory.Performance {
		if tags, ok := block.Cell(ktory.TagField); ok {
			if e.Cursor.Block == block.ID && e.Cursor.Field == ktory.TagField || e.InSelection(block.ID) || p.search.rawPerformance(block.ID) {
				label := manuscriptText(body.Text+tags.Text, font, room, row.body, 0, p.palette.text, ktory.BodyField)
				label.spacingEnd = len(body.Text)
				label.shapedText = p.shapeTagText(body.Text, tags.Text, font, room)
				label.suffix, label.hasSuffix = len(body.Text), true
				row.raw = true
				row.texts = append(row.texts, label)
				row.height = max(row.height, label.height)
				return row
			} else if len(block.Line.Tags) > 0 {
				label := manuscriptText(body.Text, font, room, row.body, 0, p.palette.text, ktory.BodyField)
				p.addChips(&row, e, block.Line.Tags, &label, tags.Start, ktory.TagField)
				return row
			}
		}
	}
	label := p.manuscript(body.Text, font, room, row.body, 0, p.palette.text, ktory.BodyField)
	row.texts = append(row.texts, label)
	row.height = max(row.height, label.height)
	return row
}

func (p *paper) shapeChips(spec chipLayoutSpec, dims [][2]float32) cachedChipLayout {
	if cached, ok := p.chipLayouts[spec]; ok {
		return cached
	}
	cached, ok := p.previousChipLayouts[spec]
	if !ok {
		text := strings.Clone(spec.text)
		extraDims := strings.Clone(spec.extraDims)
		spans := make([]ui.Span, 0, len(dims)*2+2)
		if spec.hasBody {
			spans = append(spans, ui.Span{Text: text}, ui.Span{Text: " "})
		}
		for i, dim := range dims {
			if i > 0 {
				spans = append(spans, ui.Span{Text: " "})
			}
			spans = append(spans, ui.Span{Text: "\uFFFC", ObjectWidth: dim[0], ObjectHeight: dim[1], ObjectDescent: spec.descent})
		}
		var gaps []int
		if spec.hasBody {
			gaps = autospaceOffsets(nil, text[:spec.spacingEnd], 0)
		}
		layout := shapeProse(spans, spec.font, spec.room, ui.Start, gaps)
		w, h := layout.Size()
		objects := layout.Objects()
		boxes := make([]ui.Rect, len(objects))
		for i, object := range objects {
			boxes[i] = object.Rect
		}
		cached = cachedChipLayout{
			text:      text,
			extraDims: extraDims,
			shape:     shapedText{layout: layout, lines: layout.Lines(), width: w, height: h},
			boxes:     boxes,
		}
	}
	if p.chipLayouts == nil {
		p.chipLayouts = make(map[chipLayoutSpec]cachedChipLayout)
	}
	spec.text = cached.text
	spec.extraDims = cached.extraDims
	p.chipLayouts[spec] = cached
	return cached
}

func (p *paper) addChips(row *paperRowLayout, e *ktory.Editor, tags []ktory.Tag, body *paperText, start int, field ktory.Field) {
	room := max(1, row.right-row.body)
	font := p.style(p.font, 12, 19, 400)
	shapeFont := p.style(p.font, 15, 25, 400)
	descent := p.s(5)
	spec := chipLayoutSpec{
		font:    shapeFont,
		room:    room,
		descent: descent,
		count:   len(tags),
	}
	if body != nil {
		spec.text = body.value
		spec.spacingEnd = body.spacingEnd
		spec.hasBody = true
		spec.font = body.font
	}
	chips := make([]paperChip, len(tags))
	var inlineDims [4][2]float32
	dims := inlineDims[:0]
	if len(tags) > len(inlineDims) {
		dims = make([][2]float32, 0, len(tags))
	}
	var extraBuf []byte
	if len(tags) > len(spec.dims) {
		extraBuf = make([]byte, 0, (len(tags)-len(spec.dims))*8)
	}
	for i, tag := range tags {
		raw := e.LineSlice(row.lineIndex, tag.Start, tag.End)
		label := p.shape(raw, font, max(1, room-p.s(14)), ui.Start)
		w := min(room, label.width+p.s(14))
		h := max(p.s(20), label.height+p.s(2))
		dim := [2]float32{w, h - descent}
		dims = append(dims, dim)
		if i < len(spec.dims) {
			spec.dims[i] = dim
		} else {
			extraBuf = binary.LittleEndian.AppendUint32(extraBuf, math.Float32bits(dim[0]))
			extraBuf = binary.LittleEndian.AppendUint32(extraBuf, math.Float32bits(dim[1]))
		}
		chips[i] = paperChip{label: label, ink: p.palette.tags[tag.Category], field: field, offset: max(0, tag.Start-start)}
	}
	if len(extraBuf) > 0 {
		spec.extraDims = string(extraBuf)
	}
	cached := p.shapeChips(spec, dims)
	for i, box := range cached.boxes {
		if i < len(chips) {
			box.X += row.body
			chips[i].box = box
		}
	}
	row.chips = chips
	if body != nil {
		// Keep the body's coordinate system for taps and selection while
		// the retained inline objects supply the placement of its tags.
		body.shapedText = cached.shape
		body.inlineObjects = true
		row.texts = append(row.texts, *body)
		row.height = max(row.height, cached.shape.height)
	} else {
		row.height = max(p.s(25), cached.shape.height)
	}
}
