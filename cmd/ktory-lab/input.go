package main

import (
	"runtime"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/go-text/typesetting/segmenter"
	ktory "ktory-lab"
)

func (a *lab) observeInput(ev ui.InputEvent) {
	if ev.Kind == ui.InputText || ev.Kind == ui.InputCompose {
		a.textEventTime = ev.Time
	}
}

func (a *lab) observeDeletionConfirmation(ev ui.InputEvent) {
	switch ev.Kind {
	case ui.InputPointerDown:
		a.doc.Editor.CancelDeletionConfirmation()
		navigation := a.pendingOption() && (a.chromeButtonRect(1).Contains(ev.X, ev.Y) ||
			a.menu.open && a.menu.chrome == 1 && a.menu.box.Contains(ev.X, ev.Y))
		if !navigation && a.client.marked == nil && (ev.X >= a.editorWidth || ev.Y < a.paper.viewportTop ||
			ev.Y >= a.paper.viewportTop+a.paper.viewportHeight) {
			a.doc.Editor.FinishWritingInput()
		}
	case ui.InputKeyDown:
		if ev.Mods == 0 && (ev.Key == ui.KeyBackspace || ev.Key == ui.KeyDelete || ev.Key == ui.KeyEscape) {
			// The editor handles confirmation and consumes Escape itself.
			return
		}
		a.doc.Editor.CancelDeletionConfirmation()
	case ui.InputKeyUp:
		switch ev.Key {
		case ui.KeyBackspace:
			a.doc.Editor.ReleaseKey(ktory.Backspace)
		case ui.KeyDelete:
			a.doc.Editor.ReleaseKey(ktory.Delete)
		}
	case ui.InputCommand:
		a.doc.Editor.CancelDeletionConfirmation()
	}
}

func (a *lab) windowShortcuts(c *ui.Context, mods ui.Modifiers) {
	available := func() bool {
		return a.client.marked == nil && !a.search.marked && a.files.confirm == nil && !a.files.selecting
	}
	bind := func(mods ui.Modifiers, key ui.Key, action func()) {
		c.OnWindowShortcut(mods, key, func() {
			if available() {
				if key != ui.KeyComma {
					a.menu.open = false
				}
				action()
			}
		})
	}
	bind(mods, ui.KeyN, a.requestNew)
	bind(mods, ui.KeyO, a.requestOpen)
	bind(mods, ui.KeyS, a.saveFile)
	bind(mods|ui.Shift, ui.KeyS, a.saveAs)
	bind(mods, ui.KeyF, a.openSearch)
	bind(mods, ui.Key1, func() { a.setMode(ktory.Writing) })
	bind(mods, ui.Key2, func() { a.setMode(ktory.Performance) })
	bind(mods, ui.Key3, func() { a.setMode(ktory.TranslationMode) })
	bind(mods, ui.Key4, func() { a.setMode(ktory.ScriptMode) })
	bind(mods, ui.KeyBracketRight, func() { a.indent(ktory.Indent) })
	bind(mods, ui.KeyBracketLeft, func() { a.indent(ktory.Outdent) })
	bind(mods, ui.KeyBackslash, a.togglePreview)
	toggleStage := func() { a.setStageMode(!a.stageMode) }
	bind(mods|ui.Shift, ui.KeyBackslash, toggleStage)
	if mods == ui.Super && a.window != nil {
		bind(ui.Ctrl|ui.Shift, ui.KeyBackslash, toggleStage)
	}
	bind(mods, ui.KeyJ, func() { a.jumpToPreview(a.now) })
	bind(mods, ui.KeyT, a.toggleTypewriter)
	bind(mods|ui.Shift, ui.KeyF, func() { a.focus = !a.focus })
	c.OnWindowShortcut(mods|ui.Shift, ui.KeyL, func() {
		if available() {
			a.toggleChoice(true)
		}
	})
	c.OnWindowShortcut(mods|ui.Shift, ui.KeyR, func() {
		if available() {
			a.toggleChoice(false)
		}
	})
	bind(mods, ui.KeyEqual, func() { a.setZoom(a.zoomPercent + 10) })
	bind(mods|ui.Shift, ui.KeyEqual, func() { a.setZoom(a.zoomPercent + 10) })
	bind(mods, ui.KeyMinus, func() { a.setZoom(a.zoomPercent - 10) })
	bind(mods, ui.Key0, func() { a.setZoom(100) })
	bind(mods, ui.KeyComma, func() { a.toggleChromeMenu(3) })
	if mods == ui.Super {
		bind(mods, ui.KeyQ, mygo.App.Quit)
		bind(mods, ui.KeyW, func() {
			if a.window != nil {
				a.window.Close()
			}
		})
	}
}

