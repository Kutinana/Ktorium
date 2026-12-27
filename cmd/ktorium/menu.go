package main

import (
	"slices"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
	"ktorium/motion"
)

const (
	chromePopupSlide         = 4
	menuPadding      float32 = 5
	menuRow          float32 = 32
	menuMargin       float32 = 12
	menuMinWidth     float32 = 220
	menuMaxWidth     float32 = 480
	menuRowPadding   float32 = 10
	menuMarkWidth    float32 = 18
	menuAuxGap       float32 = 8
	menuDetailMax    float32 = 144
)

type menuItem struct {
	id, label, detail, shortcut    string
	checked, disabled, keepOpen    bool
	heading, separator, dot, radio bool
	outlineSection                 bool
	action                         func()
	children                       []menuItem
}

func (i menuItem) height() float32 {
	switch {
	case i.separator:
		return 11
	case i.heading:
		return 22
	default:
		return menuRow
	}
}

func (i menuItem) available() bool {
	return !i.heading && !i.separator && !i.disabled && (i.action != nil || len(i.children) != 0)
}

type popupMenu struct {
	open, settings, dialog, pinned     bool
	chrome                             int
	id                                 string
	anchor, fileAnchor                 ui.Rect
	entries                            []menuItem
	tops                               []float32
	selected, hovered                  int
	revealSelection                    bool
	pointer                            ui.Point
	box                                ui.Rect
	limit                              float64
	viewport                           motion.Viewport
	wheel                              motion.Wheel
	edge, fade, slide, highlight, glow motion.Spring
	wheelUntil, lastFrame, leaveSince  time.Time
	reduced                            bool
	closing                            []popupMenu
	child, parent                      *popupMenu
	hoverSince                         time.Time
	over                               bool
}

func popupFill(pal palette) ui.Color {
	if pal.dark {
		return ui.Hex("#2C2925")
	}
	return ui.Hex("#FFFCF6")
}

func (a *lab) toggleChromeMenu(index int) {
	if a.menu.open && a.menu.chrome == index {
		if !a.menu.pinned {
			a.menu.pinned = true
			a.menu.leaveSince = time.Time{}
			return
		}
		a.menu.open = false
		return
	}
	a.showChromeMenu(index)
}

func (a *lab) hoverChromeMenu(index int, pinned bool) {
	if index < 0 || index >= chromeMenuCount || a.client.marked != nil || a.search.marked || a.files.confirm != nil ||
		a.menu.open && a.menu.chrome == index {
		return
	}
	if a.settingsPage.open {
		a.closeSettingsPage()
	}
	a.menu.start(index, "", a.chromeButtonRect(index), a.chromeMenu(index))
	a.menu.pinned = pinned
}

func (a *lab) showChromeMenu(index int) {
	if index < 0 || index >= chromeMenuCount || a.client.marked != nil || a.search.marked || a.files.confirm != nil ||
		a.menu.open && a.menu.chrome == index {
		if a.menu.open && a.menu.chrome == index {
			a.menu.pinned = true
		}
		return
	}
	a.prepareChromeMenu(index)
	a.menu.start(index, "", a.chromeButtonRect(index), a.chromeMenu(index))
}

func (a *lab) prepareChromeMenu(index int) {
	if a.settingsPage.open {
		a.closeSettingsPage()
	}
	if (index != chromeEdit && index != chromeHelp) || !a.pendingOption() {
		a.doc.Editor.FinishWritingInput()
	}
}

func (a *lab) pendingOption() bool {
	block, _ := a.doc.Editor.CursorBlock()
	return block.Draft && block.Kind == ktory.Option
}

func dropdownButton(c *ui.Context, pal palette, key, label string, width float32) ui.Element {
	button := ui.ButtonBase(c).Key(key).Label(label).Width(width).Height(28).PaddingX(12).Radius(8).
		Border(1, pal.text.Alpha(.15)).Row().AlignItems(ui.Center).Gap(8)
	if button.Hovered() {
		button.Background(pal.text.Alpha(.08))
	}
	settingDropdownChevron(button, pal.speaker)
	return button.Children(func() {
		ui.Text(c, label).FontSize(13).TextColor(pal.text).SingleLine().MinWidth(0).Grow(1)
	})
}

