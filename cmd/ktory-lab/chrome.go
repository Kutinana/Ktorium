package main

import (
	"fmt"
	"path/filepath"
	"runtime"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	ktory "ktory-lab"
	"ktory-lab/motion"
)

const modeSwitcherWidth = 271

var chromeLabels = [4]string{"文件", "导航", "显示", "设置"}

type circleMotion struct {
	hover, active motion.Spring
	hoverSince    time.Time
}

type editorChrome struct {
	opacity, dirty                  motion.Spring
	buttons                         [4]circleMotion
	previewButtons                  [len(stagePreviewButtons)]circleMotion
	previewOpacity                  motion.Spring
	nameHoverSince                  time.Time
	nameVisible                     bool
	nameHint                        bool
	flowNotice                      string
	paperHover                      paperPointerHit
	paperHoverY                     float32
	call                            callHover
	noticeHeight, translationHeight motion.Spring
	dialogMotion                    motion.Spring
	dialog                          *fileConfirmation
}

func (a *lab) frameDelta() time.Duration {
	return min(50*time.Millisecond, max(time.Duration(0), a.now.Sub(a.previousFrame)))
}

func (a *lab) chromeOpacity(c *ui.Context, opacity *motion.Spring, near bool) {
	target, period := 1., motion.Press
	if a.hideChrome && !near && !a.menu.open && !a.paper.lastTyping.IsZero() {
		target, period = 0, motion.Control
		idle := a.now.Sub(a.paper.lastTyping)
		if idle >= 2*time.Second {
			target = .35
		} else {
			c.After(2*time.Second - idle)
		}
	}
	reduced := c.Preferences().ReduceMotion
	if step(opacity, target, a.frameDelta(), period, true, reduced || near || a.menu.open || !a.hideChrome) {
		c.AnimationFrame()
	}
}

func (a *lab) updateChrome(c *ui.Context, near bool) {
	a.chromeOpacity(c, &a.chrome.opacity, near)
	reduced := c.Preferences().ReduceMotion
	dirty := 0.
	if a.doc.Dirty() {
		dirty = 1
	}
	if step(&a.chrome.dirty, dirty, a.frameDelta(), motion.Press, true, reduced || a.previousFrame.IsZero()) {
		c.AnimationFrame()
	}
}

func (a *lab) chromeButtonRect(index int) ui.Rect {
	top := float32(12)
	if runtime.GOOS == "darwin" {
		top = 52
	}
	top += float32(index * 40)
	if index == 3 {
		top += 8
	}
	return ui.Rect{X: 14, Y: top, W: 32, H: 32}
}

func (a *lab) chromeHover(c *ui.Context, since *time.Time, hovered bool) bool {
	if !hovered || a.menu.open || a.files.confirm != nil {
		*since = time.Time{}
		return false
	}
	if since.IsZero() {
		*since = a.now
	}
	const delay = 600 * time.Millisecond
	if elapsed := a.now.Sub(*since); elapsed < delay {
		c.After(delay - elapsed)
		return false
	}
	return true
}

func (a *lab) circleButton(c *ui.Context, r ui.Rect, label string, icon int, selected bool, opacity float64, state *circleMotion, pal palette) ui.Element {
	key := icon
	switch icon {
	case mutedIcon:
		key = soundIcon
	case pauseIcon:
		key = playIcon
	}
	b := ui.ButtonBase(c).Key(key).Label(label).KeepFocus().Absolute().Left(r.X).Top(r.Y).Size(r.W, r.H).Radius(r.H / 2)
	hover, active := 0., 0.
	period := motion.Control
	if b.Hovered() {
		hover, period = 1, motion.Press
	}
	if selected {
		active = 1
	}
	dt, reduced := a.frameDelta(), c.Preferences().ReduceMotion
	if step(&state.hover, hover, dt, period, true, reduced) {
		c.AnimationFrame()
	}
	if step(&state.active, active, dt, motion.Press, true, reduced) {
		c.AnimationFrame()
	}
	mix := float32(state.active.Value)
	ink := pal.speaker.Mix(pal.paper, mix)
	return b.Background(pal.text.Alpha(.08*float32(state.hover.Value)).Over(pal.paper).Mix(pal.text, mix)).
		Border(1, pal.text.Alpha(.12*(1-mix))).Opacity(float32(opacity)).
		Draw(func(p *ui.Painter, box ui.Rect) { drawChromeIcon(p, box, icon, ink) })
}