func (a *lab) overlayKey(ev ui.InputEvent) bool {
	if ev.Kind != ui.InputKeyDown {
		return false
	}
	if a.files.confirm != nil {
		switch ev.Key {
		case ui.KeyEnter:
			a.answerFileConfirmation(fileProceed)
		case ui.KeyEscape:
			a.answerFileConfirmation(fileCancel)
		}
		return true
	}
	return false
}

func (a *lab) previewInput(ev ui.InputEvent) bool {
	if a.overlayKey(ev) || a.menuShortcut(ev) || a.searchKey(ev) {
		return true
	}
	if ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyEscape && ev.Mods == 0 {
		a.paperRef.Focus()
		return true
	}
	action, handled := a.preview.input(ev)
	if action.copyError {
		a.ui.WriteClipboard(a.preview.errorBar.fullMessage())
	} else if action != (previewAction{}) {
		a.applyPreviewAction(action, ev.Time)
	}
	return handled
}

func (a *lab) dividerInput(ev ui.InputEvent) bool {
	switch ev.Kind {
	case ui.InputPointerDown:
		if ev.Button == 0 {
			a.dividerGrab, a.dividerDragging = ev.X-dividerInset, true
			return true
		}
	case ui.InputPointerMove:
		if a.dividerDragging {
			width := a.windowWidth
			editorWidth := a.editorWidth + ev.X - dividerInset - a.dividerGrab
			editorWidth = min(width-previewMinimum-dividerWidth, max(editorMinimum, editorWidth))
			a.previewFraction = (width - editorWidth - dividerWidth) / width
			return true
		}
	case ui.InputPointerUp:
		dragging := a.dividerDragging
		a.dividerDragging = false
		return dragging
	}
	return false
}

func (a *lab) input(ev ui.InputEvent) bool {
	if a.overlayKey(ev) || a.menuShortcut(ev) || a.searchKey(ev) {
		return true
	}
	e := a.doc.Editor
	switch ev.Kind {
	case ui.InputScroll:
		a.paper.inputScroll(ev)
		return true
	case ui.InputPointerDown:
		if ev.Button != 0 {
			return false
		}
		a.paper.stopViewportSlide()
		if ev.Clicks < 2 {
			a.paper.firstClick = ktory.Position{}
		}
		if a.paper.previewMarkerHit(ev.X, ev.Y) {
			a.jumpToPreview(ev.Time)
			return true
		}
		if a.client.marked != nil {
			return true
		}
		if a.followTransfer(ev) || a.previewFocused {
			return true
		}
		if candidate, ok := a.paper.candidateAt(ev.X, ev.Y); ok {
			a.paper.verticalSet = false
			if a.paper.popup.flow {
				e.AcceptFlowCandidate(candidate)
			} else {
				e.AcceptCandidate(candidate)
			}
			a.paper.userAction(ev.Time, true)
			return true
		}
		if hit := a.paper.pointerTargetAt(ev.X, ev.Y); hit.acknowledge && e.Mode == ktory.TranslationMode {
			_, target := e.TranslationLanguages()
			e.NotNeeded(hit.row.id, target)
			return true
		}
		if pos, ok := a.paper.hit(ev.X, ev.Y); ok {
			if pos.Field == multilineHintField {
				a.setMode(ktory.Performance)
				a.goToSourceLine(a.paper.byID[pos.Block].lineIndex)
				return true
			}
			a.paper.verticalSet = false
			a.dragging = true
			if ev.Clicks >= 2 && a.paper.firstClick.Block != 0 {
				pos = a.paper.firstClick
			}
			e.SetCursor(pos, ev.Mods&ui.Shift != 0)
			if a.paper.firstClick.Block == 0 {
				a.paper.firstClick = e.Cursor
			}
			if ev.Clicks >= 2 {
				a.selectClick(ev.Clicks)
			}
			a.paper.pointerAction(ev.Time)
			a.paper.revealPairTab()
		} else {
			e.FinishWritingInput()
		}
		return true
	case ui.InputPointerMove:
		if !a.dragging {
			return false
		}
		a.paper.dragging = true
		if pos, ok := a.paper.hit(ev.X, ev.Y); ok {
			e.SetCursor(pos, true)
			a.paper.pointerAction(ev.Time)
		}
		return true
	case ui.InputPointerUp:
		if ev.Canceled {
			a.paper.firstClick = ktory.Position{}
		}
		a.dragging, a.paper.dragging = false, false
		return ev.Button == 0
	case ui.InputCommand:
		if a.client.marked != nil {
			return true
		}
		return a.command(ev.Text, ev.Time)
	case ui.InputSelect:
		if a.client.marked == nil {
			value, _ := a.client.cellText()
			runes := []rune(value)
			start := max(0, min(ev.Start, len(runes)))
			end := max(start, min(ev.End, len(runes)))
			a.client.SetTextSelection(ui.TextInputRange{
				Start: ui.UTF16Len(string(runes[:start])), End: ui.UTF16Len(string(runes[:end])),
			})
		}
		return true
	case ui.InputKeyDown:
		return a.key(ev)
	}
	return false
}

