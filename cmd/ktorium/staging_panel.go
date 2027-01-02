package main

import (
	"fmt"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
	"ktorium/internal/stage"
	"ktorium/internal/stagingux"
	"ktorium/locales"
)

type stagingRow struct {
	label, description string
	tag                stage.TagDefinition
	value              string
}

type stagingPanel struct {
	stagingux.State
	editor           *ktory.Editor
	text             string
	rows             []stagingRow
	param            stage.TagParam
	arg              stagingux.Argument
	footer, portrait string
	pending          bool
	firstRow, count  int
	hit              ui.Rect
	index            stage.AssetIndex
}

type stagingSite struct {
	stagingux.Site
	base  int
	block ktory.Block
}

func (a *lab) stagingSite() (stagingSite, bool) {
	e := a.doc.Editor
	if e.Mode != ktory.Performance || e.Cursor != e.Anchor || a.client.marked != nil {
		return stagingSite{}, false
	}
	b, ok := e.CursorBlock()
	if !ok || b.Line.Kind == ktory.RawContinuation {
		return stagingSite{}, false
	}
	site := stagingSite{base: b.Line.Start, block: b}
	if b.Draft {
		cell, exists := b.Cell(e.Cursor.Field)
		if exists && cell.Text == "" && (e.Cursor.Field == ktory.SpeakerField || e.Cursor.Field == ktory.BodyField) {
			site.Field = stagingux.Draft
			return site, true
		}
		return stagingSite{}, false
	}
	cell, ok := b.Cell(e.Cursor.Field)
	if !ok || !cell.Editable {
		return stagingSite{}, false
	}
	site.Source = e.LineSlice(b.LineIndex, b.Line.Start, b.Line.End)
	site.Content = cell.Start - site.base
	site.Caret = site.Content + e.Cursor.Offset
	switch e.Cursor.Field {
	case ktory.BodyField:
		site.Field, site.AtEnd = stagingux.Body, e.Cursor.Offset == len(cell.Text)
		if site.AtEnd && len(b.Line.Tags) != 0 {
			// The first space before a chip belongs to its separator. Extra
			// whitespace typed at the body boundary is still an insertion site.
			tagStart := b.Line.Tags[0].Start - site.base
			if tagStart-site.Caret > 1 && onlyStagingSpace(site.Source[site.Caret:tagStart]) {
				site.Caret = tagStart - 1
			}
		}
	case ktory.TagField:
		site.Field = stagingux.Tags
	case ktory.RawField:
		site.Field, site.Content = stagingux.Raw, b.Line.ContentStart-site.base
	default:
		return stagingSite{}, false
	}
	return site, true
}

func onlyStagingSpace(text string) bool { return strings.Trim(text, " \t") == "" }

func (a *lab) stagingOpen(typed bool, at time.Time) bool {
	a.refreshStageManifest(at)
	site, ok := a.stagingSite()
	if !ok {
		return false
	}
	if arg, ok := site.Argument(); ok {
		// A literal period in a parameter is still input, such as the
		// decimal point in a duration. Only the shortcut opens it here.
		return !typed && a.stagingOpenArgument(site, arg, false, at)
	}
	if !site.CanInsert(a.preview.stageCatalog) {
		return false
	}
	e, p := a.doc.Editor, &a.staging
	fromBody, fromDraft := site.Field == stagingux.Body, site.Field == stagingux.Draft
	start := site.base + site.Caret
	if site.Field == stagingux.Draft {
		if !e.StartStageTag(at) {
			return false
		}
		site, ok = a.stagingSite()
		if !ok {
			return true
		}
		start = site.base + site.Caret - 1
	} else if typed {
		if !e.EditStageTag(start, start, ".", start+1, e.Cursor.Field, at, true) {
			return false
		}
	}
	p.editor = e
	p.Open(stagingux.ChooseTag, e.Cursor.Block, start, fromBody)
	if typed || fromDraft {
		p.End++
	}
	a.refreshStaging(at)
	return true
}

