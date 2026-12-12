package main

import (
	"fmt"
	"math"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
	"ktorium/motion"
)

const (
	settingsCardRadius      = 12
	settingsHeaderHeight    = 48
	settingSliderTrackWidth = 120
	settingSliderGap        = 8
	settingSliderThumbSize  = 14
	settingSliderFontSize   = 12
)

func isScriptSettingsCategory(category string) bool {
	return category == "speakers" || category == "languages" || category == "problems" ||
		category == "assets" || category == "projectFonts" || category == "statistics" || category == "tags" || category == "history"
}

func (a *lab) jumpToScriptLine(line int) {
	if a.client.marked != nil || line < 1 || line > len(a.doc.Editor.Script.Lines) {
		return
	}
	a.closeSettingsPage()
	index := line - 1
	e := a.doc.Editor
	if manuscriptPosition(e, index).Block != e.SourceLineID(index) {
		a.setMode(ktory.ScriptMode)
	}
	a.goToSourceLine(index)
}

func (a *lab) revealScriptLine(index int) {
	a.revealScriptLineWithFocus(index, true)
}

func (a *lab) revealScriptLineWithFocus(index int, focus bool) {
	e := a.doc.Editor
	id := e.SourceLineID(index)
	if manuscriptPosition(e, index).Block != id {
		if e.Mode != ktory.Performance {
			a.setMode(ktory.Performance)
		}
		if manuscriptPosition(e, index).Block != id {
			a.setMode(ktory.ScriptMode)
		}
	}
	a.positionSourceLine(index, focus)
}

func (a *lab) scriptSettingsDiagnostic(line int) string {
	if issue, found := a.diagnostics.errorsByLine[line]; found {
		return coreDiagnosticMessage(issue)
	}
	return ""
}

const settingsSearchHeight = 32

func pageSearch(c *ui.Context, key string, width float32, pal palette, value *string, placeholder string, ref *ui.Handle,
	preedit *string, focus *bool, onChange func(), onInput func(ui.InputEvent) bool) {
	ui.Row(c).Key(key).Size(width, settingsSearchHeight).Radius(8).PaddingX(10).Gap(8).AlignItems(ui.Center).
		Background(popupFill(pal)).Border(1, pal.text.Alpha(.10)).Children(func() {
		ui.Box(c).Size(14, 14).Shrink(0).Role(ui.RoleNone).Draw(func(out *ui.Painter, box ui.Rect) {
			out.Stroke(ui.Rect{X: box.X + 1, Y: box.Y + 1, W: 9, H: 9}, pal.speaker, 4.5, 1.4)
			out.StrokePolyline([][2]float32{{box.X + 8.5, box.Y + 8.5}, {box.X + 13, box.Y + 13}}, 1.4, pal.speaker)
		})
		input := ui.TextInputBase(c, value).Label(placeholder).Placeholder(placeholder).PlaceholderColor(pal.speaker.Alpha(.60)).
			FontSize(13).TextColor(pal.text).CaretColor(pal.text).Height(28).Grow(1).MinWidth(0).PaddingX(0).FocusRing(false).
			Bind(ref).HandleInput(onInput).ObserveInput(func(ev ui.InputEvent) {
			previous := *preedit
			trackSearchPreedit(ev, preedit)
			if *preedit != previous {
				onChange()
			}
		}).OnChange(onChange)
		if input.FocusLeft() && *preedit != "" {
			*preedit = ""
			onChange()
			c.AnimationFrame()
		}
		if *focus {
			input.Focus()
			*focus = false
		}
	})
}

type settingsContent struct {
	height      float32
	items       []settingsContentItem
	visibleRows func(offset, height, pointerY float32) []settingsContentItem
	revealRow   func(string) (settingsContentItem, bool)
}

type settingsContentItem struct {
	id        string
	y, height float32
	draw      func()
	virtual   bool
}

func (content *settingsContent) space(px float32) {
	content.height += px
}

func (content *settingsContent) add(id string, height float32, render func()) {
	content.items = append(content.items, settingsContentItem{id: id, y: content.height, height: height, draw: render})
	content.height += height
}

func (content *settingsContent) heading(c *ui.Context, pal palette, label string) *settingsContentItem {
	content.add("", 18, func() {
		ui.Text(c, label).FontSize(12).TextColor(pal.speaker).Role(ui.RoleHeading).Level(3)
	})
	content.space(4)
	return &content.items[len(content.items)-1]
}