// Modal dropdowns share the settings menu's animation and keyboard handling,
// while retaining the dialog's focus and dismissing the menu first on Escape.
func (a *lab) dialogDropdown(c *ui.Context, pal palette, key, label string, width float32, disabled bool, options func() []menuItem) ui.Element {
	button := dropdownButton(c, pal, key, label, width).Role(ui.RolePopUpButton).HasPopup(ui.PopupMenu).
		Shrink(0).Disabled(disabled)
	if button.Clicked() || button.Shortcut(0, ui.KeyDown) || button.Shortcut(0, ui.KeyUp) {
		a.openDropdown(key, button.Bounds(), options())
		if a.menu.open && a.menu.id == key {
			a.menu.dialog = true
			a.menu.selected = slices.IndexFunc(a.menu.entries, func(item menuItem) bool {
				return item.checked && item.available()
			})
			a.menu.revealSelection = a.menu.selected >= 0
		}
	}
	open := a.menu.open && a.menu.id == key
	if open {
		a.menu.anchor = button.Bounds()
		button.Background(pal.text.Alpha(.08))
	}
	return button.Expanded(open)
}

func (a *lab) openDropdown(id string, anchor ui.Rect, entries []menuItem) {
	if a.client.marked != nil || a.search.marked || a.files.confirm != nil || anchor.W <= 0 || anchor.H <= 0 {
		return
	}
	if a.menu.open && a.menu.chrome < 0 && a.menu.id == id {
		a.menu.open = false
		return
	}
	a.menu.start(-1, id, anchor, entries)
}

func (a *lab) refreshDropdown(id string, entries []menuItem, anchors ...ui.Rect) {
	if a.menu.open && a.menu.chrome < 0 && a.menu.id == id {
		a.menu.entries = entries
		if len(anchors) != 0 && anchors[0].W > 0 && anchors[0].H > 0 {
			a.menu.anchor = anchors[0]
		}
	}
}

func (m *popupMenu) start(chrome int, id string, anchor ui.Rect, entries []menuItem) {
	m.child, m.hoverSince = nil, time.Time{}
	if (m.chrome != chrome || m.id != id) && (m.chrome >= 0 || chrome >= 0) {
		if m.chrome >= 0 && m.fade.Value > 0 {
			closing := *m
			closing.open, closing.closing = false, nil
			closing.fade.Velocity = min(0, closing.fade.Velocity)
			m.closing = append(m.closing, closing)
			m.tops = nil
		}
		m.fade, m.slide = motion.Spring{}, motion.Spring{}
		for i, closing := range m.closing {
			if closing.chrome == chrome {
				m.fade, m.slide = closing.fade, closing.slide
				m.fade.Velocity = max(0, m.fade.Velocity)
				m.closing = slices.Delete(m.closing, i, i+1)
				break
			}
		}
	}
	if m.fade.Value == 0 && m.fade.Target == 0 {
		if chrome == chromeHelp {
			m.slide.Snap(chromePopupSlide)
		} else {
			m.slide.Snap(-chromePopupSlide)
		}
	}
	m.open, m.pinned, m.chrome, m.id, m.anchor, m.entries = true, true, chrome, id, anchor, entries
	m.selected, m.hovered, m.revealSelection = -1, -1, false
	m.settings, m.dialog = false, false
	m.glow.Snap(0)
	m.viewport.Snap(0)
	m.wheel.Reset()
	m.edge.Snap(0)
	m.wheelUntil, m.leaveSince = time.Time{}, time.Time{}
}

func (m *popupMenu) selectRelative(direction int) {
	count := len(m.entries)
	if count == 0 {
		return
	}
	current := m.selected
	if m.hovered >= 0 {
		current = m.hovered
	}
	if current < 0 && direction < 0 {
		current = 0
	}
	for range count {
		current = (current + direction + count) % count
		if !m.entries[current].available() {
			continue
		}
		m.selected, m.hovered, m.revealSelection = current, -1, true
		return
	}
}

