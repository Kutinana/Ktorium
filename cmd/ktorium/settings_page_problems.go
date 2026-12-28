package main

import (
	"fmt"
	"slices"
	"strconv"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
)

type problemFilter uint8

const (
	allProblems problemFilter = iota
	errorProblems
	reminderProblems
)

func (s *problemState) filtered() []scriptProblem {
	switch s.filter {
	case errorProblems:
		end := 0
		for end < len(s.visible) && s.visible[end].level == problemError {
			end++
		}
		return s.visible[:end]
	case reminderProblems:
		start := 0
		for start < len(s.visible) && s.visible[start].level == problemError {
			start++
		}
		return s.visible[start:]
	default:
		return s.visible
	}
}

func (a *lab) openProblems() {
	a.problems.selected = 0
	a.openSettingsPage("problems", "")
	a.focusProblemSelection()
}

func (a *lab) problemFilters(c *ui.Context, pal palette, left, top, width float32) float32 {
	s := a.settingsPage
	errors, warnings, hints := a.problems.counts()
	labels := []string{
		messages().ProblemFilterAll(strconv.Itoa(errors + warnings + hints)),
		messages().ProblemFilterErrors(strconv.Itoa(errors)),
		messages().ProblemFilterReminders(strconv.Itoa(warnings + hints)),
	}
	ui.Row(c).Absolute().Left(left).Top(top).Width(width).Height(28).Padding(2).Radius(8).
		Background(pal.text.Alpha(.06)).Children(func() {
		for i, label := range labels {
			filter := problemFilter(i)
			active := a.problems.filter == filter
			key := problemFilterKey(filter)
			button := ui.ButtonBase(c).Key(key).Label(label).Role(ui.RoleRadio).Checked(active).
				Width((width - 4) / 3).Height(24).Shrink(0).Radius(6).
				Bind(s.focusControl(key)).HandleInput(a.handleApplicationOverlayKey)
			ink := pal.text
			if active {
				button.Background(pal.text)
				ink = pal.paper
			} else if button.Hovered() {
				button.Background(pal.text.Alpha(.08))
			}
			button.Children(func() { ui.Text(c, label).FontSize(12).TextColor(ink).SingleLine() }).
				OnClick(func() { a.setProblemFilter(filter) })
		}
	})
	return 36
}

func problemFilterKey(filter problemFilter) string { return fmt.Sprintf("problem-filter-%d", filter) }
func problemRowKey(index int) string               { return fmt.Sprintf("problem-row-%d", index) }

func (a *lab) setProblemFilter(filter problemFilter) {
	a.problems.filter, a.problems.selected = filter, 0
	a.problems.lastJump = scriptProblem{}
	a.settingsPage.scroll.reset()
	a.ui.Invalidate()
}

func (a *lab) focusProblemSelection() {
	s := a.settingsPage
	hits := a.problems.filtered()
	if len(hits) == 0 {
		s.pendingFocus = s.control(problemFilterKey(a.problems.filter))
		return
	}
	a.problems.selected = min(a.problems.selected, len(hits)-1)
	s.pendingFocus = s.control(problemRowKey(a.problems.selected))
}

func (a *lab) problemPageKey(ev ui.InputEvent) bool {
	s := a.settingsPage
	state := &a.problems
	hits := state.filtered()
	filterKey := problemFilterKey(state.filter)
	focusedList, focusedFilter := s.focusIndex < 0, false
	if s.focusIndex >= 0 && s.focusIndex < len(s.focusOrder) {
		ref := s.focusOrder[s.focusIndex].ref
		focusedList = ref == s.control(problemRowKey(state.selected))
		for filter := allProblems; filter <= reminderProblems; filter++ {
			focusedFilter = focusedFilter || ref == s.control(problemFilterKey(filter))
		}
	}
	switch ev.Key {
	case ui.KeyUp, ui.KeyDown:
		if len(hits) != 0 {
			delta := 1
			if ev.Key == ui.KeyUp {
				delta = -1
			}
			state.selected = (state.selected + delta + len(hits)) % len(hits)
			a.focusProblemSelection()
		}
	case ui.KeyLeft, ui.KeyRight:
		if !focusedFilter {
			return false
		}
		delta := 1
		if ev.Key == ui.KeyLeft {
			delta = -1
		}
		a.setProblemFilter(problemFilter((int(state.filter) + delta + 3) % 3))
		s.pendingFocus = s.control(problemFilterKey(state.filter))
	case ui.KeyTab:
		if !focusedList {
			return false
		}
		s.pendingFocus = s.control(filterKey)
	case ui.KeyEnter:
		if !focusedList || len(hits) == 0 {
			return false
		}
		a.jumpToProblem(hits[min(state.selected, len(hits)-1)])
	default:
		return false
	}
	return true
}

