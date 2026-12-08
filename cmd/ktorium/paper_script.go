package main

import (
	"runtime"
	"slices"
	"strconv"
	"strings"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
)

const scriptFontSize float32 = 14
const scriptLineHeight float32 = 1.6

func sourceFont() ui.Font {
	family := "Cascadia Mono, Consolas, monospace, " + interfaceFontFamily()
	switch runtime.GOOS {
	case "windows":
		family = "Cascadia Mono, Consolas, Microsoft YaHei UI, Malgun Gothic, monospace"
	case "darwin":
		family = "SF Mono, Menlo, PingFang SC, Hiragino Sans, monospace"
	}
	return ui.Font{Family: family, Size: scriptFontSize, Weight: 400, LineHeight: scriptLineHeight}
}

func (p *paper) lineNumberFont() ui.Font {
	return p.style(ui.Font{Family: interfaceFontFamily(), Features: "tnum"}, 12, scriptFontSize*scriptLineHeight, 400)
}

func (p *paper) measureLineNumbers(count int) {
	digits := len(strconv.Itoa(max(1, count)))
	p.lineNumberWidth = p.shape(strings.Repeat("0", digits), p.lineNumberFont(), 0, ui.Start).width
}

func (p *paper) resizeScriptViewport(anchor *paperRow, anchorY float32, caret, marker int) {
	// Keep estimated heights for offscreen rows until release. Walk from the
	// anchored row using the new heights, so widening cannot expose stale
	// geometry at the bottom of the viewport.
	resize := func(row *paperRow) {
		if row == nil || row.exiting {
			return
		}
		run := &row.texts[0]
		row.x, row.body, row.right = p.left, p.left+p.lineNumberWidth+p.s(16), p.left+p.width
		row.lineNumber.x, run.x = row.x, row.body
		room := max(1, row.right-row.body)
		if run.room != room && !run.script.fits(room) {
			run.room = room
			shapeScript(run, run.script.spans)
		}
		run.room = room
		height := max(run.font.Size*run.font.LineHeight, run.height)
		if row.height != height {
			row.height = height
			row.heightSpring.Snap(float64(height))
			p.rowMotion.positionsDirty = true
		}
	}
	resize(p.byID[caret])
	resize(p.byID[marker])
	for _, row := range p.rows[max(0, anchor.index-1):] {
		resize(row)
		if row.index >= anchor.index {
			anchorY += row.height
			if anchorY >= p.viewportHeight+scriptFontSize*scriptLineHeight {
				break
			}
		}
	}
}

func (p *paper) scriptRow(e *ktory.Editor, block ktory.Block, row paperRowLayout) paperRowLayout {
	row.x, row.body, row.raw = p.left, p.left+p.lineNumberWidth+p.s(16), true
	numberColor := p.palette.speaker.Alpha(.50)
	if block.LineIndex == p.errorLine && p.errorLine >= 0 {
		numberColor = errorInk(p.palette.dark)
	}
	row.lineNumber = p.text(strconv.Itoa(block.LineIndex+1), p.lineNumberFont(),
		p.lineNumberWidth, row.x, 0, ui.End, numberColor, ktory.StopField)
	cell, _ := block.Cell(ktory.RawField)
	font := sourceFont()
	font.Size = p.s(font.Size)
	run := paperText{value: cell.Text, x: row.body, room: max(1, row.right-row.body),
		font: font, color: p.palette.text, field: ktory.RawField, sourceLen: len(cell.Text)}
	var spans []ui.Span
	if previous := p.byID[block.ID]; previous != nil && len(previous.texts) == 1 {
		old := previous.texts[0]
		if old.script != nil && old.value == run.value && old.font == run.font {
			if p.layoutKey.mode == ktory.ScriptMode && p.layoutKey.source == e.Text && p.layoutKey.dark == p.palette.dark {
				spans = old.script.spans
			} else {
				spans = scriptSpans(e.Text, block.Line, p.palette)
			}
			if (old.room == run.room || old.script.fits(run.room)) && slices.Equal(old.script.spans, spans) {
				run.shapedText, run.wraps, run.script = old.shapedText, old.wraps, old.script
			}
		}
	}
	if run.script == nil {
		if spans == nil {
			spans = scriptSpans(e.Text, block.Line, p.palette)
		}
		shapeScript(&run, spans)
	}
	row.texts = []paperText{run}
	row.height = max(font.Size*font.LineHeight, run.height)
	return row
}

func scriptSpans(source string, line ktory.Line, pal palette) []ui.Span {
	tokens := ktory.ScriptTokens(source, line)
	spans := make([]ui.Span, 0, len(tokens))
	flow := pal.script.tags[ktory.Flow]
	for _, token := range tokens {
		span := ui.Span{Text: source[token.Start:token.End]}
		switch token.Kind {
		case ktory.ScriptTokenTranslation:
			span.Color = pal.text.Alpha(.66)
		case ktory.ScriptTokenSpeaker:
			span.Color, span.Weight = pal.script.speaker, 600
		case ktory.ScriptTokenLanguage:
			span.Color = pal.speaker.Alpha(.85)
		case ktory.ScriptTokenKeyword, ktory.ScriptTokenSection:
			span.Color, span.Weight = flow, 600
		case ktory.ScriptTokenTagName:
			span.Color = pal.script.tags[token.Category]
		case ktory.ScriptTokenArgKey:
			span.Color = pal.script.tags[token.Category].Alpha(.65)
		case ktory.ScriptTokenArgValue:
			span.Color = pal.script.tags[token.Category].Alpha(.85)
		case ktory.ScriptTokenFlow:
			span.Color = flow.Alpha(.70)
		case ktory.ScriptTokenPunctuation:
			span.Color = pal.text.Alpha(.35)
		case ktory.ScriptTokenComment:
			span.Color = pal.text.Alpha(.42)
		}
		spans = append(spans, span)
	}
	return spans
}