func (m *popupMenu) invoke(index int) {
	if !m.open || index < 0 || index >= len(m.entries) {
		return
	}
	item := m.entries[index]
	if !item.available() {
		return
	}
	if len(item.children) > 0 {
		m.openChild(index, true)
		return
	}
	if !item.keepOpen {
		m.open = false
		if m.parent != nil {
			m.parent.open = false
		}
	} else {
		m.pinned = true
	}
	item.action()
}

func (m *popupMenu) openChild(index int, keyboard bool) {
	item := m.entries[index]
	if m.child == nil || !m.child.open || m.child.id != item.id {
		m.child = &popupMenu{parent: m, chrome: -1}
		m.child.start(-1, item.id, ui.Rect{}, item.children)
	}
	m.selected = index
	if keyboard {
		m.hovered, m.pinned = -1, true
		m.child.selectRelative(1)
	}
}

func (m *popupMenu) activeIndex() int {
	if m.hovered >= 0 {
		return m.hovered
	}
	return m.selected
}

func (a *lab) menuKey(ev ui.InputEvent) bool {
	if !a.menu.open || ev.Kind != ui.InputKeyDown || ev.Mods != 0 || a.client.marked != nil {
		return false
	}
	m := &a.menu
	if m.child != nil && m.child.open {
		if ev.Key == ui.KeyLeft || ev.Key == ui.KeyEscape {
			m.child.open, m.hovered = false, -1
			return true
		}
		m = m.child
	}
	switch ev.Key {
	case ui.KeyEscape:
		m.open = false
	case ui.KeyHome, ui.KeyEnd:
		m.selected, m.hovered = -1, -1
		if ev.Key == ui.KeyHome {
			m.selectRelative(1)
		} else {
			m.selectRelative(-1)
		}
	case ui.KeyUp:
		m.selectRelative(-1)
	case ui.KeyDown:
		m.selectRelative(1)
	case ui.KeyEnter, ui.KeySpace:
		index := m.activeIndex()
		if index < 0 {
			m.selectRelative(1)
			index = m.selected
		}
		m.invoke(index)
	case ui.KeyLeft, ui.KeyRight:
		if i := m.activeIndex(); ev.Key == ui.KeyRight && i >= 0 && i < len(m.entries) && len(m.entries[i].children) != 0 {
			m.openChild(i, true)
			return true
		}
		if m.chrome >= 0 {
			direction := 1
			if ev.Key == ui.KeyLeft {
				direction = -1
			}
			next := (m.chrome + direction + chromeMenuCount) % chromeMenuCount
			if next == chromeScript {
				next += direction
			}
			a.showChromeMenu(next)
		}
	default:
		return false
	}
	return true
}

func (m *popupMenu) place(c *ui.Context, width, height float32) {
	maxWidth := max(0, width-2*menuMargin)
	limit := min(menuMaxWidth, maxWidth)
	top, wantedWidth := float32(0), menuMinWidth
	m.tops = m.tops[:0]
	for _, item := range m.entries {
		m.tops = append(m.tops, top)
		top += item.height()
		if wantedWidth >= limit || item.separator {
			continue
		}
		size, inset := float32(13), 2*(menuPadding+menuRowPadding)
		if item.heading {
			size = 11
		} else {
			inset += menuMarkWidth + menuAuxWidth(c, item.detail, menuDetailMax) + menuAuxWidth(c, item.shortcut, limit)
		}
		labelWidth, _ := c.MeasureText(0, ui.Span{Text: item.label, Size: size})
		wantedWidth = max(wantedWidth, inset+labelWidth)
	}
	maxHeight := max(0, height-2*menuMargin)
	w, h := min(wantedWidth, limit), min(top+2*menuPadding, maxHeight)
	x, y := m.anchor.X, m.anchor.Y+m.anchor.H+6
	if (m.settings || m.dialog) && y+h > height-menuMargin {
		above := m.anchor.Y - 6 - menuMargin
		below := height - menuMargin - y
		if above > 0 {
			h = max(0, min(h, above))
			y = m.anchor.Y - 6 - h
		} else {
			h = max(0, min(h, below))
		}
	}
	if m.dialog || m.id == "preview-secondary" || m.id == "preview-conditions" {
		x = m.anchor.X + m.anchor.W - w
	}
	if m.chrome >= 0 {
		x, y = m.anchor.X+m.anchor.W+8, m.anchor.Y
		if m.chrome == chromeHelp {
			y += m.anchor.H - h
		}
	}
	if m.parent != nil {
		x, y = m.anchor.X+m.anchor.W+3, m.anchor.Y-menuPadding
		if x+w > width-menuMargin && m.anchor.X >= w+menuMargin+3 {
			x = m.anchor.X - w - 3
		}
	}
	m.box = ui.Rect{X: min(max(menuMargin, x), max(menuMargin, width-menuMargin-w)),
		Y: min(max(menuMargin, y), max(menuMargin, height-menuMargin-h)), W: w, H: h}
	m.limit = max(0, float64(top-h+2*menuPadding))
}