func (a *lab) problemSettings(c *ui.Context, pal palette, width float32, content *settingsContent) {
	s := a.settingsPage
	state := &a.problems
	disconnected := !a.problemCoreAvailable()
	for _, caption := range []struct {
		show bool
		text string
	}{
		{disconnected, messages().ProblemCoreOffline()},
		{!disconnected && !a.diagnostics.complete, messages().ProblemCoreIncomplete()},
		{a.projectContext().root() == "", messages().ProblemSaveFirst()},
	} {
		if caption.show {
			text := newPreviewText(caption.text, interfaceFont(11, 16, 400), width-16, 0, 0)
			content.add("", text.box.H+6, func() {
				settingsFormText(c, caption.text, text, width-16, pal.speaker).MarginLeft(8)
			})
		}
	}
	hits := state.filtered()
	if len(hits) == 0 {
		label := messages().ProblemNone()
		switch {
		case disconnected:
			label = messages().ProblemNoneOffline()
		case state.filter == errorProblems:
			label = messages().ProblemNoErrors()
		case state.filter == reminderProblems:
			label = messages().ProblemNoReminders()
		}
		content.add("problems-empty", 62, func() {
			ui.Box(c).Size(width, 62).Center().Children(func() {
				ui.Text(c, label).FontSize(13).TextColor(pal.speaker)
			})
		})
		return
	}
	if !s.paintingOutgoing && state.selected >= len(hits) {
		state.selected = len(hits) - 1
	}
	for i, p := range hits {
		key := problemRowKey(i)
		location := a.problemLocation(p)
		textWidth := width - 16 - 14 - 10
		var action settingAction
		if p.speaker != "" {
			action = settingAction{name: messages().ProblemDeclare(), run: func() { a.declareProblemSpeaker(p.speaker) }}
		} else if p.legacyChinese {
			action = settingAction{name: tr("languageMigrate"), run: a.openChineseMigration}
		}
		actionWidth := float32(0)
		if action.run != nil {
			actionWidth = settingLabelWidth(c, action.name, 12) + 18
			textWidth -= actionWidth + 16
		}
		reason := newPreviewText(p.reason, interfaceFont(13, 17, 400), textWidth, 0, 0)
		detail := newPreviewText(location, interfaceFont(11, 15, 400), textWidth, 0, 0)
		var explanation previewText
		if p.detail != "" {
			explanation = newPreviewText(p.detail, interfaceFont(11, 15, 400), textWidth, 0, 0)
		}
		height := max(44, reason.box.H+explanation.box.H+detail.box.H+10)
		content.add(key, height, func() {
			rowFrame := ui.Row(c).Size(width, height).AlignItems(ui.Center).Radius(6)
			selected := state.selected == i
			if selected {
				rowFrame.Background(pal.text.Alpha(.10))
			} else if rowFrame.Hovered() {
				rowFrame.Background(pal.text.Alpha(.06))
			}
			rowFrame.Children(func() {
				rowWidth := width
				if actionWidth > 0 {
					rowWidth -= actionWidth + 16
				}
				row := ui.ButtonBase(c).Key(key).Label(p.reason).Size(rowWidth, height).PaddingX(8).Radius(6).
					Row().AlignItems(ui.Center).Gap(10).AccessSelected(selected).
					Bind(s.focusControl(key)).HandleInput(a.handleApplicationOverlayKey).
					OnClick(func() { a.jumpToProblem(p) })
				row.Children(func() {
					ui.Box(c).Size(14, 14).Shrink(0).Draw(func(out *ui.Painter, box ui.Rect) {
						drawProblemIcon(out, box, pal, p.level)
					})
					ui.Column(c).Width(textWidth).Shrink(0).Children(func() {
						settingsFormText(c, p.reason, reason, textWidth, pal.text)
						if p.detail != "" {
							settingsFormText(c, p.detail, explanation, textWidth, pal.speaker)
						}
						settingsFormText(c, location, detail, textWidth, pal.speaker)
					})
				})
				if actionWidth > 0 {
					button := a.settingActionButton(c, pal, key+"-action", action, 24, 8, 12)
					button.Shrink(0).MarginLeft(8)
				}
			})
		})
	}
}

func drawProblemIcon(out *ui.Painter, box ui.Rect, pal palette, level problemLevel) {
	const stroke = float32(1.5)
	x, y := box.X, box.Y
	ink := pal.speaker
	inside := ink
	circle := ui.Rect{X: x + 1, Y: y + 1, W: 12, H: 12}
	switch level {
	case problemError:
		ink, inside = errorInk(pal.dark), popupFill(pal)
		out.Fill(circle, ink, 6)
	case problemWarning:
		ink = ui.Hex("#B77A1C")
		if pal.dark {
			ink = ui.Hex("#E2A643")
		}
		inside = ink
		out.StrokePolyline([][2]float32{{x + 7, y + 1}, {x + 13, y + 12}, {x + 1, y + 12}, {x + 7, y + 1}}, stroke, ink)
	case problemHint:
		out.Stroke(circle, ink, 6, stroke)
	}
	from, to, dot := float32(4), float32(7.5), float32(9)
	if level == problemHint {
		from, to, dot = 6.5, 10, 4
	}
	out.StrokePolyline([][2]float32{{x + 7, y + from}, {x + 7, y + to}}, stroke, inside)
	out.Fill(ui.Rect{X: x + 6.25, Y: y + dot, W: stroke, H: stroke}, inside, .75)
}