func (a *lab) stagingOpenArgument(site stagingSite, arg stagingux.Argument, fromBody bool, at time.Time) bool {
	a.refreshStageManifest(at)
	tag, ok := a.preview.stageCatalog.LookupCompletion(arg.Tag)
	_, param := stagingux.Parameter(tag, arg)
	if !ok || !param {
		return false
	}
	p := &a.staging
	p.editor = a.doc.Editor
	p.Open(stagingux.ChooseArgument, site.block.ID, site.base+arg.Start, fromBody)
	p.portrait = ""
	if strings.EqualFold(arg.Tag, "expression") {
		p.portrait = p.editor.StagePortrait(site.block, site.base+arg.Start)
	}
	a.refreshStaging(at)
	return true
}

func (a *lab) closeStaging(restoreBody bool) {
	p := &a.staging
	if restoreBody && p.FromBody && p.Phase == stagingux.ChooseArgument && p.editor == a.doc.Editor {
		e := p.editor
		if b, ok := e.CursorBlock(); ok && b.ID == p.Block && e.Cursor.Field == ktory.TagField {
			if cell, ok := b.Cell(ktory.BodyField); ok {
				e.SetCursor(ktory.Position{Block: b.ID, Field: ktory.BodyField, Offset: len(cell.Text)}, false)
			}
		}
	}
	p.Close()
	p.editor, p.text, p.portrait = nil, "", ""
	p.arg, p.param = stagingux.Argument{}, stage.TagParam{}
	clear(p.rows)
	p.rows = p.rows[:0]
	p.hit, p.pending = ui.Rect{}, false
}

func (a *lab) refreshStaging(at time.Time) {
	p := &a.staging
	site, ok := a.stagingSite()
	if !ok || p.editor != a.doc.Editor || p.Block != site.block.ID {
		a.closeStaging(false)
		return
	}
	e := p.editor
	p.text = e.SourceText()
	clear(p.rows)
	p.rows, p.footer, p.pending = p.rows[:0], "", false
	switch p.Phase {
	case stagingux.ChooseTag:
		caret := site.base + site.Caret
		if caret < p.Start || caret > p.End || p.End > site.base+len(site.Source) {
			a.closeStaging(false)
			return
		}
		token := e.Text[p.Start:p.End]
		query := strings.TrimPrefix(token, ".")
		if token != "" && query == token && p.Start != p.End && caret == p.Start {
			a.closeStaging(false)
			return
		}
		if !stagingux.IsQuery(query) {
			a.closeStaging(false)
			return
		}
		language := locales.CurrentInterfaceLanguage()
		for _, tag := range stagingux.FilterTags(a.preview.stageCatalog, query, language) {
			p.rows = append(p.rows, stagingRow{label: "." + tag.Name, description: tag.Summary(language), tag: tag})
		}
		if len(p.rows) == 0 {
			p.footer = tr("stagingNoTags")
		}
	case stagingux.ChooseArgument:
		arg, ok := site.Argument()
		tag, found := a.preview.stageCatalog.LookupCompletion(arg.Tag)
		param, valid := stagingux.Parameter(tag, arg)
		if !ok || !found || !valid {
			a.closeStaging(false)
			return
		}
		if p.arg.Tag != arg.Tag || p.arg.Value != arg.Value || p.arg.Index != arg.Index || p.arg.Key != arg.Key || p.arg.Query != arg.Query {
			p.ResetSelection()
		}
		p.arg, p.param = arg, param
		values := param.Enum
		speakers := param.Name == "speaker" && (strings.EqualFold(tag.Name, "portraitEnter") || strings.EqualFold(tag.Name, "portraitExit") ||
			strings.EqualFold(tag.Name, "expression") || strings.EqualFold(tag.Name, "portraitMotion"))
		if speakers && len(values) == 0 {
			for _, speaker := range e.KnownSpeakers() {
				values = append(values, speaker.ID)
			}
		}
		if param.Type == "boolean" {
			values = []string{"true", "false"}
		}
		if param.Resource != "" {
			root := a.projectContext().root()
			folders := a.stageConfig.Folders[param.Resource]
			assets, scanning := p.index.Query(root, param.Resource, folders, at, a.ui.Invalidate)
			p.pending = scanning
			if strings.EqualFold(tag.Name, "expression") {
				assets = stage.ExpressionAssets(assets, p.portrait)
			}
			values = append(append([]string(nil), assets...), values...)
			switch {
			case root == "":
				p.footer = tr("stagingAssetsUnsaved")
			case scanning && len(assets) == 0:
				p.footer = tr("stagingAssetsScanning")
			case len(assets) == 0:
				p.footer = messages().StagingAssetsEmpty(strings.Join(folders, "/, ") + "/")
			}
		}
		language := locales.CurrentInterfaceLanguage()
		for _, value := range stagingux.FilterValues(values, arg.Query) {
			label := ""
			if speakers {
				label = e.SpeakerDisplayName(value)
			} else if param.Type == "boolean" || slices.Contains(param.Enum, value) {
				label = stagingux.DescribeEnum(value, language)
			}
			if string(param.Default) == value || string(param.Default) == strconv.Quote(value) {
				if label != "" {
					label += " · "
				}
				label += messages().StagingParamDefault(value)
			}
			p.rows = append(p.rows, stagingRow{label: value, description: label, value: value})
		}
		hint := param.Name + " · " + param.Type
		if len(param.Default) > 0 {
			hint += " · " + messages().StagingParamDefault(strings.Trim(string(param.Default), "\""))
		}
		if param.Min != nil && param.Max != nil {
			hint += " · " + messages().StagingParamRange(fmt.Sprintf("%g–%g", *param.Min, *param.Max))
		} else if param.Min != nil {
			hint += " · " + messages().StagingParamRange(fmt.Sprintf("≥ %g", *param.Min))
		} else if param.ExclusiveMin != nil {
			hint += " · " + messages().StagingParamRange(fmt.Sprintf("> %g", *param.ExclusiveMin))
		}
		if p.footer == "" {
			p.footer = hint
		} else {
			p.footer = hint + " · " + p.footer
		}
	}
	p.Clamp(len(p.rows))
}