func menuAuxWidth(c *ui.Context, text string, limit float32) float32 {
	if text == "" {
		return 0
	}
	w, _ := c.MeasureText(0, ui.Span{Text: text, Size: 11})
	return min(limit, w) + menuAuxGap
}

func (m *popupMenu) scrollToSelection() {
	if !m.revealSelection || m.selected < 0 || m.selected >= len(m.tops) {
		return
	}
	m.revealSelection = false
	m.edge.Snap(0)
	m.wheel.Reset()
	top := float64(m.tops[m.selected])
	bottom := top + float64(menuRow-max(0, m.box.H-2*menuPadding))
	want := min(m.limit, max(0, min(top, max(bottom, m.viewport.Value))))
	if m.reduced {
		m.viewport.Snap(want)
	} else {
		m.viewport.Retarget(want)
	}
}

func (m *popupMenu) inputScroll(ev ui.InputEvent) bool {
	if m.limit == 0 || ev.DY == 0 {
		return true
	}
	m.selected, m.child = -1, nil
	m.viewport.Snap(m.viewport.Value)
	if ev.Precise || m.reduced {
		m.wheel.Reset()
		m.applyScroll(float64(ev.DY), false)
		m.wheelUntil = ev.Time.Add(60 * time.Millisecond)
	} else {
		m.wheel.Add(float64(ev.DY))
	}
	return true
}

func (m *popupMenu) applyScroll(delta float64, wheel bool) {
	band := motion.Band(float64(m.box.H))
	if edge := m.edge.Value; edge*delta < 0 {
		pulled := motion.Pull(edge, delta, band, wheel)
		m.edge.Snap(pulled)
		delta -= pulled - edge
	}
	want := m.viewport.Value + delta
	value := min(max(0, want), m.limit)
	m.viewport.Snap(value)
	if !m.reduced && value != want {
		m.edge.Snap(motion.Pull(m.edge.Value, want-value, band, wheel))
	}
}

func (m *popupMenu) update(c *ui.Context, reduced bool) time.Duration {
	now := c.Now()
	dt := animationDelta(now, m.lastFrame)
	m.lastFrame = now
	m.reduced = reduced
	moving := stepVisibility(&m.fade, m.open, dt, m.reduced)
	moving = step(&m.slide, 0, dt, motion.Layout, false, m.reduced) || moving
	if !m.open {
		if moving {
			c.AnimationFrame()
		}
		return dt
	}
	if m.viewport.Value > m.limit {
		m.viewport.Snap(m.limit)
	}
	m.scrollToSelection()
	if m.reduced {
		m.edge.Snap(0)
		m.viewport.Step(motion.ViewportLimit)
		if m.wheel.Active() {
			m.applyScroll(m.wheel.Finish(), false)
		}
	}
	moving = m.viewport.Step(dt) || moving
	if m.wheel.Active() {
		m.applyScroll(m.wheel.Step(dt), true)
		moving = moving || m.wheel.Active()
	}
	if m.edge.Value != 0 && !m.wheel.Active() {
		if now.Before(m.wheelUntil) && !m.reduced {
			c.After(m.wheelUntil.Sub(now))
		} else {
			moving = step(&m.edge, 0, dt, motion.EdgeReturn, false, m.reduced) || moving
		}
	}
	if moving {
		c.AnimationFrame()
	}
	return dt
}