func (a *lab) renderChrome(c *ui.Context, width, height float32, pal palette) {
	for index, label := range chromeLabels {
		r := a.chromeButtonRect(index)
		state := &a.chrome.buttons[index]
		b := a.circleButton(c, r, label, index, a.menu.open && a.menu.chrome == index, a.chrome.opacity.Value, state, pal)
		if b.Clicked() {
			a.toggleChromeMenu(index)
		}
		if a.chromeHover(c, &state.hoverSince, b.Hovered()) {
			chromeTooltip(c, r.X+r.W+6, r.Y+2, width, label+"  "+menuChord(index), pal)
		}
	}
	if a.chrome.nameHint {
		r := a.menu.fileAnchor
		chromeTooltip(c, r.X, r.Y+r.H+5, width, a.doc.Path, pal)
	}
	a.renderPaperTooltip(c, width, pal)
	if notice := a.doc.Editor.FlowNotice(); notice != a.chrome.flowNotice {
		a.chrome.flowNotice = notice
		if notice != "" {
			a.showFileToast(notice)
		}
	}
	a.renderToast(c, height, pal)
}

func chromeTooltip(c *ui.Context, x, y, windowWidth float32, label string, pal palette) {
	chromeTooltipAt(c, x, y, windowWidth, label, pal, false)
}

func chromeTooltipAt(c *ui.Context, x, y, windowWidth float32, label string, pal palette, leftward bool) {
	row := ui.Row(c).Absolute().Top(y).Height(28)
	if leftward {
		row.Right(windowWidth - x).MaxWidth(max(0, x-8))
	} else {
		row.Left(x).MaxWidth(max(0, windowWidth-x-8))
	}
	row.Padding(0, 9).
		AlignItems(ui.Center).Radius(8).Background(popupFill(pal)).Border(1, pal.text.Alpha(.10)).
		Shadow(0, 2, 10, 0, ui.RGBA(0, 0, 0, .14)).Role(ui.RoleNone).Children(func() {
		ui.Text(c, label).FontSize(12).TextColor(pal.text).SingleLine().MinWidth(0)
	})
}

func (a *lab) renderFileName(c *ui.Context, width float32, pal palette) {
	fileButton := a.chromeButtonRect(0)
	x := fileButton.X + fileButton.W + 12
	if bar := c.TitleBar(); runtime.GOOS == "darwin" && bar.Left != 0 {
		x = bar.Left + 12
	}
	room := min(200, (width-modeSwitcherWidth)/2-x-20)
	a.chrome.nameVisible = room >= 56
	a.chrome.nameHint = false
	a.menu.fileAnchor = ui.Rect{}
	if !a.chrome.nameVisible {
		a.chromeHover(c, &a.chrome.nameHoverSince, false)
		return
	}
	r := ui.Rect{X: x, Y: 13, W: room, H: 26}
	a.menu.fileAnchor = r
	b := ui.ButtonBase(c).Label(a.fileName()).KeepFocus().Absolute().Left(x).Top(r.Y).Size(r.W, r.H).
		Row().Gap(6).Justify(ui.Start).AlignItems(ui.Center).Opacity(float32(a.chrome.opacity.Value))
	if b.Clicked() {
		a.toggleChromeMenu(0)
	}
	a.chrome.nameHint = a.chromeHover(c, &a.chrome.nameHoverSince, b.Hovered()) && a.doc.Path != ""
	b.Children(func() {
		if a.chrome.dirty.Value > 0 {
			ui.Box(c).Size(6, 6).Radius(3).Shrink(0).Background(pal.text.Alpha(.7 * float32(a.chrome.dirty.Value)))
		}
		ui.Text(c, a.fileName()).FontSize(12).TextColor(pal.speaker.Alpha(.72)).SingleLine().MinWidth(0)
	})
}