func (a *lab) acceptStaging(at time.Time) bool {
	p := &a.staging
	site, ok := a.stagingSite()
	if !ok || p.editor != a.doc.Editor || p.Block != site.block.ID {
		a.closeStaging(false)
		return false
	}
	e := p.editor
	switch p.Phase {
	case stagingux.ChooseTag:
		if len(p.rows) == 0 {
			return true
		}
		tag := p.rows[p.Selected].tag
		source := "." + tag.Name + "()"
		caret, field := p.Start+len(source), e.Cursor.Field
		if len(tag.Params) > 0 {
			caret--
			if field != ktory.RawField {
				field = ktory.TagField
			}
		}
		if e.EditStageTag(p.Start, p.End, source, caret, field, at, false) {
			body := p.FromBody
			a.closeStaging(false)
			if len(tag.Params) > 0 {
				a.stagingMoved(body, at)
			} else if body {
				curr, _ := e.CursorBlock()
				cell, _ := curr.Cell(ktory.BodyField)
				e.SetCursor(ktory.Position{Block: curr.ID, Field: ktory.BodyField, Offset: len(cell.Text)}, false)
			}
		}
	case stagingux.ChooseArgument:
		if len(p.rows) == 0 {
			a.finishStagingArgument(site, at)
			break
		}
		value := p.rows[p.Selected].value
		if p.param.Type == "string" && !stagingBareValue(value) {
			value = strconv.Quote(value)
		}
		if p.arg.Key == "" && !p.param.Positional {
			value = p.param.Name + "=" + value
		}
		start, end := site.base+p.arg.Start, site.base+p.arg.End
		if p.arg.Value != "" {
			// A nested completion edits only this key or value. Stay inside
			// the list, even when the shortcut was invoked from the body.
			isKey := p.arg.Key == ""
			e.EditStageTag(start, end, value, start+len(value), e.Cursor.Field, at, false)
			if isKey {
				a.refreshStaging(at)
			} else {
				a.closeStaging(false)
			}
			break
		}
		closeAt := site.base + p.arg.Close
		if p.arg.Close < len(site.Source) && site.Source[p.arg.Close] == ')' {
			closeAt++
		}
		e.EditStageTag(start, end, value, closeAt+len(value)-(end-start), e.Cursor.Field, at, false)
		a.closeStaging(true)
	}
	a.paper.userAction(at, true)
	a.ui.Invalidate()
	return true
}