func (a *lab) renderMenu(c *ui.Context, width, height float32, pal palette) {
	m := &a.menu
	if a.files.confirm != nil || !c.WindowActive() || c.WindowHidden() {
		m.open = false
	}
	if m.open && (m.id == "preview-main" || m.id == "preview-secondary" || m.id == "preview-conditions") {
		anchor := a.preview.toolbar.main.hit
		switch m.id {
		case "preview-secondary":
			anchor = a.preview.toolbar.secondary.hit
		case "preview-conditions":
			anchor = a.preview.toolbar.conditions.hit
		}
		if !a.splitShown || anchor.W == 0 {
			m.open = false
		} else {
			m.anchor = offsetRect(anchor, a.previewOrigin(), 0)
		}
	}
	if m.open && m.chrome >= 0 {
		m.entries = a.chromeMenu(m.chrome)
		m.anchor = a.chromeButtonRect(m.chrome)
	}
	if m.open || m.fade.Value > 0 {
		m.place(c, width, height)
	}
	reduced := a.reduceMotion(c)
	for i := range m.closing {
		m.closing[i].update(c, reduced)
	}
	m.closing = slices.DeleteFunc(m.closing, func(closing popupMenu) bool { return closing.fade.Value == 0 })
	dt := m.update(c, reduced)
	visible := m.open || m.fade.Value > 0
	if !visible {
		m.entries = nil
		if len(m.closing) == 0 {
			return
		}
	}
	ui.Overlay(c, func() {
		if m.open {
			a.menuBackdrop(c)
		}
		for i := range m.closing {
			closing := &m.closing[i]
			a.menuPanel(c, closing, "closing-chrome-menu-"+strconv.Itoa(closing.chrome), pal, dt)
		}
		if visible {
			key := "closing-menu"
			if m.open {
				key = "open-menu"
			}
			a.menuPanel(c, m, key, pal, dt)
			if child := m.child; child != nil {
				i := m.selected
				if !m.open || i < 0 || i >= len(m.entries) || m.entries[i].id != child.id {
					child.open = false
				} else if child.open {
					child.entries = m.entries[i].children
					child.anchor = ui.Rect{X: m.box.X, Y: m.box.Y + menuPadding + m.tops[i] - float32(m.viewport.Value+m.edge.Value), W: m.box.W, H: menuRow}
					child.place(c, width, height)
				}
				childDT := child.update(c, reduced)
				if child.open || child.fade.Value > 0 {
					a.menuPanel(c, child, "submenu-"+child.id, pal, childDT)
				} else {
					m.child = nil
				}
			}
		}
	})
}

func (a *lab) menuBackdrop(c *ui.Context) {
	m := &a.menu
	var anchors [chromeCount + 4 + len(stagePreviewButtons)]ui.Rect
	for i := range chromeLabels {
		anchors[i] = a.chromeButtonRect(i)
	}
	if a.splitShown {
		buttons := previewButtonLists[a.stageMode]
		for i := range buttons {
			anchors[chromeCount+3+i] = a.previewButtonRect(i, len(buttons))
			anchors[chromeCount+3+i].Y = float32(a.chrome.previewButtons[i].y.Value)
		}
		anchors[len(anchors)-1] = a.previewJumpRect()
	}
	anchors[chromeCount], anchors[chromeCount+1] = m.fileAnchor, m.anchor
	bar := c.TitleBar()
	ww, _ := c.Size()
	anchors[chromeCount+2] = ui.Rect{X: ww - bar.Right, W: bar.Right, H: bar.Height}
	backdrop := ui.Box(c).Key("menu-backdrop").Absolute().Left(0).Top(0).Right(0).Bottom(0).KeepFocus().Role(ui.RoleNone)
	if m.settings {
		backdrop.ScrollThrough()
	}
	backdrop.HitTest(func(x, y float32, _ ui.Rect) bool {
		if x < bar.Left && y < bar.Bottom {
			return false
		}
		for _, anchor := range anchors {
			if anchor.Contains(x, y) {
				return false
			}
		}
		return true
	}).HandleInput(func(ev ui.InputEvent) bool {
		if ev.Kind == ui.InputPointerDown {
			m.open = false
			return true
		}
		return false
	})
}