func drawChromeIcon(p *ui.Painter, box ui.Rect, index int, ink ui.Color) {
	x, y := box.X+(box.W-16)/2, box.Y+(box.H-16)/2
	line := func(x0, y0, x1, y1 float32) {
		p.StrokePolyline([][2]float32{{x + x0, y + y0}, {x + x1, y + y1}}, 1.5, ink)
	}
	switch index {
	case 0:
		var path ui.Path
		path.MoveTo(x+3, y+1).LineTo(x+9, y+1).LineTo(x+13, y+5).
			LineTo(x+13, y+15).LineTo(x+3, y+15).Close()
		p.StrokePath(&path, 1.5, ink)
		line(9, 1, 9, 5)
		line(9, 5, 13, 5)
	case 1:
		line(1, 3, 15, 3)
		line(1, 8, 15, 8)
		line(1, 13, 15, 13)
	case 2:
		p.Stroke(ui.Rect{X: x + 1, Y: y + 2, W: 14, H: 12}, ink, 2, 1.5)
		line(8, 2, 8, 14)
	case 3:
		for i, knob := range []float32{5, 11, 6} {
			at := float32(3 + 5*i)
			line(1, at, knob-2, at)
			line(knob+2, at, 15, at)
			p.Stroke(ui.Rect{X: x + knob - 2, Y: y + at - 2, W: 4, H: 4}, ink, 2, 1.5)
		}
	case folderIcon:
		var path ui.Path
		path.MoveTo(x+1, y+4).LineTo(x+6, y+4).LineTo(x+8, y+6).LineTo(x+15, y+6).LineTo(x+15, y+13).LineTo(x+1, y+13).Close()
		p.StrokePath(&path, 1.5, ink)
	case aspectIcon:
		p.Stroke(ui.Rect{X: x + 1, Y: y + 3, W: 14, H: 10}, ink, 2, 1.5)
	case soundIcon, mutedIcon:
		var path ui.Path
		path.MoveTo(x+1, y+6).LineTo(x+4, y+6).LineTo(x+8, y+2).LineTo(x+8, y+14).LineTo(x+4, y+10).LineTo(x+1, y+10).Close()
		p.StrokePath(&path, 1.5, ink)
		path = ui.Path{}
		path.MoveTo(x+11, y+4).QuadTo(x+15, y+8, x+11, y+12)
		p.StrokePath(&path, 1.5, ink)
		if index == mutedIcon {
			line(2, 1, 15, 15)
		}
	case playIcon:
		var path ui.Path
		path.MoveTo(x+5.5, y+2).LineTo(x+16, y+8).LineTo(x+5.5, y+14).Close()
		p.FillPath(&path, ink)
	case autoPlayIcon:
		for _, dx := range []float32{1, 8} {
			var path ui.Path
			path.MoveTo(x+dx, y+3).LineTo(x+dx+7, y+8).LineTo(x+dx, y+13).Close()
			p.FillPath(&path, ink)
		}
	case restartIcon:
		line(3, 2, 3, 14)
		var path ui.Path
		path.MoveTo(x+14, y+2).LineTo(x+4.5, y+8).LineTo(x+14, y+14).Close()
		p.FillPath(&path, ink)
	case pauseIcon:
		line(5, 2, 5, 14)
		line(11, 2, 11, 14)
	}
}

func menuChord(index int) string {
	name := "Alt"
	if runtime.GOOS == "darwin" {
		name = "Option"
	}
	return fmt.Sprintf("%s+%d", name, index+1)
}

func shortcut(key string) string {
	mod := "Ctrl"
	if runtime.GOOS == "darwin" {
		mod = "Cmd"
	}
	return mod + "+" + key
}