// Each soft break adds a display-only newline and a copy of the source indent.
// The editor still sees one physical line with the original byte offsets.
type scriptWrap struct {
	at    int
	index int
	units int
}

type scriptTextLayout struct {
	spans, display []ui.Span
	shape          ui.TextShape
	unwrappedWidth float32
	unwrappedLTR   bool
	colored        bool
	fade           uint8
	faded          *ui.TextLayout
}

func (s *scriptTextLayout) fits(width float32) bool {
	return s.unwrappedLTR && s.unwrappedWidth <= width
}

func shapeScript(run *paperText, spans []ui.Span) {
	value, font, room := run.value, run.font, run.room
	content := strings.TrimPrefix(value, "\ufeff")
	body := strings.TrimLeft(content, " \t")
	indent := content[:len(content)-len(body)]
	state := &scriptTextLayout{spans: spans, display: spans, shape: ui.TextShape{Width: room}}
	for _, span := range spans {
		state.colored = state.colored || span.Color != (ui.Color{})
	}
	run.wraps = nil
	if len(indent) > 0 && body != "" {
		// A wrap probe is needed only while building this script layout.
		// Preedit text can change on frames between reconciliations.
		indentWidth, _ := ui.ShapeText(indent, font, 0).Size()
		probe := ui.ShapeText(body, font, max(1, room-indentWidth))
		probeWidth, _ := probe.Size()
		state.unwrappedWidth = indentWidth + probeWidth
		wrapped := probe.Lines()
		if len(wrapped) > 1 {
			prefix := len(value) - len(body)
			prefixUnits, indentUnits := ui.UTF16Len(value[:prefix]), ui.UTF16Len(indent)
			for _, line := range wrapped[1:] {
				at := prefix + ui.UTF16ByteOffset(body, line.Start)
				run.wraps = append(run.wraps, scriptWrap{at: at, index: prefixUnits + line.Start, units: indentUnits + 1})
			}
			state.display = withScriptWraps(spans, run.wraps, indent)
			state.shape.Width = 0
		}
	}
	layout := ui.ShapeRichTextWith(state.display, font, state.shape)
	w, h := layout.Size()
	lines := layout.Lines()
	// An unwrapped, left-aligned source line has the same caret and paint
	// geometry at every width that still fits it. Indented lines must also
	// fit the plain-text wrap probe, whose font ignores syntax highlighting.
	state.unwrappedWidth = max(state.unwrappedWidth, w)
	state.unwrappedLTR = len(lines) == 1 && !lines[0].RTL && state.unwrappedWidth <= room
	run.shapedText = shapedText{layout: layout, lines: lines, width: w, height: h}
	run.script = state
}

func (t paperText) fadedScriptLayout(alpha float32) *ui.TextLayout {
	state := t.script
	if state == nil || !state.colored || alpha >= 1 {
		return t.layout
	}
	fade := uint8(alpha*255 + .5)
	if state.faded == nil || state.fade != fade {
		spans := slices.Clone(state.display)
		for i := range spans {
			spans[i].Color = spans[i].Color.Alpha(alpha)
		}
		state.faded = ui.ShapeRichTextWith(spans, t.font, state.shape)
		state.fade = fade
	}
	return state.faded
}

func withScriptWraps(spans []ui.Span, wraps []scriptWrap, indent string) []ui.Span {
	var out []ui.Span
	at := 0
	for _, span := range spans {
		end := at + len(span.Text)
		for len(wraps) > 0 && wraps[0].at < end {
			n := wraps[0].at - at
			if n > 0 {
				part := span
				part.Text = span.Text[:n]
				out = append(out, part)
			}
			out = append(out, ui.Span{Text: "\n" + indent})
			span.Text = span.Text[n:]
			at, wraps = wraps[0].at, wraps[1:]
		}
		out = append(out, span)
		at = end
	}
	return out
}

func (t paperText) displayIndex(offset int, affinity ui.TextAffinity) int {
	offset = max(0, min(len(t.value), offset))
	index := ui.UTF16Len(t.value[:offset])
	for _, wrap := range t.wraps {
		if offset < wrap.at || offset == wrap.at && affinity == ui.TextUpstream {
			break
		}
		index += wrap.units
	}
	return index
}

func (t paperText) sourceOffset(index int) int {
	for _, wrap := range t.wraps {
		if index <= wrap.index {
			break
		}
		if index <= wrap.index+wrap.units {
			return wrap.at
		}
		index -= wrap.units
	}
	return ui.UTF16ByteOffset(t.value, index)
}

func (t paperText) displayRange(start, end int) ui.TextInputRange {
	return ui.TextInputRange{Start: t.displayIndex(start, ui.TextDownstream), End: t.displayIndex(end, ui.TextUpstream)}
}

func (t paperText) selectionRects(start, end int) []ui.Rect {
	if len(t.wraps) == 0 {
		return t.layout.SelectionRects(t.displayRange(start, end))
	}
	var rects []ui.Rect
	for _, wrap := range t.wraps {
		if wrap.at > start && wrap.at < end {
			rects = append(rects, t.layout.SelectionRects(t.displayRange(start, wrap.at))...)
			start = wrap.at
		}
	}
	return append(rects, t.layout.SelectionRects(t.displayRange(start, end))...)
}