func (a *lab) menuPanel(c *ui.Context, m *popupMenu, key string, pal palette, dt time.Duration) {
	x, y := float32(m.slide.Value), float32(0)
	if m.chrome == chromeHelp {
		x, y = y, x
	}
	panel := ui.Box(c).Key(key).Absolute().Left(m.box.X).Top(m.box.Y).Size(m.box.W, m.box.H).
		Translate(x, y).Opacity(max(.001, float32(m.fade.Value))).Background(popupFill(pal)).Radius(11).
		Border(1, pal.text.Alpha(.10)).Shadow(0, 2, 10, 0, ui.Hex("#000000").Alpha(.14))
	if m.open {
		if m.dialog {
			panel.Modal()
		}
		panel.Role(ui.RoleMenu).Focusable().AutoFocus().FocusRing(false).KeepFocus().HandleInput(func(ev ui.InputEvent) bool {
			if ev.Kind == ui.InputScroll {
				return m.inputScroll(ev)
			}
			if m.settings && ev.Kind == ui.InputKeyDown {
				if ev.Key == ui.KeyEscape && ev.Mods == 0 || a.settingsPageRecording() {
					return a.settingsPageKey(ev)
				}
				return a.menuKey(ev) || a.handleApplicationOverlayKey(ev)
			}
			return a.applicationShortcut(ev) || a.menuKey(ev)
		})
	} else {
		panel.IgnoreInput(true).AccessHidden(true)
	}
	pointerX, pointerY, over := panel.PointerPosition()
	m.over = over || panel.Hovered()
	previous := m.hovered
	m.updateHighlight(c, pointerX, pointerY, over && m.open, dt)
	if m.open && m.chrome == chromeFile {
		if previous != m.hovered {
			m.hoverSince = c.Now()
		}
		if i := m.hovered; i >= 0 && (i != m.selected || m.child == nil || !m.child.open) {
			if elapsed := c.Now().Sub(m.hoverSince); elapsed < hoverSwitchDelay {
				c.After(hoverSwitchDelay - elapsed)
			} else if len(m.entries[i].children) > 0 {
				m.openChild(i, false)
			} else if m.child != nil && m.child.open {
				m.child.open, m.selected = false, -1
			}
		}
	}
	if m.open && m.chrome >= 0 && !m.pinned {
		if m.over || m.child != nil && m.child.open && m.child.over || a.chrome.buttonHovered[m.chrome] {
			m.leaveSince = time.Time{}
		} else {
			if m.leaveSince.IsZero() {
				m.leaveSince = a.now
			}
			if elapsed := a.now.Sub(m.leaveSince); elapsed >= hoverCloseDelay {
				m.open = false
			} else {
				c.After(hoverCloseDelay - elapsed)
			}
		}
	}
	panel.Children(func() {
		ui.Box(c).Absolute().Left(menuPadding).Top(menuPadding).Right(menuPadding).Bottom(menuPadding).Clip().Children(func() {
			width, height := m.box.W-2*menuPadding, m.box.H-2*menuPadding
			scroll := float32(m.viewport.Value + m.edge.Value)
			if m.glow.Value > 0 {
				ui.Box(c).Absolute().Left(0).Top(float32(m.highlight.Value)-scroll).Size(width, menuRow).Radius(6).
					Background(pal.text.Alpha(.10 * float32(m.glow.Value))).PassThrough().Role(ui.RoleNone)
			}
			for i, item := range m.entries {
				location := m.tops[i] - scroll
				if location+item.height() <= 0 || location >= height {
					continue
				}
				renderMenuItem(c, m, item, i, location, width, pal)
			}
		})
	})
}

