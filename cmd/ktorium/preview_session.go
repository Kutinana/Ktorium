package main

import (
	"maps"
	"slices"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
	"ktorium/internal/locale"
	"ktorium/internal/project"
	"ktorium/motion"
)

const previewEditDelay = 250 * time.Millisecond

type previewSession struct {
	client   *coreClient
	started  bool
	observed bool
	base     coreRequest
	replay   *coreRequest
	lineID   int
	anchor   previewAnchor
	cursor   ktory.Position
	due      time.Time
	editing  bool

	// Cache the provisional request across paint-only frames; an option draft
	// can require parsing a temporary source snapshot.
	requestEditor   *ktory.Editor
	requestRevision uint64
	requestCursor   ktory.Position
	currentRequest  coreRequest

	locale, secondaryLocale  string
	conditionOverrides       map[string]bool
	unknownFalse             bool
	workspace                *project.Workspace
	savedLocales             [2]string
	translationPair          [2]string
	translating, recalculate bool
	choicePath               []int
	targetLineID             int
	targetChoiceIDs          []int
	extraSteps               int
	stepWasChoice            []bool
	timingReply              *coreReply
	holdSince                time.Time
}

type previewAnchor struct {
	cursor               ktory.Position
	line, depth, section int
}

func previewAnchorAt(e *ktory.Editor) previewAnchor {
	block, _ := e.CursorBlock()
	return previewAnchor{e.Cursor, block.LineIndex, block.Depth, block.Line.SectionStart}
}

func (s *previewSession) rememberTarget(e *ktory.Editor) {
	s.targetLineID = e.SourceLineID(s.base.TargetLine - 1)
	s.targetChoiceIDs = s.targetChoiceIDs[:0]
	for _, line := range s.base.ChoicePath {
		s.targetChoiceIDs = append(s.targetChoiceIDs, e.SourceLineID(line-1))
	}
}

func (s *previewSession) targetAtSpeaker(e *ktory.Editor) coreRequest {
	req := s.base
	req.Text = e.SourceText()
	if line := e.SourceLineIndex(s.targetLineID); line >= 0 {
		req.TargetLine = line + 1
	}
	req.ChoicePath = make([]int, 0, len(s.targetChoiceIDs))
	for _, id := range s.targetChoiceIDs {
		if line := e.SourceLineIndex(id); line >= 0 {
			req.ChoicePath = append(req.ChoicePath, line+1)
		}
	}
	return req
}

func (s *previewSession) requestAt(e *ktory.Editor) coreRequest {
	revision := e.ProjectionRevision()
	if s.requestEditor != e || s.requestRevision != revision || s.requestCursor != e.Cursor {
		s.currentRequest = coreRequestAt(e)
		s.requestEditor, s.requestRevision, s.requestCursor = e, revision, e.Cursor
	}
	return s.currentRequest
}