func (a *lab) settingSections(c *ui.Context, pal palette, width float32, content *settingsContent, sections []settingsSection) {
	for index, section := range sections {
		if section.heading != "" {
			if index > 0 {
				content.space(20)
			}
			content.heading(c, pal, tr(section.heading))
		}
		for i, row := range section.rows {
			a.settingRow(c, pal, width, content, row, i > 0)
		}
	}
}

func (a *lab) settingRow(c *ui.Context, pal palette, width float32, content *settingsContent, row settingRow, separator bool) {
	controlWidth := measureSettingControl(c, row)
	nameWidth := settingLabelWidth(c, row.name, 14)
	dropdown := len(row.options) != 0 && row.dropdown
	stepped := len(row.options) >= 2 && row.stepped
	if dropdown {
		controlWidth = settingsDropdownWidth(c, activeSettingChoice(row))
	}
	stacked := len(row.options) != 0 && !dropdown && !stepped && nameWidth+16+controlWidth > width
	var footer func()
	if row.footer.run != nil {
		footer = func() { a.settingButton(c, pal, row.id+".footer", row.footer) }
	}
	if stepped {
		valueLabel := activeSettingChoice(row)
		valueWidth := settingLabelWidth(c, valueLabel, settingSliderFontSize)
		valueControl := func() {
			ui.Text(c, valueLabel).Width(valueWidth).Shrink(0).
				FontSize(settingSliderFontSize).TextAlign(ui.End).SingleLine().TextColor(pal.text)
		}
		a.settingsFormRow(c, pal, width, content, row, valueWidth, 18, separator, valueControl, func() {
			a.settingSteppedSlider(c, pal, row, width)
			if footer != nil {
				ui.Box(c).Height(6)
				footer()
			}
		})
		return
	}
	control := func() { a.settingControl(c, pal, row, controlWidth, dropdown) }
	height := float32(0)
	switch {
	case row.toggle != nil:
		height = 20
	case row.slider != nil:
		height = 24
	case controlWidth != 0:
		height = 28
	}
	if stacked {
		a.settingsFormRow(c, pal, width, content, row, 0, 0, separator, func() {}, func() {
			a.settingControl(c, pal, row, min(width, controlWidth), false)
			if footer != nil {
				ui.Box(c).Height(6)
				footer()
			}
		})
		return
	}
	a.settingsFormRow(c, pal, width, content, row, controlWidth, height, separator, control, footer)
}

func (a *lab) settingsFormRow(c *ui.Context, pal palette, width float32, content *settingsContent,
	row settingRow, controlWidth, controlHeight float32, separator bool, control, footer func()) {
	nameWidth := width
	if controlWidth > 0 {
		nameWidth = max(1, width-controlWidth-16)
	}
	name := newPreviewText(row.name, interfaceFont(14, 18, 400), nameWidth, 0, 0)
	titleHeight := max(name.box.H, controlHeight)
	height := 20 + titleHeight
	var detail previewText
	if row.detail != "" {
		detail = newPreviewText(row.detail, interfaceFont(12, 16, 400), width, 0, 0)
		height += 3 + detail.box.H
	}
	if footer != nil {
		height += 34
	}
	content.add(row.id, height, func() {
		group := ui.Column(c).Width(width).Height(height).PaddingY(10).Disabled(row.disabled)
		if row.disabled {
			group.Opacity(.40)
		}
		if separator {
			group.Draw(func(p *ui.Painter, box ui.Rect) {
				p.Fill(ui.Rect{X: box.X, Y: box.Y, W: box.W, H: 1}, pal.text.Alpha(.08), 0)
			})
		}
		group.Children(func() {
			ui.Row(c).Width(width).Height(titleHeight).AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
				settingsFormText(c, row.name, name, nameWidth, pal.text)
				control()
			})
			if row.detail != "" {
				ui.Box(c).Height(3)
				settingsFormText(c, row.detail, detail, width, pal.speaker)
			}
			if footer != nil {
				ui.Box(c).Height(6)
				footer()
			}
		})
	})
}

func settingsFormText(c *ui.Context, label string, text previewText, width float32, ink ui.Color) ui.Element {
	return ui.Box(c).Size(width, text.box.H).Shrink(0).Role(ui.RoleText).Label(label).Draw(func(p *ui.Painter, box ui.Rect) {
		paintPreviewText(p, text, box.X, box.Y, ink)
	})
}

func activeSettingChoice(row settingRow) string {
	for _, choice := range row.options {
		if choice.active {
			return row.optionLabel(choice.name)
		}
	}
	return row.optionLabel(row.options[0].name)
}

func settingsDropdownWidth(c *ui.Context, label string) float32 {
	return min(180, settingLabelWidth(c, label, 13)+40)
}