func (a *lab) indent(key ktory.Key) {
	if a.doc.Editor.Handle(ktory.KeyInput{Key: key, At: a.now}) {
		a.paper.verticalSet = false
		a.paper.userAction(a.now, true)
	}
}

func (a *lab) toggleChoice(loop bool) {
	editor := a.doc.Editor
	toggle := editor.ToggleRepeatOption
	if loop {
		toggle = editor.ToggleChoiceLoop
	}
	if toggle() {
		a.paper.verticalSet = false
		a.paper.userAction(a.now, true)
	}
}

func (a *lab) command(command string, now time.Time) bool {
	e := a.doc.Editor
	typing := false
	switch command {
	case "copy":
		if text := e.Copy(); text != "" {
			a.ui.WriteClipboard(text)
		}
		return true
	case "cut":
		if text := e.Cut(); text != "" {
			a.ui.WriteClipboard(text)
		}
		typing = true
	case "paste", "pasteAndMatchStyle":
		if text := a.ui.ReadClipboard(); text != "" {
			e.Paste(text)
			typing = true
		}
	case "undo":
		e.Undo()
	case "redo":
		e.Redo()
	case "selectAll":
		e.SelectAll()
	case "delete":
		e.Handle(ktory.KeyInput{Key: ktory.Delete, At: now})
		typing = true
	default:
		return false
	}
	a.paper.userAction(now, typing)
	a.paper.verticalSet = false
	return true
}

