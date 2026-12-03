package main

import (
	"sort"
	"strings"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	ktory "ktory-lab"
)

type ink struct{ fill, text ui.Color }
type palette struct {
	dark                                    bool
	paper, text, speaker, muted, rule, tint ui.Color
	tags                                    [5]ink
}

func colors(dark bool) palette {
	p := palette{dark: dark}
	var tagColors [5][2]string
	if dark {
		p.paper, p.text, p.speaker = ui.Hex("#1C1B19"), ui.Hex("#E6E1D8"), ui.Hex("#A39B8E")
		p.muted, p.rule, p.tint = ui.Hex("#948D81"), ui.Hex("#393630"), ui.Hex("#322E28")
		tagColors = [5][2]string{{"#353D36", "#BDCEB6"}, {"#2F3945", "#B6C8E1"}, {"#45382A", "#DBC19E"}, {"#413749", "#D5BDE0"}, {"#3E3936", "#C5BAB1"}}
	} else {
		p.paper, p.text, p.speaker = ui.Hex("#F7F4EE"), ui.Hex("#2B2925"), ui.Hex("#6B645A")
		p.muted, p.rule, p.tint = ui.Hex("#80776B"), ui.Hex("#E3DDD2"), ui.Hex("#EBE5D9")
		tagColors = [5][2]string{{"#E2E9DC", "#455B43"}, {"#E1E9F1", "#3B5674"}, {"#F0E4D0", "#735431"}, {"#EBE2EF", "#624B73"}, {"#EAE4DF", "#665950"}}
	}
	for i, pair := range tagColors {
		p.tags[i] = ink{ui.Hex(pair[0]), ui.Hex(pair[1])}
	}
	return p
}

func (p palette) jump() ui.Color { return p.tags[ktory.Flow].text.Alpha(.8) }

func scriptFont(language string) ui.Font {
	family := "Noto Serif SC, Source Han Serif SC, Source Han Serif, Yu Mincho, SimSun, Songti SC, serif"
	if strings.HasPrefix(strings.ToLower(language), "ja") {
		family = "Noto Serif JP, Source Han Serif JP, Source Han Serif, Yu Mincho, SimSun, serif"
	}
	return ui.Font{Family: family, Lang: language, Size: 18, Weight: 400}
}

func (a *lab) layout(c *ui.Context, width float32, current int) {
	progress := a.mode.value(a.now)
	chips := progress > 0 || a.performance
	editingLayout := width != a.layoutWidth || a.version != a.layoutVersion || chips != a.layoutChips
	if editingLayout {
		a.font = scriptFont(a.script.Language)
		a.editor.Font = a.font
		a.setProjection(c, width, chips)
		a.layoutWidth, a.layoutVersion, a.layoutChips = width, a.version, chips
	}
	moving := a.mode.active(a.now)
	collapse := 1 - progress
	if c.Preferences().ReduceMotion {
		// Expanding text needs its room before fading in, and collapsing
		// text retains its room until it has faded away.
		collapse = 0
		if !chips {
			collapse = 1
		}
	}
	if len(a.focusMotion) != len(a.script.Lines) {
		a.focusMotion = make([]transition, len(a.script.Lines))
	}
	owner := current
	if attached := a.script.Lines[current].Owner; attached >= 0 {
		owner = attached
	}
	a.presentation = a.presentation[:0]
	for i, line := range a.script.Lines {
		s := editor.LinePresentation{Line: i}
		switch {
		case line.IsBeat() || line.Kind == ktory.Option:
			s.SpaceAfter = 10
			if i+1 < len(a.script.Lines) && a.script.Lines[i+1].Owner == i && chips {
				s.SpaceAfter = 10 * (1 - progress)
			}
		case line.Owner >= 0 && (i+1 == len(a.script.Lines) || a.script.Lines[i+1].Owner != line.Owner):
			parent := a.script.Lines[line.Owner]
			if parent.IsBeat() || parent.Kind == ktory.Option {
				s.SpaceAfter = 10
			}
		}
		if line.HiddenInWriting() {
			s.Collapse, s.Fade = collapse, 1-progress
		}
		if line.Kind == ktory.Blank && i != current {
			s.Collapse = 1
		}
		dim := float32(0)
		if a.focus && i != owner && line.Owner != owner {
			dim = .65
		}
		fade := &a.focusMotion[i]
		fade.move(dim, a.now, focusDuration)
		s.Fade = 1 - (1-s.Fade)*(1-fade.value(a.now))
		moving = moving || fade.active(a.now)
		if s.SpaceAfter > 0 || s.Collapse > 0 || s.Fade > 0 {
			a.presentation = append(a.presentation, s)
		}
	}
	a.editor.SetLinePresentation(a.presentation)
	if a.pinned && (a.mode.active(a.now) || a.pinFinal) {
		a.editor.HoldCaretY(a.pinY)
		a.pinFinal = a.mode.active(a.now)
	}
	if moving {
		c.AnimationFrame()
	}
}

