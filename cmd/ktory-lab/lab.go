package main

import (
	"fmt"
	"path/filepath"
	"sort"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	ktory "ktory-lab"
)

const (
	modeDuration                        = 220 * time.Millisecond
	focusDuration                       = 150 * time.Millisecond
	toolbarHeight, statusHeight float32 = 58, 38
)

var easeOut = ui.CubicBezier(.2, .8, .2, 1)

type transition struct {
	from, to float32
	at       time.Time
	duration time.Duration
}

func (m transition) value(now time.Time) float32 {
	if m.duration <= 0 || !now.Before(m.at.Add(m.duration)) {
		return m.to
	}
	t := max(0, float32(now.Sub(m.at))/float32(m.duration))
	return m.from + (m.to-m.from)*easeOut(t)
}

func (m transition) active(now time.Time) bool {
	return m.from != m.to && now.Before(m.at.Add(m.duration))
}

func (m *transition) move(target float32, now time.Time, duration time.Duration) {
	if m.to != target {
		*m = transition{from: m.value(now), to: target, at: now, duration: duration}
	}
}

type lab struct {
	doc                  *ktory.Document
	window               *mygo.Window
	editor               editor.State
	source               string
	script               ktory.Script
	version              uint64
	performance, focus   bool
	autoStart            int
	autoHintUntil        time.Time
	mode                 transition
	pinY                 float64
	pinned, pinFinal     bool
	focusMotion          []transition
	presentation         []editor.LinePresentation
	now                  time.Time
	lastTitle, saveError string
	palette              palette
	theme                *editor.Theme
	font                 ui.Font
	layoutWidth          float32
	layoutVersion        uint64
	layoutChips          bool
}

func newLab(doc *ktory.Document) *lab {
	a := &lab{doc: doc, autoStart: -1}
	a.editor = editor.State{
		Buffer: doc.Buffer, SoftWrap: true, LineHeight: 1.75, ScrollMargin: -1,
		LineNumbers: editor.LineNumbersOff, Whitespace: editor.WhitespaceNone,
		NoFolding: true, NoActiveLine: true, NoIndentGuides: true, NoAutoClose: true,
		NoPointerHover: true, NoScrollbars: true, Label: "剧本",
		SoftCaret: true, TypewriterScroll: true, SmoothWheel: true,
		OnInput: a.input,
	}
	a.refreshScript()
	doc.Buffer.SetLanguage(&editor.Language{
		Name: "Ktory", LineComment: "//",
		Highlighter: func(editor.Snapshot, func()) editor.Highlighter { return labHighlighter{a} },
	})
	initial := 0
	for _, line := range a.script.Lines {
		if !line.HiddenInWriting() {
			initial = line.BodyStart
			if line.Kind != ktory.Blank {
				break
			}
		}
	}
	a.editor.Select(initial, initial)
	return a
}

func (a *lab) refreshScript() {
	version := a.doc.Buffer.Version()
	if a.script.Lines != nil && a.version == version || a.editor.Composing() {
		return
	}
	a.source = a.doc.Buffer.String()
	a.script = ktory.Parse(a.source)
	a.version = version
}

func (a *lab) title() string {
	name := filepath.Base(a.doc.Path)
	if a.doc.Dirty() && !a.editor.Composing() {
		name = "●" + name
	}
	return name + " — Ktory 样机（MyGo）"
}

func (a *lab) lineAt(offset int) int {
	return max(0, sort.Search(len(a.script.Lines), func(i int) bool {
		return a.script.Lines[i].Start > offset
	})-1)
}

func (a *lab) setMode(performance bool) {
	if performance == a.performance || a.editor.Composing() {
		return
	}
	a.refreshScript()
	if !performance {
		offset := a.editor.Cursor()
		line := a.script.Lines[a.lineAt(offset)]
		if line.HiddenInWriting() {
			if line.Owner >= 0 && !a.script.Lines[line.Owner].HiddenInWriting() {
				offset = a.script.Lines[line.Owner].BodyStart
			} else {
				for _, beat := range a.script.Lines {
					if !beat.HiddenInWriting() && beat.Kind != ktory.Blank {
						offset = beat.BodyStart
						if beat.Start >= line.Start {
							break
						}
					}
				}
			}
			a.editor.Select(offset, offset)
		}
	}
	if rect, ok := a.editor.Rect(a.editor.Cursor()); ok {
		a.pinY, a.pinned = float64(rect.Y), true
	}
	a.performance = performance
	target := float32(0)
	if performance {
		target = 1
	}
	a.mode.move(target, a.now, modeDuration)
	a.pinFinal = true
}