func (a *lab) settingChoiceDropdown(c *ui.Context, pal palette, row settingRow, width float32) {
	key := "setting-choice-" + row.id
	entries := make([]menuItem, 0, len(row.options))
	for _, choice := range row.options {
		entries = append(entries, menuItem{label: row.optionLabel(choice.name), checked: choice.active, action: choice.choose})
	}
	a.settingsDropdown(c, pal, key, row.name, activeSettingChoice(row), width, false, row.disabled, entries)
}

func (a *lab) settingsDropdown(c *ui.Context, pal palette, key, name, label string, width float32, italic, disabled bool, entries []menuItem) {
	button := a.scriptLanguageButton(c, pal, key, name, label, width, true, italic, disabled).AlignSelf(ui.Center).HasPopup(ui.PopupMenu)
	a.bindSettingsMenu(key, button, entries)
}

func (a *lab) bindSettingsMenu(key string, button ui.Element, entries []menuItem) {
	s := a.settingsPage
	if s.paintingOutgoing || !s.open {
		return
	}
	anchor := button.Bounds()
	if button.Clicked() {
		a.openDropdown(key, anchor, entries)
		if a.menu.open && a.menu.id == key {
			a.menu.settings = true
			s.menuFocus = s.control(key)
		}
	}
	a.refreshDropdown(key, entries, anchor)
}

func measureSettingControl(c *ui.Context, row settingRow) float32 {
	switch {
	case row.toggle != nil:
		return 36
	case row.slider != nil:
		return settingSliderTrackWidth + settingSliderGap + settingLabelWidth(c, "100%", settingSliderFontSize)
	case row.stepped && len(row.options) >= 2:
		maxLabel := float32(0)
		for _, option := range row.options {
			maxLabel = max(maxLabel, settingLabelWidth(c, tr(option.name), settingSliderFontSize))
		}
		return settingSliderTrackWidth + settingSliderGap + maxLabel
	case len(row.options) != 0:
		width := float32(4)
		for _, option := range row.options {
			width += settingLabelWidth(c, tr(option.name), 12.5) + 24
		}
		return width
	default:
		width := float32(0)
		for _, button := range row.buttons {
			width += settingButtonWidth(c, button)
		}
		return width + 6*float32(max(0, len(row.buttons)-1))
	}
}

func settingLabelWidth(c *ui.Context, text string, size float32) float32 {
	w, _ := c.MeasureText(0, ui.Span{Text: text, Size: size})
	return float32(math.Ceil(float64(w)))
}

func (a *lab) settingControl(c *ui.Context, pal palette, row settingRow, width float32, dropdown bool) {
	switch {
	case row.toggle != nil:
		a.settingToggle(c, pal, row)
	case row.slider != nil:
		a.settingSlider(c, pal, row, width)
	case row.stepped && len(row.options) >= 2:
		a.settingSteppedSlider(c, pal, row, width)
	case dropdown:
		a.settingChoiceDropdown(c, pal, row, width)
	case len(row.options) != 0:
		settingSegments(c, pal, row, width, func(button ui.Element, index int) {
			button.Bind(a.settingsPage.focusControl(fmt.Sprintf("%s.option.%d", row.id, index), row.disabled)).
				HandleInput(a.handleApplicationOverlayKey)
		})
	case len(row.buttons) != 0:
		ui.Row(c).Width(width).Shrink(0).AlignItems(ui.Center).Gap(6).Children(func() {
			for i, button := range row.buttons {
				a.settingButton(c, pal, fmt.Sprintf("%s.button.%d", row.id, i), button)
			}
		})
	}
}

func settingSegments(c *ui.Context, pal palette, row settingRow, width float32, bind func(ui.Element, int)) {
	ui.Row(c).Size(width, 28).Shrink(0).Padding(2).Radius(8).Background(pal.text.Alpha(.06)).
		Children(func() {
			for i, choice := range row.options {
				name := row.optionLabel(choice.name)
				button := ui.ButtonBase(c).Key(choice.name).Label(name).Role(ui.RoleRadio).
					Checked(choice.active).Size(settingLabelWidth(c, name, 12.5)+24, 24).Radius(6)
				if bind != nil {
					bind(button, i)
				}
				ink := pal.text
				if choice.active {
					button.Background(pal.text)
					ink = pal.paper
				} else if button.Hovered() {
					button.Background(pal.text.Alpha(.08))
				}
				button.Children(func() { ui.Text(c, name).FontSize(12.5).TextColor(ink) }).OnClick(choice.choose)
			}
		})
}

