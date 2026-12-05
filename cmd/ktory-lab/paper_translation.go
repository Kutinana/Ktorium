package main

import (
	"github.com/egoist/mygo/ui"
	ktory "ktory-lab"
)

func (p *paper) translationRow(e *ktory.Editor, block ktory.Block, row paperRowLayout) paperRowLayout {
	from, to := e.TranslationLanguages()
	pal := p.palette
	originalFont := p.style(scriptFont(from), 15, 25, 400)
	translatedFont := p.style(scriptFont(to), 19, 34, 400)
	if block.Depth > 0 && block.Kind != ktory.Option {
		originalFont = p.style(scriptFont(from), 13, 21, 400)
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
		name := p.text(block.SpeakerName, p.style(scriptFont(to), 15, 25, 600), p.width*.22, row.x, 0,
			ui.End, pal.speaker, ktory.StopField)
		row.texts = append(row.texts, name)
		row.height = name.height
	}
	original := p.text(block.Original, originalFont, room, row.body, 0, ui.Start, pal.speaker.Alpha(.85), originalField)
	row.texts = append(row.texts, original)
	row.height = max(row.height, original.height)
	next := original.height + p.s(4)
	switch {
	case to == "":
		row.stop = true
	case block.Multiline:
		row.stop = true
		hint := p.text("多行文字请到“演出”里改", interfaceFont(p.s(12), p.s(21), 400), room, row.body, next,
			ui.Start, pal.speaker, multilineHintField)
		row.texts = append(row.texts, hint)
		row.height = max(row.height, next+hint.height)
	default:
		cell, ok := block.Cell(ktory.TranslationField)
		if !ok {
			row.stop = true
			return row
		}
		label := p.text(cell.Text, translatedFont, room, row.body, next, ui.Start, pal.text, ktory.TranslationField)
		row.texts = append(row.texts, label)
		row.height = max(row.height, next+label.height)
	}
	return row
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
	if row.untranslated.Value <= 0 {
		return
	}
	color := untranslatedColor(p.palette.dark).Alpha(float32(row.untranslated.Value) * opacity)
	out.Fill(ui.Rect{X: viewport.X + p.left - p.s(8), Y: y, W: p.s(2), H: max(0, height-row.trailing)}, color, p.s(1))
}

func (p *paper) drawTranslationPlaceholder(out *ui.Painter, text paperText, x, y, alpha float32) {
	if text.field != ktory.TranslationField || text.value != "" {
		return
	}
	label := p.shape("未译", text.font, text.room, ui.Start)
	out.TextLayout(label.layout, x+text.x, y+text.y, p.palette.text.Alpha(.26*alpha))
}
