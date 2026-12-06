package main

import (
	"strings"

	"github.com/egoist/mygo/ui"
	ktory "ktory-lab"
)

func (p *paper) translationRow(e *ktory.Editor, block ktory.Block, row paperRowLayout) paperRowLayout {
	_, to := e.TranslationLanguages()
	pal := p.palette
	originalFont := p.style(scriptFont(block.SourceLocale), 15, 25, 400)
	translatedFont := p.style(scriptFont(to), 19, 34, 400)
	if block.Depth > 0 && block.Kind != ktory.Option {
		originalFont = p.style(scriptFont(block.SourceLocale), 13, 21, 400)
		translatedFont = p.style(scriptFont(to), 16, 29, 400)
	}
	if block.Kind == ktory.Option {
		originalFont, translatedFont = italic(originalFont), italic(translatedFont)
	}
	row.spacing = p.s(16)
	row.missing = block.Untranslated
	if block.Kind == ktory.SpeakerDeclaration {
		row.x, row.body = p.left, p.left
		row.spacing = 0
		pad := p.s(16)
		content := max(1, p.width-2*pad)
		column := content * .30
		id := p.text(block.SpeakerName, interfaceFont(p.s(13), p.s(24), 400), column, row.x+pad, 0,
			ui.Start, pal.speaker.Alpha(.60), ktory.StopField)
		original := p.text(block.Original, originalFont, column, row.x+pad+column, 0,
			ui.Start, pal.speaker, originalField)
		row.texts = append(row.texts, id, original)
		if cell, ok := block.Cell(ktory.TranslationField); ok {
			label := p.text(cell.Text, translatedFont, content*.40, row.x+pad+2*column, 0, ui.Start, pal.text, ktory.TranslationField)
			row.texts = append(row.texts, label)
		} else {
			row.stop = true
		}
		row.missing = false
		row.height = p.s(38)
		for _, label := range row.texts {
			row.height = max(row.height, label.height)
		}
		for i := range row.texts {
			row.texts[i].y = (row.height - row.texts[i].height) / 2
		}
		return row
	}
	room := max(1, row.right-row.body)
	if block.Line.IsBeat() && block.SpeakerName != "" {
		nameLocale := to
		if nameLocale == "" {
			nameLocale = block.Line.OriginalLocale
		}
		name := p.text(block.SpeakerName, p.style(scriptFont(nameLocale), 15, 25, 600), p.width*.22, row.x, 0,
			ui.End, pal.speaker, ktory.StopField)
		row.texts = append(row.texts, name)
		row.height = name.height
	}
	original := p.manuscript(block.Original, originalFont, room, row.body, 0, pal.speaker.Alpha(.85), originalField)
	if block.SourceFallback && block.SourceLocale != "" {
		original, row.sourceBadge = p.translationSourceBadge(original, previewLanguageName(block.SourceLocale))
	}
	row.texts = append(row.texts, original)
	row.height = max(row.height, original.height)
	sourceHeight := original.height
	if badge := row.sourceBadge; badge != nil {
		sourceHeight = max(sourceHeight, badge.bounds.Y+badge.bounds.H)
		row.height = max(row.height, sourceHeight)
	}
	if block.Kind == ktory.Option {
		p.addOptionTransfer(&row, original, block.Line.OptionTransfer)
		sourceHeight = row.height
	}
	next := sourceHeight + p.s(4)
	switch {
	case to == "":
		row.stop = true
	case block.TargetIsOriginal:
		row.stop = true
		hint := p.text("原文就是 "+previewLanguageName(block.Line.OriginalLocale), interfaceFont(p.s(12), p.s(21), 400),
			room, row.body, next, ui.Start, pal.speaker.Alpha(.60), ktory.StopField)
		row.texts = append(row.texts, hint)
		row.height = max(row.height, next+hint.height)
	case block.Multiline:
		row.stop = true
		hint := p.text("多行文字请到“演出”里改", interfaceFont(p.s(12), p.s(21), 400), room, row.body, next,
			ui.Start, pal.speaker, multilineHintField)
		row.multilineLink = ui.Rect{X: hint.x, Y: hint.y, W: hint.width, H: hint.height}
		row.texts = append(row.texts, hint)
		row.height = max(row.height, next+hint.height)
	default:
		cell, ok := block.Cell(ktory.TranslationField)
		if !ok {
			row.stop = true
			return row
		}
		label := p.manuscript(cell.Text, translatedFont, room, row.body, next, pal.text, ktory.TranslationField)
		row.texts = append(row.texts, label)
		row.height = max(row.height, next+label.height)
	}
	return row
}

// The review occupies one line even for a fenced original. Reserve the button
// before fitting the two labels so its hit area survives a narrow manuscript.
func (p *paper) addTranslationReview(row *paperRowLayout, old, locale string) {
	left, right := row.body, row.right
	bottom := row.height
	if row.kind == ktory.SpeakerDeclaration {
		left, right = row.x+p.s(16), right-p.s(16)
		bottom = 0
		for _, label := range row.texts {
			bottom = max(bottom, label.y+label.height)
		}
	}
	y := bottom + p.s(4)
	font := interfaceFont(p.s(12), p.s(20), 400)
	button := p.text("不用改", font, 0, 0, y, ui.Start, p.palette.text, ktory.StopField)
	button.x = right - button.width
	row.acknowledge = ui.Rect{X: button.x, Y: y, W: button.width, H: button.height}
	room := max(0, button.x-p.s(8)-left)
	prefix := p.ellipsize("原文改过，原来是：", font, room)
	label := p.text(prefix, font, 0, left, y, ui.Start, p.palette.speaker, ktory.StopField)
	if label.width <= room {
		row.texts = append(row.texts, label)
	}
	room -= label.width
	oldFont := p.style(scriptFont(locale), 13, 20, 400)
	if room >= p.shape("…", oldFont, 0, ui.Start).width {
		if i := strings.IndexAny(old, "\r\n"); i >= 0 {
			old = old[:i] + "…"
		}
		value := p.ellipsize(old, oldFont, room)
		row.texts = append(row.texts, p.text(value, oldFont, 0, left+label.width, y, ui.Start, p.palette.speaker.Alpha(.70), ktory.StopField))
	}
	row.texts = append(row.texts, button)
	row.height = max(row.height, y+button.height)
}