func stagingBareValue(value string) bool {
	// String IDs that look like scalar literals need quotes.
	if strings.EqualFold(value, "true") || strings.EqualFold(value, "false") {
		return false
	}
	if _, err := strconv.ParseFloat(value, 64); err == nil {
		return false
	}
	for _, r := range value {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("_-", r)) {
			return false
		}
	}
	return value != ""
}

func (a *lab) finishStagingArgument(site stagingSite, at time.Time) {
	p := &a.staging
	if p.arg.Close < len(site.Source) && site.Source[p.arg.Close] == ')' {
		atByte := site.base + p.arg.Close + 1
		p.editor.EditStageTag(atByte, atByte, "", atByte, p.editor.Cursor.Field, at, false)
	}
	a.closeStaging(p.arg.Value == "")
}

func (a *lab) stagingMoved(fromBody bool, at time.Time) {
	p := &a.staging
	site, ok := a.stagingSite()
	if ok {
		if p.Phase == stagingux.ChooseTag && p.Block == site.block.ID {
			caret := site.base + site.Caret
			if caret >= p.Start && caret <= p.End {
				a.refreshStaging(at)
				return
			}
		}
		if arg, found := site.Argument(); found {
			if p.Phase == stagingux.ChooseArgument && p.Block == site.block.ID && p.arg.Tag == arg.Tag {
				a.refreshStaging(at)
				return
			}
			if a.stagingOpenArgument(site, arg, fromBody, at) {
				return
			}
		}
	}
	if p.Phase != stagingux.Closed {
		a.closeStaging(false)
	}
}

func (a *lab) stagingTyped(text string, at time.Time) bool {
	p, e := &a.staging, a.doc.Editor
	if p.Phase == stagingux.Closed {
		return text == "." && e.Mode == ktory.Performance && a.stagingOpen(true, at)
	}
	if p.Phase == stagingux.ChooseTag && text == "." && a.stagingOpen(true, at) {
		return true
	}
	if p.Phase == stagingux.ChooseArgument && text == ")" {
		if site, ok := a.stagingSite(); ok && p.arg.Close < len(site.Source) && site.Source[p.arg.Close] == ')' {
			a.finishStagingArgument(site, at)
			return true
		}
	}
	if p.Phase == stagingux.ChooseArgument && text == "," {
		if site, ok := a.stagingSite(); ok && p.arg.Delimiter < len(site.Source) &&
			site.Source[p.arg.Delimiter] == ',' && site.Caret == p.arg.Delimiter {
			atByte := site.base + p.arg.Delimiter + 1
			e.EditStageTag(atByte, atByte, "", atByte, e.Cursor.Field, at, false)
			a.refreshStaging(at)
			return true
		}
	}
	if p.Phase == stagingux.ChooseTag && !stagingux.IsQuery(text) || strings.ContainsAny(text, " \t\n\r") {
		a.closeStaging(false)
		return false
	}
	before := e.TextLen()
	if p.Phase == stagingux.ChooseTag {
		site, ok := a.stagingSite()
		if !ok || !e.EditStageTag(site.base+site.Caret, site.base+site.Caret, text, site.base+site.Caret+len(text), e.Cursor.Field, at, true) {
			a.closeStaging(false)
			return false
		}
	} else {
		e.Type(text, at)
	}
	a.stagingCommittedText(text, e.TextLen()-before, at)
	return true
}

func (a *lab) stagingCommittedText(text string, sizeChange int, at time.Time) {
	p := &a.staging
	if p.Phase == stagingux.Closed {
		return
	}
	if p.Phase == stagingux.ChooseTag {
		if !stagingux.IsQuery(text) {
			a.closeStaging(false)
			return
		}
		p.End += sizeChange
	}
	p.ResetSelection()
	a.refreshStaging(at)
}

func (a *lab) stagingKey(key ui.Key, mods ui.Modifiers, at time.Time) bool {
	p := &a.staging
	if key == ui.KeyPeriod && mods == ui.Ctrl {
		return a.stagingOpen(false, at)
	}
	if mods != 0 || p.Phase == stagingux.Closed {
		return false
	}
	switch key {
	case ui.KeyEscape:
		a.closeStaging(true)
	case ui.KeyEnter, ui.KeyTab:
		return a.acceptStaging(at)
	case ui.KeyUp:
		p.Navigate(-1, len(p.rows))
	case ui.KeyDown:
		p.Navigate(1, len(p.rows))
	default:
		return false
	}
	a.ui.Invalidate()
	return true
}