func (a *lab) syncPreview(c *ui.Context, visible bool) {
	s := &a.previewSession
	e := a.doc.Editor
	if !visible {
		if s.observed && (s.cursor != e.Cursor || !e.TextEquals(s.base.Text)) {
			a.setPreviewActive(false, c.Now())
		}
		return
	}
	next := s.requestAt(e)
	if !s.started {
		s.started = true
		s.client = startCoreClient(a.recovery.openPreviewCore, c.Services().Invalidate, a.recovery)
	}

	s.workspace = a.project.workspace
	anchor := previewAnchorAt(e)
	cursorMoved := e.Cursor != s.cursor
	s.cursor = e.Cursor
	block, _ := e.CursorBlock()
	atSpeaker := s.observed && s.translating && block.Kind == ktory.SpeakerDeclaration
	if atSpeaker {
		anchor = s.anchor
	}
	if !s.observed || next.Text != s.base.Text || anchor != s.anchor || cursorMoved {
		a.setPreviewActive(false, c.Now())
		if atSpeaker {
			next = s.targetAtSpeaker(e)
		}
		edited := s.observed && s.base.Text != next.Text
		targetChanged := !samePreviewTarget(s.base, next)
		moved := !atSpeaker && targetChanged && (!edited || e.Cursor.Block != s.anchor.cursor.Block)
		continued := s.replay != nil || s.extraSteps != 0 || len(s.choicePath) != 0
		s.base, s.anchor = next, anchor
		if !atSpeaker {
			s.rememberTarget(e)
		}
		s.replay = nil
		s.clearStepHistory()
		if stage := a.preview.stage; stage != nil {
			stage.closeBacklog()
		}
		switch {
		case !s.observed || moved:
			s.due = c.Now()
		case edited:
			s.due = c.Now().Add(previewEditDelay)
			if s.client != nil {
				s.client.invalidate()
				a.preview.waiting = true
				s.editing = true
			}
		case continued:
			s.due = c.Now()
		}
		s.observed = true
	}
	if s.recalculate {
		s.recalculate = false
		s.due = c.Now()
	}
	if !s.due.IsZero() {
		if wait := s.due.Sub(c.Now()); wait > 0 && s.client != nil {
			c.After(wait)
		} else {
			a.submitPreview()
		}
	}
	if s.client != nil {
		if reply, ok := s.client.poll(); ok {
			a.preview.apply(reply)
			if reply.OK {
				a.preview.speakers = e.KnownSpeakers()
				s.lineID = 0
				if line, _, ok := a.preview.currentSourceLine(); ok {
					s.lineID = e.SourceLineID(line - 1)
				}
			}
		}
	}
}

func (a *lab) setPreviewActive(active bool, now time.Time) {
	p := &a.preview
	if p.active == active {
		return
	}
	if !active {
		p.clearStageTransitions()
	}
	if s := p.stage; s != nil {
		s.advanceClock(now, p.active)
		s.audio.setFrozen(!active)
		// Freeze on the completed scenery and keep the pan clock in place.
		if !active {
			s.stopTyping()
			s.playCurrent = false
			s.pending, s.pulses = nil, nil
			s.shakeX, s.shakeY, s.flash = 0, 0, 0
		}
	}
	a.previewSession.resetTiming()
	p.active = active
	a.ui.Invalidate()
}

func (a *lab) playPreviewBeat(now time.Time) {
	if s := a.preview.stage; s != nil {
		s.closeBacklog()
	}
	if !a.preview.active {
		a.setPreviewActive(true, now)
		a.preview.playBackground = true
		if s := a.preview.stage; s != nil {
			s.playCurrent = true
		}
	}
}

func (a *lab) restartPreview(now time.Time) {
	p, s := &a.preview, &a.previewSession
	if !s.observed {
		return
	}
	e := a.doc.Editor
	req := coreRequest{Text: e.SourceText(), TargetLine: 1, ChoicePath: []int{}}
	for i, line := range e.Script.Lines {
		if line.SectionStart < 0 && line.Depth == 0 && (line.IsBeat() || line.Kind == ktory.Command || line.IsTransfer()) {
			req.TargetLine = i + 1
			break
		}
	}
	s.replay = &req
	s.clearStepHistory()
	s.lineID = 0
	s.recalculate = false
	if s.client != nil {
		s.client.resetDocument()
	}
	p.lastReply, p.stageReply, p.stageTarget = nil, nil, stageTarget{}
	p.rows, p.leaving, p.pending = nil, nil, nil
	p.current, p.ended, p.limitHit, p.readingStartKnown = -1, false, false, false
	p.manual = false
	p.scroll = motion.Viewport{}
	p.wheel.Reset()
	p.edge.Snap(0)
	p.errorBar.dismiss()
	p.clearStageTransitions()
	p.endingAt = time.Time{}
	if stage := p.stage; stage != nil {
		stage.resetPlayback()
	}
	a.setPreviewActive(true, now)
	a.submitPreview()
	a.ui.Invalidate()
}

func (a *lab) freezePreviewAtCursor(now time.Time) {
	a.setPreviewActive(false, now)
	if stage := a.preview.stage; stage != nil {
		stage.closeBacklog()
	}
	s := &a.previewSession
	if s.replay != nil || s.extraSteps != 0 || len(s.choicePath) != 0 || len(s.stepWasChoice) != 0 {
		s.replay = nil
		s.clearStepHistory()
		s.recalculate = true
	}
}