func (m *popupMenu) updateHighlight(c *ui.Context, x, y float32, over bool, dt time.Duration) {
	pointer := ui.Point{X: x, Y: y}
	if !over {
		m.hovered = -1
	} else if m.pointer != pointer || m.hovered >= 0 {
		m.hovered = -1
		location := y - menuPadding + float32(m.viewport.Value+m.edge.Value)
		for i, item := range m.entries {
			if item.available() && location >= m.tops[i] && location < m.tops[i]+item.height() {
				m.hovered = i
				break
			}
		}
	}
	m.pointer = pointer
	index := m.activeIndex()
	alpha, moving := 0.0, false
	if index >= 0 && index < len(m.tops) && m.entries[index].available() {
		alpha = 1
		whenInvisible := m.glow.Value <= .005
		moving = step(&m.highlight, float64(m.tops[index]), dt, motion.Caret, false, m.reduced || whenInvisible)
	}
	moving = stepVisibility(&m.glow, alpha > 0, dt, m.reduced) || moving
	if moving {
		c.AnimationFrame()
	}
}

func renderMenuItem(c *ui.Context, m *popupMenu, item menuItem, index int, y, width float32, pal palette) {
	if item.separator {
		ui.Box(c).Key(index).Absolute().Top(y+5).Left(0).Size(width, 1).Background(pal.rule).PassThrough().Role(ui.RoleNone)
		return
	}
	row := ui.Row(c).Key(index).Absolute().Top(y).Left(0).Size(width, item.height()).AlignItems(ui.Center).Padding(0, menuRowPadding)
	if item.heading {
		row.Role(ui.RoleHeading).Label(item.label).Children(func() {
			ui.Text(c, item.label).FontSize(11).TextColor(pal.speaker).SingleLine().MinWidth(0)
		})
		return
	}
	role := ui.RoleMenuItem
	if item.radio {
		role = ui.RoleMenuItemRadio
	} else if item.keepOpen {
		role = ui.RoleMenuItemCheckBox
	}
	row.Role(role).Label(item.label).Description(item.detail).Checked(item.checked).KeepFocus()
	if len(item.children) > 0 {
		row.HasPopup(ui.PopupMenu).Expanded(m.child != nil && m.child.open && m.child.id == item.id)
	}
	if !item.available() {
		row.Disabled(true).DimDisabled(false).Opacity(.40)
	} else if m.open {
		row.Cursor(ui.CursorPointer).OnClick(func() { m.invoke(index) })
	}
	row.Children(func() {
		ui.Box(c).Size(menuMarkWidth, menuRow).Shrink(0).Draw(func(out *ui.Painter, r ui.Rect) {
			cx, cy := r.X+5, r.Y+r.H/2
			switch {
			case item.checked:
				var tick ui.Path
				tick.MoveTo(cx-4, cy).LineTo(cx-1, cy+3).LineTo(cx+5, cy-4)
				out.StrokePath(&tick, 1.5, pal.text)
			case item.dot:
				out.Fill(ui.Rect{X: cx - 2.5, Y: cy - 2.5, W: 5, H: 5}, pal.text, 2.5)
			}
		})
		ui.Text(c, item.label).FontSize(13).TextColor(pal.text).SingleLine().MinWidth(0).Grow(1)
		if len(item.children) > 0 {
			ui.Box(c).Size(12, menuRow).Shrink(0).Draw(func(out *ui.Painter, r ui.Rect) {
				x, y := r.X+5, r.Y+menuRow/2
				out.StrokePolyline([][2]float32{{x - 2, y - 4}, {x + 2, y}, {x - 2, y + 4}}, 1.5, pal.speaker)
			})
		}
		if item.detail != "" {
			ui.Text(c, item.detail).FontSize(11).TextColor(pal.speaker.Alpha(.78)).MaxWidth(menuDetailMax).
				MinWidth(0).Margin(0, 0, 0, menuAuxGap).SingleLine()
		}
		if item.shortcut != "" {
			shortcutLimit := max(0, width-2*menuRowPadding-menuMarkWidth-menuAuxGap)
			ui.Text(c, item.shortcut).FontSize(11).TextColor(pal.speaker.Alpha(.78)).MaxWidth(shortcutLimit).
				MinWidth(0).Margin(0, 0, 0, menuAuxGap).SingleLine().Shrink(0)
		}
	})
}