func (a *lab) problemLocation(p scriptProblem) string {
	label := messages().ProblemLine(strconv.Itoa(p.line + 1))
	section, known := a.diagnostics.sectionAt(p.line)
	if !known {
		if lines := a.doc.Editor.Script.Lines; p.line >= 0 && p.line < len(lines) {
			section = lines[p.line].Section
		}
	}
	if section != "" {
		label += " · " + section
	}
	return label
}

func (a *lab) declareProblemSpeaker(name string) {
	s := a.settingsPage
	s.problemReturn, s.problemScroll = true, s.scroll
	a.navigateSettings(settingsTarget{category: "speakers", item: speakerUseKey(name)}, 1, "")
	s.pendingFocus = s.control("script-speaker-declare-" + name)
}

func (a *lab) cycleProblem(delta int) {
	s := &a.problems
	hits := s.filtered()
	if len(hits) == 0 {
		return
	}
	i := slices.Index(hits, s.lastJump)
	if i < 0 && delta < 0 {
		i = 0
	}
	a.jumpToProblem(hits[(i+delta+len(hits))%len(hits)])
}

func (a *lab) jumpToProblem(p scriptProblem) {
	e := a.doc.Editor
	line := e.SourceLineIndex(p.lineID)
	if line < 0 || a.client.marked != nil {
		return
	}
	a.problems.lastJump = p
	hits := a.problems.filtered()
	index := slices.Index(hits, p)
	if index >= 0 {
		a.problems.selected = index
	}
	if a.settingsPage.open {
		a.closeSettingsPage()
	}
	if a.search.open {
		a.closeSearch()
	}
	before := a.viewMode()
	if a.structure.active && p.structure {
		a.focusStructureLine(line, true)
	} else {
		if a.structure.active {
			a.leaveStructureView(false)
		}
		a.revealScriptLine(line)
		a.markPaperLine(p.lineID)
	}
	var label string
	var actions []fileNoticeAction
	if len(hits) > 0 {
		label = messages().ProblemProgress(strconv.Itoa(max(0, index)+1), strconv.Itoa(len(hits)))
		actions = []fileNoticeAction{{messages().ProblemNext(), func() { a.cycleProblem(1) }}}
	}
	if before != a.viewMode() {
		switched := messages().ProblemSwitched(problemModeName(a.viewMode()))
		if label != "" {
			label = switched + " · " + label
		} else {
			label = switched
		}
		actions = append(actions, fileNoticeAction{messages().ProblemSwitchBack(problemModeName(before)), func() {
			a.setMode(before)
		}})
	}
	if label != "" {
		a.showFileToastFor(label, actionToastHold)
		a.files.toast.Actions = actions
	}
}

func (a *lab) canOpenProjectScript(path string) bool {
	return path != "" && a.project.workspace != nil && a.project.workspace.Contains(path)
}

func (a *lab) canJumpDiagnosticLocation(path string, line int) bool {
	if line <= 0 {
		return false
	}
	if path == "" || sameFilePath(path, a.doc.Path) || path == a.fileName() {
		return true
	}
	return a.canOpenProjectScript(path)
}

func (a *lab) jumpToLineNumber(line int) {
	idx := line - 1
	if idx < 0 || idx >= len(a.doc.Editor.Script.Lines) {
		return
	}
	a.jumpToProblem(scriptProblem{line: idx, lineID: a.doc.Editor.SourceLineID(idx)})
}

func (a *lab) jumpToDiagnosticLocation(path string, line int) {
	if line <= 0 {
		return
	}
	if path != "" && !sameFilePath(path, a.doc.Path) && path != a.fileName() {
		if a.project.workspace == nil {
			return
		}
		script, err := a.project.workspace.Script(path)
		if err != nil {
			return
		}
		if !sameFilePath(script.Path, a.doc.Path) {
			a.requestProjectProblem(script.Path, line)
			return
		}
	}
	a.jumpToLineNumber(line)
}

func (a *lab) markPaperLine(id int) {
	a.paper.problemLine = id
	a.paper.problemAlpha.Snap(1)
	a.paper.problemUntil = a.now.Add(problemRevealDuration)
}

func problemModeName(mode ktory.Mode) string {
	switch mode {
	case ktory.Performance:
		return messages().ViewPerformance()
	case ktory.ScriptMode:
		return messages().ViewScript()
	case ktory.TranslationMode:
		return messages().CommandViewTranslation()
	case structureMode:
		return messages().CommandViewStructure()
	default:
		return messages().ViewWriting()
	}
}

func (a *lab) problemCoreAvailable() bool {
	return a.diagnostics.available
}