func (s *previewSession) clearStepHistory() {
	s.choicePath, s.extraSteps, s.stepWasChoice = nil, 0, nil
}

// restartPreviewFromAnchor clears stepped-forward replay history and restarts
// preview playback from the current anchor (used when branch conditions change
// or reset).
func (a *lab) restartPreviewFromAnchor(now time.Time) {
	s := &a.previewSession
	if !s.observed {
		return
	}
	s.clearStepHistory()
	a.previewAutoPlay = false
	a.setPreviewActive(false, now)
	a.preview.pending = nil
	a.preview.clearStageTransitions()
	if stage := a.preview.stage; stage != nil {
		stage.audio.stopSpeech()
		stage.finishEffects()
		stage.baseline = stageBaseline{}
		stage.stopTyping()
		stage.choice = nil
		stage.optionItem = nil
		stage.options = nil
		stage.optionsFade.Snap(0)
		stage.optionsOffset.Snap(0)
		stage.closeBacklog()
	}
	a.submitPreview()
}

func samePreviewTarget(a, b coreRequest) bool {
	return sameOptionalString(a.EntryBlock, b.EntryBlock) &&
		a.TargetLine == b.TargetLine && slices.Equal(a.ChoicePath, b.ChoicePath)
}

func (s *previewSession) resetTiming() {
	s.timingReply = nil
	s.holdSince = time.Time{}
}

func (a *lab) togglePreviewAutoPlay(now time.Time) {
	a.previewAutoPlay = !a.previewAutoPlay
	if a.previewAutoPlay {
		a.playPreviewBeat(now)
	}
	a.ui.Invalidate()
}

// Called after the stage has accepted the latest reply and updated its typing
// state. One request at a time: even a zero hold yields to the host reply.
func (a *lab) tickPreviewTiming(c *ui.Context) {
	p, s := &a.preview, &a.previewSession
	r := p.lastReply
	if !a.splitShown || !p.active || p.stage != nil && p.stage.backlogOpen || !p.canAdvance() || r == nil || r.Timing == nil || s.client == nil {
		s.resetTiming()
		return
	}
	if s.timingReply != r {
		s.resetTiming()
		s.timingReply = r
	}
	// A play-button click is handled after the stage rendered this frame.
	// Give the current beat its effects before issuing a zero-delay advance.
	if p.playBackground || p.stage != nil && (p.stage.playCurrent || p.stage.reply != r) {
		c.Invalidate()
		return
	}
	t := r.Timing
	if t.Kind == "line" && p.stage != nil && p.stage.typing {
		s.holdSince = time.Time{}
		return
	}
	now := c.Now()
	if s.holdSince.IsZero() {
		s.holdSince = now
	}
	stageUntil := time.Time{}
	if t.Kind == "directive" {
		stageUntil = p.stageUntil
	}
	var seconds float64
	switch {
	case t.AutoAdvance != nil:
		seconds = *t.AutoAdvance
	case t.Kind == "line" && a.previewAutoPlay:
		seconds = autoPlayLineHold(t, a.files.state.Settings.AutoPlayHold)
	case stageUntil.IsZero():
		return
	}
	wait := max(s.holdSince.Add(time.Duration(seconds*float64(time.Second))).Sub(now), stageUntil.Sub(now))
	if wait > 0 {
		c.After(wait)
	} else {
		a.applyPreviewAction(previewAction{advance: true, automatic: true}, now)
		c.Invalidate()
	}
}

func autoPlayLineHold(t *coreTiming, preference string) float64 {
	seconds := 2.
	switch preference {
	case "500":
		seconds = .5
	case "1000":
		seconds = 1.
	case "short":
		seconds = 1.5
	case "long":
		seconds = 3.
	case "4000":
		seconds = 4.
	}
	return max(seconds, t.MinimumHold)
}