func (a *lab) stagingPointer(ev ui.InputEvent) bool {
	p := &a.staging
	if p.Phase == stagingux.Closed || !p.hit.Contains(ev.X, ev.Y) {
		return false
	}
	switch ev.Kind {
	case ui.InputPointerDown:
		if dy := ev.Y - p.hit.Y - 4; dy >= 0 && dy < float32(p.count*stagingux.RowHeight) {
			i := p.firstRow + int(dy/stagingux.RowHeight)
			p.Selected = i
			a.acceptStaging(ev.Time)
		}
	case ui.InputScroll:
		if p.ScrollBy(ev.DY, ev.Precise, ev.Momentum, ev.Time, len(p.rows)) {
			a.ui.Invalidate()
		}
	}
	return true
}

func (a *lab) drawStaging(out *ui.Painter, viewport ui.Rect) {
	p := &a.staging
	p.hit = ui.Rect{}
	if p.Phase == stagingux.Closed || a.client.marked != nil || a.doc.Editor.Mode != ktory.Performance {
		return
	}
	caret, ok := a.paper.caret(a.doc.Editor.Cursor)
	if !ok || caret.Y < 0 || caret.Y > viewport.H || viewport.W < 24 || viewport.H < 50 {
		return
	}
	rows := min(stagingux.VisibleRows, len(p.rows), max(1, int((viewport.H-40)/stagingux.RowHeight)))
	first := min(max(p.Scroll, p.Selected-rows+1), max(0, len(p.rows)-rows))
	p.firstRow, p.count = first, rows
	width := min(356, viewport.W-16)
	height := float32(rows*stagingux.RowHeight + 32)
	x := min(max(8, caret.X), viewport.W-width-8)
	y := caret.Y + caret.H + 6
	if y+height > viewport.H-6 && caret.Y > viewport.H-y {
		y = caret.Y - height - 6
	}
	y = min(max(4, y), viewport.H-height-4)
	p.hit = ui.Rect{X: x, Y: y, W: width, H: height}
	box := offsetRect(p.hit, viewport.X, viewport.Y)
	pal := a.paper.palette
	out.Fill(box, pal.paper, 8)
	out.Stroke(box, pal.muted.Alpha(.46), 8, 1)
	out.Clip(box, 8, func() {
		for i := first; i < min(first+rows, len(p.rows)); i++ {
			row := p.rows[i]
			r := ui.Rect{X: box.X + 4, Y: box.Y + 4 + float32(i-first)*stagingux.RowHeight, W: box.W - 8, H: stagingux.RowHeight}
			if i == p.Selected {
				out.Fill(r, pal.speaker.Alpha(.15), 5)
			}
			drawStagingText(out, row.label, interfaceFont(13, 16, 550), r.X+8, r.Y+6, r.W*.55-10, pal.text, ui.Start)
			drawStagingText(out, row.description, interfaceFont(11, 16, 400), r.X+r.W*.55, r.Y+6, r.W*.45-8, pal.muted, ui.End)
		}
		footer := p.footer
		if p.Phase == stagingux.ChooseTag && len(p.rows) > 0 {
			footer = stagingux.Signature(p.rows[p.Selected].tag)
		}
		lineY := box.Y + height - 27
		out.Fill(ui.Rect{X: box.X + 6, Y: lineY, W: box.W - 12, H: 1}, pal.muted.Alpha(.25), 0)
		drawStagingText(out, footer, interfaceFont(11, 16, 400), box.X+12, lineY+6, box.W-24, pal.muted, ui.Start)
	})
}

func drawStagingText(out *ui.Painter, value string, font ui.Font, x, y, width float32, ink ui.Color, align ui.Align) {
	if value == "" || width <= 0 {
		return
	}
	out.Clip(ui.Rect{X: x, Y: y, W: width, H: 18}, 0, func() {
		layout := ui.ShapeText(value, font, 0)
		w, _ := layout.Size()
		if align == ui.End && w < width {
			x += width - w
		}
		out.TextLayout(layout, x, y, ink)
	})
}
