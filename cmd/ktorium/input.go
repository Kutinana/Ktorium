package main

import (
	"runtime"
	"time"
	"unicode/utf8"

	"github.com/egoist/mygo/ui"
	"github.com/go-text/typesetting/segmenter"
	ktory "ktorium"
	"ktorium/internal/preview"
	"ktorium/internal/stagingux"
)

func (a *lab) observeInput(ev ui.InputEvent) {
	if ev.Kind == ui.InputText || ev.Kind == ui.InputCompose {
		a.textEventTime = ev.Time
		a.paper.popup.manageSelected = false
	}
}

func (a *lab) observeDeletionConfirmation(ev ui.InputEvent) {
	if a.applicationOverlayOpen() {
		return
	}
	switch ev.Kind {
	case ui.InputPointerDown:
		a.doc.Editor.CancelDeletionConfirmation()
		preserveWriting := a.chromeButtonRect(chromeSettings).Contains(ev.X, ev.Y) ||
			a.chromeButtonRect(chromeHelp).Contains(ev.X, ev.Y) ||
			a.pendingOption() && (a.chromeButtonRect(chromeEdit).Contains(ev.X, ev.Y) ||
				a.menu.open && a.menu.chrome == chromeEdit && a.menu.box.Contains(ev.X, ev.Y))
		left := a.projectSidebarWidth()
		if !preserveWriting && a.client.marked == nil && (ev.X < left || ev.X >= left+a.editorWidth || ev.Y < a.paper.viewportTop ||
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

func (a *lab) windowShortcuts(c *ui.Context, primary ui.Modifiers) {
	// Native text input must see a chord before some platforms translate
	// Option+key into text. Focused inputs dispatch through the same registry.
	if a.applicationOverlayOpen() || a.paperRef.Focused(c) ||
		a.search.input.Focused(c) || a.search.replaceInput.Focused(c) || a.project.search.input.Focused(c) || a.previewRef.Focused(c) {
		return
	}
	for _, cmd := range shortcutCommands {
		for _, chord := range a.commandBindings(cmd) {
			mods := chord.Mods
			if mods&ui.Ctrl != 0 {
				mods = (mods &^ ui.Ctrl) | primary
			} else if runtime.GOOS == "darwin" && primary == ui.Ctrl {
				// The headless fallback needs only the different modifier.
				continue
			}
			c.OnWindowShortcut(mods, chord.Key, func() {
				a.invokeShortcut(cmd.ID, c.ShortcutRepeated())
			})
		}
	}
	if primary == ui.Super {
		for _, key := range []ui.Key{ui.KeyQ, ui.KeyW} {
			c.OnWindowShortcut(primary, key, func() {
				a.applicationShortcut(ui.InputEvent{Kind: ui.InputKeyDown, Key: key, Mods: primary})
			})
		}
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
	if a.search.review.open {
		if ev.Key == ui.KeyEscape && ev.Mods == 0 {
			a.cancelReplaceReview()
		}
		return true
	}
	if a.handleApplicationOverlayKey(ev) || a.menuKey(ev) {
		return true
	}
	if ev.Key == ui.KeyEscape && ev.Mods == 0 && a.preview.stage != nil && a.preview.stage.backlogOpen {
		a.preview.stage.closeBacklog()
		a.ui.Invalidate()
		return true
	}
	return false
}

func (a *lab) previewInput(ev ui.InputEvent) bool {
	if a.overlayKey(ev) || a.applicationShortcut(ev) || a.searchKey(ev) {
		return true
	}
	if ev.Kind == ui.InputKeyDown && ev.Key == ui.KeyEscape && ev.Mods == 0 {
		a.freezePreviewAtCursor(ev.Time)
		if a.files.state.Settings.FollowPreview {
			a.paper.manual = time.Time{}
			a.paper.wheel.Reset()
			a.paper.userAction(ev.Time, false)
		}
		a.paperRef.Focus()
		return true
	}
	action, handled := a.preview.input(ev)
	switch {
	case action.copyError:
		a.ui.WriteClipboard(a.preview.errorBar.fullMessage())
	case action.jumpError:
		issue := a.preview.errorBar.issue
		path := ""
		if issue.Code == preview.ExternalSection {
			path = issue.Params.Path
		}
		a.jumpToDiagnosticLocation(path, issue.Line)
	case action.retryError:
		if a.previewSession.client != nil {
			a.previewSession.client.resetDocument()
		}
		a.submitPreview()
	case action != (previewAction{}):
		a.applyPreviewAction(action, ev.Time)
	}
	return handled
}

func (a *lab) input(ev ui.InputEvent) bool {
	defer a.recovery.recoverPanic("editor input")
	if a.overlayKey(ev) || a.searchKey(ev) {
		return true
	}
	e := a.doc.Editor
	switch ev.Kind {
	case ui.InputScroll:
		if a.stagingPointer(ev) {
			return true
		}
		a.paper.inputScroll(ev)
		return true
	case ui.InputPointerDown:
		if ev.Button != 0 {
			return false
		}
		if a.stagingPointer(ev) {
			return true
		}
		a.closeStaging(false)
		a.freezePreviewAtCursor(ev.Time)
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
			if candidate == manageSpeakersCandidate {
				a.manageSpeakersFromPaper()
				return true
			} else if a.paper.popup.flow {
				e.AcceptFlowCandidate(candidate)
			} else {
				e.AcceptCandidate(candidate)
			}
			a.paper.userAction(ev.Time, true)
			return true
		}
		a.paper.popup.manageSelected = false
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
			if e.Mode == ktory.Performance {
				a.stagingMoved(false, ev.Time)
			}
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
	if (e.Mode == ktory.Performance || a.staging.Phase != stagingux.Closed) && a.stagingKey(ev.Key, mods, ev.Time) {
		a.paper.verticalSet = false
		a.paper.userAction(ev.Time, false)
		return true
	}
	contextual := mods == 0 && ev.Key == ui.KeyF2 ||
		ev.Key == ui.KeyF8 && e.Mode == ktory.TranslationMode && (mods == 0 || mods == ui.Shift) ||
		ev.Key == ui.KeyDown && mods == ui.Alt && e.Cursor.Field == ktory.SpeakerField
	beatKey := (e.Mode == ktory.Writing || e.Mode == ktory.Performance) &&
		(ev.Key == ui.KeyEnter && mods&(ui.Ctrl|ui.Alt) != 0 || ev.Key == ui.KeyTab && mods&ui.Ctrl != 0)
	if !beatKey && !contextual && a.applicationShortcut(ev) {
		return true
	}
	if a.speakerManagementKey(ev) {
		return true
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
	beforeRev := e.TextRevision()
	beforeLen := e.TextLen()
	pairJumps, _ := e.PairActions()
	handled := e.Handle(input)
	if handled {
		if e.Mode == ktory.Performance {
			switch input.Key {
			case ktory.Left, ktory.Right, ktory.Up, ktory.Down, ktory.Home, ktory.End:
				a.stagingMoved(false, ev.Time)
			case ktory.Backspace, ktory.Delete:
				a.stagingCommittedText("", e.TextLen()-beforeLen, ev.Time)
			default:
				if a.staging.Phase != stagingux.Closed {
					a.closeStaging(false)
				}
			}
		}
		a.paper.userAction(ev.Time, beforeRev != e.TextRevision() || input.Key == ktory.Enter)
		switch input.Key {
		case ktory.Left, ktory.Right, ktory.Up, ktory.Down, ktory.Home, ktory.End:
			a.paper.revealPairTab()
		case ktory.Tab:
			if jumps, _ := e.PairActions(); jumps != pairJumps {
				a.paper.affinityPos, a.paper.affinity = e.Cursor, ui.TextUpstream
			}
		}
	}
	return handled || contextual && a.applicationShortcut(ev)
}

func (a *lab) manageSpeakersFromPaper() {
	a.paper.popup.manageSelected = false
	a.doc.Editor.Handle(ktory.KeyInput{Key: ktory.Escape, At: a.now})
	a.rememberPaletteCommand("script.speakers")
	a.openSettingsPage("speakers", "")
}

func (a *lab) speakerManagementKey(ev ui.InputEvent) bool {
	p, e := &a.paper.popup, a.doc.Editor
	if !p.open || p.manage.layout == nil || e.Candidate < 0 || ev.Mods != 0 {
		p.manageSelected = false
		return false
	}
	switch ev.Key {
	case ui.KeyDown, ui.KeyUp:
		if p.manageSelected {
			p.manageSelected = false
			if ev.Key == ui.KeyDown {
				e.Candidate = 0
			} else {
				e.Candidate = len(e.Candidates) - 1
			}
			return true
		}
		if ev.Key == ui.KeyDown && e.Candidate == len(e.Candidates)-1 || ev.Key == ui.KeyUp && e.Candidate == 0 {
			p.manageSelected = true
			return true
		}
	case ui.KeyEnter, ui.KeyTab:
		if p.manageSelected {
			a.manageSpeakersFromPaper()
			return true
		}
	default:
		p.manageSelected = false
	}
	return false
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