func (a *lab) submitPreview() {
	s := &a.previewSession
	req := s.base
	if s.replay != nil {
		req = *s.replay
	}
	// The next view reconciles stale targets after a source edit.
	if req.Text != s.requestAt(a.doc.Editor).Text {
		return
	}
	s.due = time.Time{}
	s.resetTiming()
	req.Locale = nil
	if s.locale != "" {
		req.Locale = new(s.locale)
	}
	req.SecondaryLocale = nil
	if s.secondaryLocale != "" {
		req.SecondaryLocale = new(s.secondaryLocale)
	}
	if s.extraSteps == 0 {
		s.choicePath, s.stepWasChoice = nil, nil
		if a.preview.request.ExtraSteps > 0 || len(a.preview.request.ChoicePath) > 0 {
			a.preview.pending = nil
			if stage := a.preview.stage; stage != nil {
				stage.choice = nil
				stage.optionItem = nil
				stage.options = nil
				stage.backlog = stageBacklog{}
				if stage.backlogOpen {
					stage.backlogScrollToBottom = true
				}
			}
		}
	} else if len(s.stepWasChoice) > s.extraSteps {
		s.stepWasChoice = s.stepWasChoice[:s.extraSteps]
	}
	req.ExtraSteps = s.extraSteps
	if len(s.conditionOverrides) > 0 {
		req.Variables = maps.Clone(s.conditionOverrides)
	} else {
		req.Variables = nil
	}
	if s.unknownFalse {
		req.UnknownConditionMode = new(false)
	} else {
		req.UnknownConditionMode = nil
	}
	if len(s.choicePath) != 0 {
		req.ChoicePath = append(slices.Clone(req.ChoicePath), s.choicePath...)
	}
	if s.client == nil {
		return
	}
	req = a.withCoreProject(req)
	if s.client.submit(req) {
		a.preview.follow(req)
	} else if s.editing || !sameCoreRequest(a.preview.request, req) {
		// Returning to the request already on screen can cancel an intermediate
		// request. Restore the pane's title and controls without sending again.
		a.preview.follow(req)
		a.preview.waiting = false
	}
	s.editing = false
}

func (a *lab) resetPreviewContinuation(now time.Time) {
	a.setPreviewActive(false, now)
	s := &a.previewSession
	s.replay = nil
	s.choicePath, s.extraSteps = nil, 0
	s.lineID = 0
	if stage := a.preview.stage; stage != nil {
		stage.audio.stopSpeech()
	}
	if e := a.doc.Editor; e != nil {
		block, _ := e.CursorBlock()
		if s.translating && block.Kind == ktory.SpeakerDeclaration {
			s.base = s.targetAtSpeaker(e)
		} else {
			s.base = s.requestAt(e)
			s.anchor = previewAnchorAt(e)
			s.rememberTarget(e)
		}
	}
}