func (a *lab) key(ev ui.InputEvent) bool {
	e := a.doc.Editor
	if a.client.marked != nil {
		switch ev.Key {
		case ui.KeyEnter, ui.KeyTab, ui.KeyBackspace, ui.KeyDelete, ui.KeyEscape,
			ui.KeyLeft, ui.KeyRight, ui.KeyUp, ui.KeyDown, ui.KeyHome, ui.KeyEnd:
			return true
		}
		return false
	}
	mods := ev.Mods
	if runtime.GOOS == "darwin" && mods&ui.Super != 0 {
		mods = (mods &^ ui.Super) | ui.Ctrl
	}
	switch mods {
	case ui.Ctrl | ui.Shift:
		switch ev.Key {
		case ui.KeyZ:
			return a.command("redo", ev.Time)
		}
	case ui.Ctrl:
		switch ev.Key {
		case ui.KeyZ:
			return a.command("undo", ev.Time)
		case ui.KeyY:
			return a.command("redo", ev.Time)
		case ui.KeyC:
			return a.command("copy", ev.Time)
		case ui.KeyX:
			return a.command("cut", ev.Time)
		case ui.KeyV:
			return a.command("paste", ev.Time)
		case ui.KeyA:
			return a.command("selectAll", ev.Time)
		}
	}
	input := ktory.KeyInput{
		Shift: mods&ui.Shift != 0, Ctrl: mods&ui.Ctrl != 0,
		Alt: mods&ui.Alt != 0, Repeat: ev.Repeat, At: ev.Time,
	}
	if mods & ^(ui.Shift|ui.Ctrl|ui.Alt) != 0 {
		return false
	}
	switch ev.Key {
	case ui.KeyF2:
		if mods != 0 {
			return false
		}
		input.Key = ktory.Rename
	case ui.KeyF8:
		if e.Mode == ktory.TranslationMode && (mods == 0 || mods == ui.Shift) {
			a.moveUntranslated(mods == ui.Shift)
			return true
		}
		return false
	case ui.KeyEnter:
		input.Key = ktory.Enter
	case ui.KeyTab:
		input.Key = ktory.Tab
	case ui.KeyBackspace:
		input.Key = ktory.Backspace
	case ui.KeyDelete:
		input.Key = ktory.Delete
	case ui.KeyLeft:
		input.Key = ktory.Left
	case ui.KeyRight:
		input.Key = ktory.Right
	case ui.KeyUp:
		input.Key = ktory.Up
	case ui.KeyDown:
		input.Key = ktory.Down
	case ui.KeyHome:
		input.Key = ktory.Home
	case ui.KeyEnd:
		input.Key = ktory.End
	case ui.KeyEscape:
		input.Key = ktory.Escape
	default:
		return false
	}
	if input.Key == ktory.Up || input.Key == ktory.Down {
		direction := 1
		if input.Key == ktory.Up {
			direction = -1
		}
		if rows, _ := e.FlowCandidates(); len(rows) == 0 && e.Candidate < 0 &&
			!(input.Alt && input.Key == ktory.Down && e.Cursor.Field == ktory.SpeakerField) {
			if pos, ok := a.paper.vertical(e.Cursor, direction); ok {
				input.Vertical = &pos
			}
		}
	} else {
		a.paper.verticalSet = false
	}
	before := e.Text
	pairJumps, _ := e.PairActions()
	handled := e.Handle(input)
	if handled {
		a.paper.userAction(ev.Time, before != e.Text || input.Key == ktory.Enter)
		switch input.Key {
		case ktory.Left, ktory.Right, ktory.Up, ktory.Down, ktory.Home, ktory.End:
			a.paper.revealPairTab()
		case ktory.Tab:
			if jumps, _ := e.PairActions(); jumps != pairJumps {
				a.paper.affinityPos, a.paper.affinity = e.Cursor, ui.TextUpstream
			}
		}
	}
	return handled
}

func (a *lab) selectClick(clicks int) {
	e := a.doc.Editor
	cell, ok := a.currentCell()
	if !ok || !cell.Editable {
		return
	}
	start, end := 0, cell.End-cell.Start
	if clicks == 2 && (cell.Field != ktory.SpeakerField || e.SpeakerTyping) {
		offset := min(e.Cursor.Offset, len(cell.Text))
		var split segmenter.Segmenter
		if split.InitWithString(cell.Text) != nil {
			return
		}
		start, end = offset, offset
		words := split.WordIterator()
		for words.Next() {
			word := words.Word()
			if word.OffsetInBytes <= offset && offset <= word.OffsetInBytes+word.LengthInBytes {
				start, end = word.OffsetInBytes, word.OffsetInBytes+word.LengthInBytes
				break
			}
		}
		if start == end && offset < len(cell.Text) {
			_, size := utf8.DecodeRuneInString(cell.Text[offset:])
			end += size
		}
	}
	lo, hi := e.Cursor, e.Cursor
	lo.Offset, hi.Offset = start, end
	e.SetCursor(lo, false)
	e.SetCursor(hi, true)
}