func (a *lab) setProjection(c *ui.Context, width float32, chips bool) {
	const gap, branch = float32(20), float32(20)
	var replacements []editor.Replacement
	var styles []editor.LineStyle
	replace := func(r editor.Replacement) {
		if r.End > r.Start {
			replacements = append(replacements, r)
		}
	}
	hide := func(start, end int) {
		replace(editor.Replacement{Start: start, End: end})
	}
	for index, line := range a.script.Lines {
		// Keep enough of the right-hand column to write in nested branches.
		column := min(width*.22+gap+branch*float32(line.Depth), width*.65)
		style := editor.LineStyle{Line: index, WrapIndent: column}
		switch line.Kind {
		case ktory.Dialogue, ktory.Narration, ktory.Option, ktory.Command:
			label, size, weight := "", float32(18), 600
			switch line.Kind {
			case ktory.Dialogue:
				label = a.script.DisplayName(line.Speaker)
			case ktory.Option:
				label, size, weight = "选项", 14, 500
			case ktory.Command:
				label, size, weight = "#", 15, 500
			}
			start := line.BodyStart
			replace(editor.Replacement{
				Start: line.Start, End: start, Width: column, Label: label, CaretAtEnd: true,
				Content: a.prefix(line.Start, label, size, weight, gap),
			})
			if line.Kind == ktory.Option {
				hide(line.BodyEnd, line.End)
			}
		case ktory.Translation, ktory.OptionTranslation:
			size := float32(14)
			style.Font.Size, style.LineHeight = size, 1.65
			code := strings.ToUpper(line.Language)
			codeWidth, _ := c.MeasureText(0, ui.Span{Text: code, Size: 10, Weight: 600})
			badge := codeWidth + 18
			style.WrapIndent += badge
			replace(editor.Replacement{
				Start: line.Start, End: line.BodyStart, Width: column + badge, Label: code, CaretAtEnd: true,
				Content: func(c *ui.Context, e ui.Element, _ editor.Replacement) {
					e.Row().AlignItems(ui.Center).PaddingLeft(column).Children(func() {
						ui.Text(c, code).FontSize(10).FontWeight(600).TextColor(a.palette.muted).
							Padding(2, 4).Radius(4).Background(a.palette.tint)
					})
				},
			})
			hide(line.BodyEnd, line.End)
		case ktory.Header, ktory.SpeakerDeclaration:
			style.Font.Size, style.LineHeight = 13, 1.65
			style.FirstIndent = column
			hide(line.Start, line.ContentStart)
		case ktory.Section:
			style.Font.Size, style.LineHeight = 14, 2.2
			name := a.source[line.BodyStart:line.BodyEnd]
			nameWidth, _ := c.MeasureText(0, ui.Span{Text: "—  " + name + "  —", Font: a.font.Family, Size: 14})
			style.FirstIndent = max(0, (width-nameWidth)/2)
			style.WrapIndent = style.FirstIndent
			replace(editor.Replacement{Start: line.Start, End: line.BodyStart, Text: "—  ", Color: a.palette.muted})
			replace(editor.Replacement{Start: line.BodyEnd, End: line.End, Text: "  —", Color: a.palette.muted})
		case ktory.Jump:
			style.Font.Size, style.LineHeight = 15, 1.75
			style.FirstIndent = column
			replace(editor.Replacement{Start: line.Start, End: line.BodyStart, Text: "→  ", Color: a.palette.jump()})
		case ktory.Attachment:
			style.FirstIndent = column
			hide(line.Start, line.ContentStart)
		default:
			style.FirstIndent = column
		}
		if len(line.Tags) > 0 {
			if line.IsBeat() && !chips {
				hide(line.BodyEnd, line.End)
			} else {
				last := line.BodyStart
				if line.IsBeat() {
					last = line.BodyEnd
				}
				for _, tag := range line.Tags {
					hide(last, tag.Start)
					replacements = a.appendTag(c, replacements, tag, width-column, line.IsBeat())
					last = tag.End
				}
				hide(last, line.End)
			}
		}
		styles = append(styles, style)
	}
	a.editor.SetLineStyles(styles)
	a.editor.SetReplacements(replacements)
}