func (a *lab) applyPreviewAction(action previewAction, now time.Time) {
	if a.handleStageControl(action.stageControl) {
		return
	}
	if action.advance || action.choiceLine > 0 {
		a.setPreviewActive(true, now)
	} else if action.activate {
		a.playPreviewBeat(now)
	}
	s := &a.previewSession
	if !s.observed {
		return
	}
	switch {
	case action.menu != noPreviewMenu:
		if action.menu == previewConditionsMenu {
			a.previewConditionsMenu()
		} else {
			a.previewLocaleMenu(action.menu)
		}
		return
	case action.toggleCondition != "":
		defaultValue := !s.unknownFalse
		current := defaultValue
		if value, ok := s.conditionOverrides[action.toggleCondition]; ok {
			current = value
		}
		next := !current
		if next == defaultValue {
			delete(s.conditionOverrides, action.toggleCondition)
			if len(s.conditionOverrides) == 0 {
				s.conditionOverrides = nil
			}
		} else {
			if s.conditionOverrides == nil {
				s.conditionOverrides = make(map[string]bool)
			}
			s.conditionOverrides[action.toggleCondition] = next
		}
		a.resetPreviewContinuation(now)
		a.submitPreview()
		return
	case action.setUnknownDefault:
		wantFalse := !action.unknownDefault
		if s.unknownFalse == wantFalse {
			return
		}
		s.unknownFalse = wantFalse
		a.resetPreviewContinuation(now)
		a.submitPreview()
		return
	case action.resetConditions:
		if len(s.conditionOverrides) == 0 && !s.unknownFalse {
			return
		}
		s.conditionOverrides = nil
		s.unknownFalse = false
		a.resetPreviewContinuation(now)
		a.submitPreview()
		return
	case action.locale != "" || action.followScript:
		if locale.Equal(action.locale, s.locale) {
			return
		}
		if action.locale != "" && locale.Equal(action.locale, s.secondaryLocale) {
			s.secondaryLocale = s.locale
		}
		s.locale = action.locale
		a.submitPreview()
		return
	case action.changeSecondary:
		if locale.Equal(action.secondaryLocale, s.secondaryLocale) || action.secondaryLocale != "" && locale.Equal(action.secondaryLocale, s.locale) {
			return
		}
		s.secondaryLocale = action.secondaryLocale
		a.submitPreview()
		return
	case action.choiceLine > 0:
		if s.client == nil {
			return
		}
		s.choicePath = append(s.choicePath, action.choiceLine)
		s.stepWasChoice = append(s.stepWasChoice, true)
		s.extraSteps++
	case action.advance:
		if s.client == nil {
			return
		}
		s.stepWasChoice = append(s.stepWasChoice, false)
		s.extraSteps++
	case action.stepBack:
		if s.client == nil || s.extraSteps == 0 {
			return
		}
		s.extraSteps--
		wasChoice := false
		if n := len(s.stepWasChoice); n > 0 {
			wasChoice = s.stepWasChoice[n-1]
			s.stepWasChoice = s.stepWasChoice[:n-1]
		}
		if wasChoice && len(s.choicePath) > 0 {
			s.choicePath = s.choicePath[:len(s.choicePath)-1]
		}
		a.previewAutoPlay = false
		a.setPreviewActive(false, now)
		if stage := a.preview.stage; stage != nil {
			stage.closeBacklog()
		}
	default:
		return
	}
	if a.preview.stage != nil {
		a.preview.stage.readNext = action.advance
	}
	a.preview.clearStageTransitions()
	if stage := a.preview.stage; stage != nil {
		stage.audio.stopSpeech()
		if !action.automatic {
			stage.finishEffects()
		}
	}
	if s.due.IsZero() || !now.Before(s.due) {
		a.submitPreview()
	}
}

func (a *lab) setTranslationPreview(active bool, from, to string, _ time.Time) {
	s := &a.previewSession
	pair := [2]string{from, to}
	if s.translating == active && (!active || s.translationPair == pair) {
		return
	}
	switch {
	case !active:
		s.locale, s.secondaryLocale = s.savedLocales[0], s.savedLocales[1]
	default:
		if !s.translating {
			s.savedLocales = [2]string{s.locale, s.secondaryLocale}
		}
		s.locale, s.secondaryLocale = to, from
		if to == "" || to == from {
			s.locale, s.secondaryLocale = from, ""
		}
	}
	s.translating, s.translationPair, s.recalculate = active, pair, true
}

func (a *lab) resetPreview() {
	a.closeStage()
	s := &a.previewSession
	if s.client != nil {
		s.client.resetDocument()
	}
	if s.requestEditor != a.doc.Editor && (s.workspace == nil || s.workspace != a.project.workspace) {
		s.locale, s.secondaryLocale = "", ""
		s.savedLocales, s.translationPair = [2]string{}, [2]string{}
		s.translating = false
		s.conditionOverrides = nil
		s.unknownFalse = false
	}
	s.resetTiming()
	s.observed, s.editing, s.recalculate = false, false, false
	s.requestEditor, s.currentRequest = nil, coreRequest{}
	s.base, s.replay, s.anchor, s.due = coreRequest{}, nil, previewAnchor{}, time.Time{}
	s.lineID, s.targetLineID = 0, 0
	s.targetChoiceIDs = nil
	s.clearStepHistory()
	a.preview = previewPane{}
}

func (a *lab) closePreview() {
	a.closeStage()
	if client := a.diagnostics.client; client != nil {
		client.close()
		a.diagnostics.client = nil
	}
	if client := a.previewSession.client; client != nil {
		client.close()
		a.previewSession.client = nil
	}
}