func (a *lab) chromeMenu(index int) []menuItem {
	switch index {
	case 0:
		return a.fileMenu()
	case 1:
		return a.navigationMenu()
	case 2:
		return a.displayMenu()
	default:
		var items []menuItem
		items = append(items, menuItem{heading: true, label: "外观"})
		for _, option := range []struct {
			label string
			theme mygo.ThemeSource
		}{{"跟随系统", mygo.ThemeSystem}, {"浅色", mygo.ThemeLight}, {"深色", mygo.ThemeDark}} {
			items = append(items, menuItem{label: option.label, checked: a.appearance == option.theme,
				keepOpen: true, radio: true, action: func() { a.setAppearance(option.theme) }})
		}
		return append(items, menuItem{separator: true}, menuItem{label: "打字时隐藏按钮和文件名",
			checked: a.hideChrome, keepOpen: true, action: func() { a.hideChrome = !a.hideChrome }})
	}
}

func (a *lab) fileMenu() []menuItem {
	items := []menuItem{
		{label: "新建", shortcut: shortcut("N"), action: a.requestNew},
		{label: "打开…", shortcut: shortcut("O"), action: a.requestOpen},
		{label: "保存", shortcut: shortcut("S"), action: a.saveFile},
		{label: "另存为…", shortcut: shortcut("Shift+S"), action: a.saveAs},
		{separator: true},
		{label: "导出译文表…", action: a.exportTranslationTable},
		{label: "导入译文表…", action: a.importTranslationTable},
	}
	if len(a.files.state.Recent) > 0 {
		items = append(items, menuItem{separator: true}, menuItem{heading: true, label: "最近打开"})
		for _, entry := range a.files.state.Recent[:min(6, len(a.files.state.Recent))] {
			items = append(items, menuItem{label: filepath.Base(entry.Path), detail: filepath.Base(filepath.Dir(entry.Path)),
				dot: a.doc.Path == entry.Path, action: func() { a.requestRecent(entry.Path) }})
		}
		items = append(items, menuItem{label: "清空列表", action: a.clearRecent})
	}
	return append(items, menuItem{separator: true}, menuItem{label: "在文件夹中显示",
		disabled: a.doc.Path == "", action: a.revealFile})
}

func (a *lab) navigationMenu() []menuItem {
	e := a.doc.Editor
	items := []menuItem{
		{label: "查找", shortcut: shortcut("F"), action: a.openSearch},
		{label: "跳到试读位置", shortcut: shortcut("J"), disabled: a.previewPosition().Block == 0,
			action: func() { a.jumpToPreview(a.now) }},
	}
	if e.Mode == ktory.Writing {
		if available, loop, repeat := e.ChoiceToggles(); available {
			items = append(items, menuItem{separator: true}, menuItem{heading: true, label: "选项组"},
				menuItem{label: "循环出现", shortcut: shortcut("Shift+L"), checked: loop, keepOpen: true,
					action: func() { a.toggleChoice(true) }},
				menuItem{label: "这个选项可重复", shortcut: shortcut("Shift+R"), checked: repeat, keepOpen: true,
					action: func() { a.toggleChoice(false) }},
				menuItem{label: "删除这个选项", action: func() { a.deleteChoice(false) }},
				menuItem{label: "删除整个选项组", action: func() { a.deleteChoice(true) }})
		}
		items = append(items, menuItem{separator: true}, menuItem{heading: true, label: "插入"})
		for _, candidate := range e.InsertionCandidates() {
			items = append(items, menuItem{label: candidate.Label, shortcut: candidate.Hint, action: func() {
				e.BeginFlow(candidate.Kind)
				a.paperRef.Focus()
				a.paper.verticalSet = false
				a.paper.userAction(a.now, true)
			}})
		}
	}
	if e.Mode == ktory.Performance || e.Mode == ktory.ScriptMode {
		items = append(items, menuItem{separator: true}, menuItem{heading: true, label: "编辑"},
			menuItem{label: "缩进", shortcut: shortcut("]"), action: func() { a.indent(ktory.Indent) }},
			menuItem{label: "退缩进", shortcut: shortcut("["), action: func() { a.indent(ktory.Outdent) }})
	}
	items = append(items, menuItem{separator: true}, menuItem{heading: true, label: "大纲"},
		menuItem{label: "开头", action: func() { a.goToSourceLine(outlineDestination(e.Script.Lines, -1)) }})
	current, _ := e.CursorBlock()
	for i, line := range e.Script.Lines {
		if line.Kind == ktory.Section {
			items = append(items, menuItem{label: lineSlice(e, line.BodyStart, line.BodyEnd),
				checked: current.Line.SectionStart == i && current.ID != 0,
				action:  func() { a.goToSourceLine(outlineDestination(e.Script.Lines, i)) }})
		}
	}
	return items
}