func (a *lab) prefix(lineStart int, label string, size float32, weight int, gap float32) func(*ui.Context, ui.Element, editor.Replacement) {
	return func(c *ui.Context, e ui.Element, _ editor.Replacement) {
		if label == "" {
			return
		}
		color := a.palette.speaker
		if lineStart == a.autoStart && a.now.Before(a.autoHintUntil) {
			color = color.Alpha(.48)
		}
		e.Row().AlignItems(ui.Center).Justify(ui.End).PaddingRight(gap).Children(func() {
			ui.Text(c, label).Font(a.font.Family).Lang(a.font.Lang).FontSize(size).FontWeight(weight).
				TextColor(color).MaxLines(1).MinWidth(0)
		})
	}
}

func (a *lab) appendTag(c *ui.Context, dst []editor.Replacement, tag ktory.Tag, room float32, inline bool) []editor.Replacement {
	const padding = 18
	measure := func(text string) float32 {
		w, _ := c.MeasureText(0, ui.Span{Text: text, Size: 12})
		return w + padding
	}
	text := a.source[tag.Start:tag.End]
	if width := measure(text); width <= room {
		return append(dst, a.tagPiece(tag.Start, tag.End, tag.Category, width, inline))
	}

	// At very narrow widths keep all of a long tag visible, breaking it
	// at UTF-8 boundaries with the same chip color on each row.
	cuts := make([]int, 0, len(text)+1)
	for index := range text {
		cuts = append(cuts, index)
	}
	cuts = append(cuts, len(text))
	for i := 0; i+1 < len(cuts); {
		firstTooWide := i + 1 + sort.Search(len(cuts)-i-1, func(j int) bool {
			return measure(text[cuts[i]:cuts[i+1+j]]) > room
		})
		end := max(i+1, firstTooWide-1)
		startByte, endByte := cuts[i], cuts[end]
		width := min(room, measure(text[startByte:endByte]))
		dst = append(dst, a.tagPiece(tag.Start+startByte, tag.Start+endByte, tag.Category, width, inline))
		i = end
	}
	return dst
}

func (a *lab) tagPiece(start, end int, category ktory.TagCategory, width float32, inline bool) editor.Replacement {
	text := a.source[start:end]
	size := float32(12)
	ink := a.palette.tags[category]
	return editor.Replacement{Start: start, End: end, Width: width, Label: text,
		Content: func(c *ui.Context, e ui.Element, _ editor.Replacement) {
			e.Row().AlignItems(ui.Center).Padding(0, 3)
			if inline {
				e.Opacity(a.mode.value(a.now) * (1 - a.focusMotion[a.lineAt(start)].value(a.now)))
			}
			e.Children(func() {
				ui.Text(c, text).FontSize(size).TextColor(ink.text).Background(ink.fill).
					Radius(5).Padding(2, 6).MaxLines(1).MinWidth(0)
			})
		},
	}
}