type paperSourceBadge struct {
	label  paperText
	bounds ui.Rect
}

func (p *paper) translationSourceBadge(original paperText, name string) (paperText, *paperSourceBadge) {
	font := interfaceFont(p.s(11), p.s(15), 400)
	label := p.text(name, font, 0, 0, 0, ui.Start, p.palette.speaker.Alpha(.60), ktory.StopField)
	gap, inset := p.s(6), p.s(5)
	badgeWidth := label.width + 2*inset
	room := original.room
	lastLine := func(text paperText) ui.Rect {
		if len(text.lines) == 0 {
			return ui.Rect{H: text.height}
		}
		return text.lines[len(text.lines)-1].Rect
	}
	line := lastLine(original)
	if line.X+line.W+gap+badgeWidth > room {
		original.room = max(1, room-gap-badgeWidth)
		original.shapedText = p.shapeThrough(original.value, original.font, original.room, original.align, original.spacingEnd)
		line = lastLine(original)
	}
	x, y := line.X+line.W+gap, line.Y+(line.H-label.height)/2
	if x+badgeWidth > room {
		x, y = 0, original.height
	}
	bounds := ui.Rect{X: original.x + x, Y: original.y + y, W: badgeWidth, H: label.height}
	label.x, label.y = bounds.X+inset, bounds.Y
	return original, &paperSourceBadge{label: label, bounds: bounds}
}

func (p *paper) drawTranslationSourceBadge(out *ui.Painter, badge *paperSourceBadge, x, y, alpha float32) {
	if badge != nil {
		out.Fill(offsetRect(badge.bounds, x, y), p.palette.speaker.Alpha(.08*alpha), p.s(4))
		p.drawText(out, badge.label, x, y, alpha)
	}
}

func (p *paper) prepareTranslationLayouts(layouts []paperRowLayout) {
	pad, headingHeight := p.s(16), p.s(22)
	for i := range layouts {
		row := &layouts[i]
		if row.kind != ktory.SpeakerDeclaration {
			continue
		}
		if i == 0 || layouts[i-1].kind != ktory.SpeakerDeclaration {
			p.shiftTranslationRow(row, pad+headingHeight)
			heading := p.text("说话人名", interfaceFont(p.s(12), headingHeight, 600), max(1, p.width-2*pad), p.left+pad, pad,
				ui.Start, p.palette.speaker, ktory.StopField)
			row.texts = append(row.texts, heading)
		}
		if i+1 == len(layouts) || layouts[i+1].kind != ktory.SpeakerDeclaration {
			row.height += 2 * pad
			row.trailing = pad
		}
	}
}

// Choice markers use IDs starting at -2. This hint has no source or selection.
const translationIntroID = -1

func (p *paper) translationIntro() paperRowLayout {
	label := p.text("在上方选择要译成的语言", interfaceFont(p.s(13), p.s(22), 400),
		max(1, p.width), p.left, 0, ui.Start, p.palette.speaker, ktory.StopField)
	return paperRowLayout{id: translationIntroID, x: p.left, body: p.left,
		right: p.left + p.width, height: p.s(28), texts: []paperText{label}}
}

func (p *paper) shiftTranslationRow(row *paperRowLayout, pad float32) {
	for i := range row.texts {
		row.texts[i].y += pad
	}
	if row.acknowledge.W > 0 {
		row.acknowledge.Y += pad
	}
	row.height += pad
}

func (p *paper) drawTranslationCard(out *ui.Painter, viewport ui.Rect, y float32) {
	first, last := p.speakersFirst, p.speakersLast
	if first == nil || last == nil {
		return
	}
	top := y + first.y
	bottom := y + last.y + float32(last.heightSpring.Value) - last.trailing
	out.Fill(ui.Rect{X: viewport.X + p.left, Y: top, W: p.width, H: max(0, bottom-top)}, p.palette.text.Alpha(.04), p.s(10))
}

func (p *paper) drawTranslationMark(out *ui.Painter, viewport ui.Rect, row *paperRow, y, height, opacity float32) {
	if row.translationMark.value <= 0 {
		return
	}
	color := untranslatedColor(p.palette.dark).Alpha(float32(row.translationMark.value) * opacity)
	out.Fill(ui.Rect{X: viewport.X + p.left - p.s(8), Y: y, W: p.s(2), H: max(0, height-row.trailing)}, color, p.s(1))
}

func (p *paper) drawTranslationPlaceholder(out *ui.Painter, text paperText, x, y, alpha float32) {
	if text.field != ktory.TranslationField || text.value != "" {
		return
	}
	label := p.shape("未译", text.font, text.room, ui.Start)
	out.TextLayout(label.layout, x+text.x, y+text.y, p.palette.text.Alpha(.26*alpha))
}