func (a *lab) settingSteppedSlider(c *ui.Context, pal palette, row settingRow, width float32) {
	const radius = settingSliderThumbSize / 2
	trackWidth := max(float32(settingSliderThumbSize+1), width)
	travel := trackWidth - settingSliderThumbSize
	steps := len(row.options)
	active := 0
	for i, option := range row.options {
		if option.active {
			active = i
			break
		}
	}
	track := ui.Box(c).Key("stepped-slider").Size(trackWidth, 24).Shrink(0).Focusable().Role(ui.RoleSlider).Label(row.name).
		Range(0, float64(steps-1), float64(active)).Bind(a.settingsPage.focusControl(row.id, row.disabled))
	position := a.settingPosition(c, row.id, float64(travel)*float64(active)/float64(steps-1))
	track.HandleInput(func(ev ui.InputEvent) bool {
		switch ev.Kind {
		case ui.InputPointerDown, ui.InputPointerMove, ui.InputPointerUp:
			if ev.Button != 0 || ev.Canceled {
				return false
			}
			fraction := float64(min(travel, max(0, ev.X-radius))) / float64(travel)
			index := max(0, min(steps-1, int(math.Round(fraction*float64(steps-1)))))
			row.options[index].choose()
			return true
		case ui.InputKeyDown:
			if ev.Mods == 0 && (ev.Key == ui.KeyLeft || ev.Key == ui.KeyRight) {
				next := active + 1
				if ev.Key == ui.KeyLeft {
					next = active - 1
				}
				next = max(0, min(steps-1, next))
				row.options[next].choose()
				return true
			}
			return a.handleApplicationOverlayKey(ev)
		}
		return false
	}).Draw(func(out *ui.Painter, box ui.Rect) {
		y := box.Y + (box.H-4)/2
		center := radius + min(travel, max(0, position))
		out.Fill(ui.Rect{X: box.X, Y: y, W: box.W, H: 4}, pal.text.Alpha(.15), 2)
		if position > 0 {
			out.Fill(ui.Rect{X: box.X, Y: y, W: min(box.W, center), H: 4}, pal.text, 2)
		}
		for i := 0; i < steps; i++ {
			tx := box.X + radius + travel*float32(i)/float32(steps-1)
			tickColor := pal.text.Alpha(.28)
			if i <= active {
				tickColor = pal.text
			}
			out.Fill(ui.Rect{X: tx - 1, Y: box.Y + (box.H-8)/2, W: 2, H: 8}, tickColor, 1)
		}
		knob := ui.Rect{X: box.X + center - radius, Y: box.Y + box.H/2 - radius, W: settingSliderThumbSize, H: settingSliderThumbSize}
		out.Fill(knob, pal.paper, radius)
		out.Stroke(knob, pal.text.Alpha(.30), radius, 1)
	})
}

func (a *lab) settingPosition(c *ui.Context, id string, target float64) float32 {
	s := a.settingsPage
	if s.controlPositions == nil {
		s.controlPositions = make(map[string]*motion.Spring)
	}
	position := s.controlPositions[id]
	if s.paintingOutgoing && position != nil {
		return float32(position.Value)
	}
	if position == nil {
		position = new(motion.Spring)
		position.Snap(target)
		s.controlPositions[id] = position
	}
	if step(position, target, a.frameDelta(), motion.Control, false, a.reduceMotion(c)) {
		c.AnimationFrame()
	}
	return float32(position.Value)
}

func (a *lab) settingToggle(c *ui.Context, pal palette, row settingRow) {
	s := a.settingsPage
	target := 0.
	if row.on {
		target = 16
	}
	thumb := a.settingPosition(c, row.id, target)
	track := pal.text.Alpha(.18 + .82*thumb/16)
	ui.ButtonBase(c).Key("switch").Label(row.name).Role(ui.RoleSwitch).Checked(row.on).
		Size(36, 20).Radius(10).Background(track).Bind(s.focusControl(row.id, row.disabled)).HandleInput(a.handleApplicationOverlayKey).
		Draw(func(out *ui.Painter, box ui.Rect) {
			out.Fill(ui.Rect{X: box.X + 2 + thumb, Y: box.Y + 2, W: 16, H: 16}, pal.paper, 8)
		}).OnClick(row.toggle)
}