func (a *lab) deleteChoice(wholeGroup bool) {
	if a.doc.Editor.DeleteChoice(wholeGroup) {
		a.paperRef.Focus()
		a.paper.verticalSet = false
		a.paper.userAction(a.now, true)
	}
}

func outlineDestination(lines []ktory.Line, section int) int {
	for i := section + 1; i < len(lines); i++ {
		line := lines[i]
		if section >= 0 && line.Kind != ktory.Blank && line.SectionStart != section {
			break
		}
		if line.IsBeat() {
			return i
		}
	}
	return section
}

func (a *lab) goToSourceLine(line int) {
	if a.client.marked != nil {
		return
	}
	pos := manuscriptPosition(a.doc.Editor, line)
	if pos.Block == 0 {
		return
	}
	a.doc.Editor.SetCursor(pos, false)
	a.paperRef.Focus()
	a.paper.manual = time.Time{}
	a.paper.verticalSet = false
	a.paper.userAction(a.now, false)
}

func (a *lab) displayMenu() []menuItem {
	var items []menuItem
	for i, option := range []struct {
		label string
		mode  ktory.Mode
	}{{"写作", ktory.Writing}, {"演出", ktory.Performance}, {"翻译", ktory.TranslationMode}, {"脚本", ktory.ScriptMode}} {
		items = append(items, menuItem{label: option.label, shortcut: shortcut(fmt.Sprint(i + 1)),
			checked: a.doc.Editor.Mode == option.mode, keepOpen: true, radio: true, action: func() { a.setMode(option.mode) }})
	}
	return append(items,
		menuItem{separator: true},
		menuItem{label: "试读区", shortcut: shortcut("\\"), checked: !a.previewClosed, keepOpen: true, action: a.togglePreview},
		menuItem{label: "试读区：文字", checked: !a.stageMode, keepOpen: true, radio: true, action: func() { a.setStageMode(false) }},
		menuItem{label: "试读区：舞台", shortcut: shortcut("Shift+\\"), checked: a.stageMode, keepOpen: true, radio: true, action: func() { a.setStageMode(true) }},
		menuItem{separator: true},
		menuItem{label: "打字机滚动", shortcut: shortcut("T"), checked: a.typewriter, keepOpen: true, action: a.toggleTypewriter},
		menuItem{label: "专注模式", shortcut: shortcut("Shift+F"), checked: a.focus, keepOpen: true, action: func() { a.focus = !a.focus }},
		menuItem{separator: true}, menuItem{heading: true, label: fmt.Sprintf("文字大小 · %d%%", a.zoomPercent)},
		menuItem{label: "放大", shortcut: shortcut("="), disabled: a.zoomPercent == 150, action: func() { a.setZoom(a.zoomPercent + 10) }},
		menuItem{label: "缩小", shortcut: shortcut("-"), disabled: a.zoomPercent == 80, action: func() { a.setZoom(a.zoomPercent - 10) }},
		menuItem{label: "默认大小", shortcut: shortcut("0"), disabled: a.zoomPercent == 100, action: func() { a.setZoom(100) }},
	)
}

func (a *lab) togglePreview() { a.previewClosed = !a.previewClosed }

func (a *lab) toggleTypewriter() {
	a.typewriter = !a.typewriter
	a.paper.manual = time.Time{}
	a.paper.userAction(a.now, false)
}

func (a *lab) setZoom(percent int) {
	a.zoomPercent = min(150, max(80, percent))
}