func (a *lab) invalidatePin() {
	a.pinned = false
}

func (a *lab) input(ev ui.InputEvent) bool {
	if ev.Kind == ui.InputScroll || ev.Kind == ui.InputPointerDown || ev.Kind == ui.InputText {
		a.invalidatePin()
	}
	if ev.Kind != ui.InputKeyDown || a.editor.Composing() {
		return false
	}
	a.now = ev.Time
	a.refreshScript()
	mods := ev.Mods
	if mods == ui.Ctrl || mods == ui.Ctrl|ui.Shift {
		if mods == ui.Ctrl|ui.Shift {
			if ev.Key == ui.KeyZ {
				a.editor.Run(editor.Redo)
				return true
			}
			return false
		}
		switch ev.Key {
		case ui.KeyS:
			a.saveError = ""
			if err := a.doc.Save(); err != nil {
				a.saveError = "保存失败 · " + err.Error()
			}
			return true
		case ui.Key1:
			a.setMode(false)
			return true
		case ui.Key2:
			a.setMode(true)
			return true
		case ui.KeyT:
			a.editor.TypewriterScroll = !a.editor.TypewriterScroll
			return true
		case ui.KeyF:
			a.focus = !a.focus
			return true
		case ui.KeyZ:
			a.editor.Run(editor.Undo)
			return true
		case ui.KeyY:
			a.editor.Run(editor.Redo)
			return true
		case ui.KeyC:
			a.editor.Run(editor.Copy)
			return true
		case ui.KeyX:
			a.editor.Run(editor.Cut)
			return true
		case ui.KeyV:
			a.editor.Run(editor.Paste)
			return true
		case ui.KeyA:
			a.editor.Run(editor.SelectAll)
			return true
		}
	}
	a.invalidatePin()
	if (mods != 0 && mods != ui.Shift) || len(a.editor.Selections()) != 1 {
		return false
	}
	var key ktory.Key
	switch ev.Key {
	case ui.KeyEnter:
		key = ktory.Enter
	case ui.KeyTab:
		key = ktory.Tab
	case ui.KeyBackspace:
		key = ktory.Backspace
	case ui.KeyLeft:
		key = ktory.Left
	case ui.KeyRight:
		key = ktory.Right
	default:
		return false
	}
	sel := a.editor.Selection()
	change, ok := ktory.EditKey(a.source, a.script, ktory.KeyInput{
		Key: key, Shift: mods == ui.Shift,
		Writing: !a.performance, Anchor: sel.Anchor, Cursor: sel.Head, AutoStart: a.autoStart,
	})
	if !ok {
		return false
	}
	if change.Start < 0 {
		anchor := change.Cursor
		if mods == ui.Shift {
			anchor = sel.Anchor
		}
		a.editor.Select(anchor, change.Cursor)
		return true
	}
	if a.editor.ApplyEdit(editor.Edit{Start: change.Start, End: change.End, Text: change.Text}, change.Cursor) {
		a.autoStart = change.AutoStart
		if a.autoStart >= 0 {
			a.autoHintUntil = a.now.Add(time.Second)
		}
		if key != ktory.Backspace {
			a.editor.NotifyTyping()
		}
	}
	return true
}