func (a *lab) settingSlider(c *ui.Context, pal palette, row settingRow, width float32) {
	const trackWidth = settingSliderTrackWidth
	const radius = settingSliderThumbSize / 2
	const travel = trackWidth - settingSliderThumbSize
	r := row.slider
	percent := fmt.Sprintf("%d%%", r.value)
	ui.Row(c).Size(width, 24).Shrink(0).AlignItems(ui.Center).Gap(settingSliderGap).Children(func() {
		track := ui.Box(c).Key("slider").Size(trackWidth, 24).Shrink(0).Focusable().Role(ui.RoleSlider).Label(row.name).
			Range(float64(r.minimum), float64(r.maximum), float64(r.value)).Bind(a.settingsPage.focusControl(row.id, row.disabled))
		position := a.settingPosition(c, row.id, float64(travel)*float64(r.value-r.minimum)/float64(r.maximum-r.minimum))
		track.HandleInput(func(ev ui.InputEvent) bool {
			switch ev.Kind {
			case ui.InputPointerDown, ui.InputPointerMove, ui.InputPointerUp:
				if ev.Button != 0 || ev.Canceled {
					return false
				}
				fraction := float64(min(travel, max(0, ev.X-radius))) / travel
				value := r.minimum + int(math.Round(fraction*float64(r.maximum-r.minimum)/float64(r.increment)))*r.increment
				r.change(value)
				return true
			case ui.InputKeyDown:
				if ev.Mods == 0 && (ev.Key == ui.KeyLeft || ev.Key == ui.KeyRight) {
					delta := r.keyStep
					if ev.Key == ui.KeyLeft {
						delta = -delta
					}
					r.change(max(r.minimum, min(r.maximum, r.value+delta)))
					return true
				}
				return a.handleApplicationOverlayKey(ev)
			}
			return false
		}).Draw(func(out *ui.Painter, box ui.Rect) {
			y := box.Y + (box.H-4)/2
			fraction := position / travel
			center := radius + position
			out.Fill(ui.Rect{X: box.X, Y: y, W: trackWidth, H: 4}, pal.text.Alpha(.15), 2)
			out.Fill(ui.Rect{X: box.X, Y: y, W: trackWidth * fraction, H: 4}, pal.text, 2)
			knob := ui.Rect{X: box.X + center - radius, Y: box.Y + box.H/2 - radius, W: settingSliderThumbSize, H: settingSliderThumbSize}
			out.Fill(knob, pal.paper, radius)
			out.Stroke(knob, pal.text.Alpha(.30), radius, 1)
		})
		ui.Text(c, percent).Width(width - trackWidth - settingSliderGap).Shrink(0).
			FontSize(settingSliderFontSize).TextAlign(ui.End).SingleLine().TextColor(pal.text)
	})
}

func settingButtonWidth(c *ui.Context, action settingAction) float32 {
	// Twelve pixels of padding and a one-pixel border on each side.
	return settingLabelWidth(c, action.name, 13) + 26
}

func (a *lab) settingButton(c *ui.Context, pal palette, key string, action settingAction) ui.Element {
	return a.settingActionButton(c, pal, key, action, 28, 12, 13).AlignSelf(ui.Start)
}

func (a *lab) settingActionButton(c *ui.Context, pal palette, key string, action settingAction, height, padding, fontSize float32, disabled ...bool) ui.Element {
	inactive := len(disabled) != 0 && disabled[0]
	width := settingLabelWidth(c, action.name, fontSize) + 2*(padding+1)
	b := ui.ButtonBase(c).Key(key).Label(action.name).Size(width, height).PaddingX(padding).Radius(8).
		Border(1, pal.text.Alpha(.15)).Disabled(inactive).
		Bind(a.settingsPage.focusControl(key, inactive)).HandleInput(a.handleApplicationOverlayKey)
	if inactive {
		b.Opacity(.40)
	} else if b.Hovered() {
		b.Background(pal.text.Alpha(.08))
	}
	color := pal.text
	if action.risk {
		color = ui.Hex("#B4473A")
		if pal.dark {
			color = ui.Hex("#E07A6B")
		}
	}
	return b.Children(func() { ui.Text(c, action.name).FontSize(fontSize).TextColor(color) }).OnClick(action.run)
}

func (a *lab) settingTextButton(c *ui.Context, pal palette, key, label string, run func()) ui.Element {
	b := ui.ButtonBase(c).Key(key).Label(label).Height(24).AlignSelf(ui.Start).Bind(a.settingsPage.focusControl(key)).HandleInput(a.handleApplicationOverlayKey)
	hover := b.Hovered()
	return b.Children(func() {
		text := ui.Text(c, label).FontSize(12).TextColor(pal.speaker)
		if hover {
			text.Underline()
		}
	}).OnClick(run)
}

func settingDropdownChevron(button ui.Element, ink ui.Color) {
	button.PaddingRight(26).Draw(func(p *ui.Painter, box ui.Rect) {
		drawSettingsChevron(p, box.X+box.W-15, box.Y+box.H/2, ui.KeyDown, ink)
	})
}