func (a *lab) view(c *ui.Context) {
	a.now = c.Now()
	a.refreshScript()
	if a.window != nil && !a.editor.Composing() {
		if title := a.title(); title != a.lastTitle {
			a.lastTitle = title
			a.window.SetTitle(title)
		}
	}
	windowWidth, _ := c.Size()
	width := max(0, min(920, windowWidth-64))
	margin := (windowWidth - width) / 2
	a.editor.SetTextInsets(margin, margin)
	a.editor.TypewriterOffset = .45*(toolbarHeight+statusHeight) - toolbarHeight
	dark := c.Theme().Dark
	if a.theme == nil || dark != a.palette.dark {
		a.palette = colors(dark)
		a.theme = editor.DefaultTheme(c.Theme())
		a.theme.Background, a.theme.Text, a.theme.Cursor = a.palette.paper, a.palette.text, a.palette.text
		a.theme.Tokens[editor.TokenComment].Color = a.palette.muted
		a.theme.Tokens[editor.TokenOperator].Color = a.palette.jump()
		a.theme.MatchingBracket = ui.Color{}
		a.theme.Occurrence = ui.Color{}
		a.editor.Theme = a.theme
		a.layoutWidth = -1
	}
	current := a.lineAt(a.editor.Cursor())
	if a.autoStart >= 0 {
		line := a.script.Lines[current]
		if line.Start != a.autoStart || line.Kind != ktory.Dialogue {
			a.autoStart = -1
		} else if a.now.Before(a.autoHintUntil) {
			c.After(a.autoHintUntil.Sub(a.now))
		}
	}
	p := a.palette
	ui.Column(c).Fill().AlignItems(ui.Center).Background(p.paper).Children(func() {
		ui.Row(c).Width(width).Height(toolbarHeight).Shrink(0).AlignItems(ui.Center).Justify(ui.Center).Gap(8).Children(func() {
			a.modeButton(c, "写作", false)
			ui.Box(c).Size(1, 13).Background(p.rule)
			a.modeButton(c, "演出", true)
		})
		if !a.editor.Composing() {
			a.layout(c, width, current)
		}
		editor.View(c, &a.editor).FillWidth().Grow(1).AutoFocus()
		ui.Row(c).Width(width).Height(statusHeight).Shrink(0).AlignItems(ui.Center).
			BorderWidth(1, 0, 0, 0).BorderColor(p.rule).Gap(12).Children(func() {
			mode := "写作"
			if a.performance {
				mode = "演出"
			}
			section := a.script.Lines[current].Section
			if section == "" {
				section = "卷首"
			}
			info := fmt.Sprintf("%s   ·   正文 %d 字", section, a.script.WordCount)
			if a.saveError != "" {
				info = a.saveError
			}
			ui.Text(c, info).FontSize(12).TextColor(p.muted).Grow(1).MinWidth(0).MaxLines(1)
			ui.Text(c, mode).FontSize(12).TextColor(p.muted)
		})
	})
}

func (a *lab) modeButton(c *ui.Context, label string, performance bool) {
	b := ui.ButtonBase(c).Label(label).KeepFocus().Size(55, 30).Radius(6).
		Row().AlignItems(ui.Center).Justify(ui.Center)
	if b.Clicked() {
		a.setMode(performance)
	}
	color := a.palette.muted
	if a.performance == performance {
		b.Background(a.palette.tint)
		color = a.palette.text
	} else if b.Hovered() {
		b.Background(a.palette.rule)
	}
	b.Children(func() { ui.Text(c, label).FontSize(13).TextColor(color) })
}

// The script's line kinds supply semantic highlighting to the source view.
type labHighlighter struct{ a *lab }

func (labHighlighter) Edit(editor.Snapshot, editor.Snapshot, []editor.Change) {}
func (labHighlighter) StablePreedit() bool                                    { return true }
func (labHighlighter) Highlight(int, time.Duration) bool                      { return true }
func (h labHighlighter) Tokens(line int, text string, dst []editor.Token) ([]editor.Token, bool) {
	if line < len(h.a.script.Lines) {
		switch h.a.script.Lines[line].Kind {
		case ktory.Header, ktory.SpeakerDeclaration, ktory.Translation, ktory.OptionTranslation, ktory.Section:
			dst = append(dst, editor.Token{End: len(text), Kind: editor.TokenComment})
		case ktory.Jump:
			dst = append(dst, editor.Token{End: len(text), Kind: editor.TokenOperator})
		}
	}
	return dst, true
}
