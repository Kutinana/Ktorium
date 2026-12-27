package main

import (
	"math"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
	"ktorium/internal/project"
	"ktorium/internal/storyfont"
	"ktorium/motion"
)

type paperRow struct {
	paperRowLayout
	order, index                          int
	widthRevision                         uint64
	y                                     float32
	exiting, animating                    bool
	shake                                 float32
	flowSlide                             motion.Spring
	flowSlidePending                      bool
	heightSpring, opacity, dim, highlight motion.Spring
	slide                                 motion.Spring
	// A row can retain the decorative layer after its editable geometry
	// switches to raw source. Hit testing immediately uses the new layer.
	old               *paperRowLayout
	swap, widthSpring motion.Spring
	oldName           *paperText
	nameSwap          motion.Spring
	untranslated      motion.Spring
	loopStyle         motion.Spring
	repeatStyle       motion.Spring
	lastLoopCaption   paperText
}

func (r *paperRow) shiftX() float32 { return float32(r.slide.Value) + r.shake }

type paperChoice struct {
	top, bottom *paperRow
}

type paperLayoutKey struct {
	editor                              *ktory.Editor
	textRevision                        uint64
	project                             *project.Symbols
	projectRevision                     uint64
	mode                                ktory.Mode
	block, count                        int
	cell                                ktory.Field
	typing, dark                        bool
	draftLoop, draftRepeat              bool
	width, left, zoom                   float32
	from, to                            string
	fontPreference, lineSpacing, locale string
	customFont                          storyfont.Face
	searchVersion                       int
	draftLine, draftDepth, draftSection int
	draftIndent, errorLine              int
	draftFlow                           ktory.FlowKind
	flow, flowError                     string
}

type paper struct {
	projectLinks                               map[int]project.Location
	projectRevision                            uint64
	problemLine                                int
	problemUntil                               time.Time
	problemAlpha                               motion.Spring
	layouts                                    map[textSpec]cachedText
	previousLayouts                            map[textSpec]cachedText
	chipLayouts                                map[chipLayoutSpec]cachedChipLayout
	previousChipLayouts                        map[chipLayoutSpec]cachedChipLayout
	font                                       ui.Font
	customFont                                 storyfont.Face
	palette                                    palette
	rows                                       []*paperRow
	byID                                       map[int]*paperRow
	layoutEditor                               *ktory.Editor
	layoutRevision                             uint64
	layoutSelection                            bool
	choices                                    []paperChoice
	sectionRules                               map[int]*sectionRule
	previewMarker                              paperPreviewMarker
	errorLine                                  int
	invalidSections                            map[int]struct{}
	lineNumberWidth                            float32
	flowEditor                                 *ktory.Editor
	flowRejected                               uint64
	flowFeedback                               motion.Spring
	flowFeedbackRow                            int
	flowShakeRow                               *paperRow
	layoutKey                                  paperLayoutKey
	layoutPatch                                ktory.TextPatch
	writingBeat                                ktory.Line
	writingBeatTail                            string
	writingLayouts                             map[textSpec]cachedText
	writingChipLayouts                         map[chipLayoutSpec]cachedChipLayout
	zoom                                       float32
	settings                                   programSettings
	search                                     *searchState
	projectSymbols                             *project.Symbols
	projectPath                                string
	speakersFirst, speakersLast                *paperRow
	ready                                      bool
	left, width, viewportWidth, viewportHeight float32
	viewportTop, previousTop                   float32
	splitResizing, splitWidthChanged           bool
	widthLayout                                paperWidthLayout
	topMoving                                  bool
	limit                                      float64
	rowMotion                                  paperRowMotion
	rowLayoutVersion                           uint64
	rowPositionsChanged, rowsSliding           bool
	selectionGeometry                          paperSelectionGeometry
	sectionGeometry                            paperSectionGeometry
	choiceGeometry                             paperChoiceGeometry
	lastFrame                                  time.Time
	reduced, focused, focusMode, typewriter    bool
	focusFollowsPreview                        bool
	lastPreviewOwner                           int
	lastPreviewPending                         bool

	viewport               motion.Viewport
	wheel                  motion.Wheel
	edge                   motion.Spring
	manual, wheelUntil     time.Time
	manualResume           bool
	reveal                 bool
	pointerPlaced          bool
	pin                    bool
	pinY                   float32
	lastCaretY             float32
	lastCursor, lastAnchor ktory.Position

	dragging                   bool
	firstClick                 ktory.Position
	verticalX                  float32
	verticalSet                bool
	affinityPos                ktory.Position
	affinity                   ui.TextAffinity
	lastAction, enteredSpeaker time.Time
	lastTyping                 time.Time
	placeholder                motion.Spring
	placeholderText            paperText

	caretX, caretY, caretH motion.Spring
	caretVisible           bool
	caretAlpha             float32
	selection              []rectangleMotion
	selectionOpacity       motion.Spring
	popup                  popupState
	pointerRows            []*paperRow
	slidingPointerRows     []*paperRow
	transferHovers         map[int]motion.Spring
	pairCues               paperPairCues
	blockDeletion          paperBlockDeletion
	composed               *paperText
	composition            paperPreedit
	composeBase            int
	composeRow             *paperRow
	composeFrom            *ui.TextLayout
	composeField           ktory.Field
	tagText                cachedTagText
}

func step(s *motion.Spring, target float64, dt, period time.Duration, opacity, instant bool) bool {
	if instant {
		s.Snap(target)
		return false
	}
	s.Target = target
	return s.Step(dt, period, opacity)
}

func stepVisibility(s *motion.Spring, shown bool, dt time.Duration, instant bool) bool {
	if shown {
		return step(s, 1, dt, motion.Press, true, instant)
	}
	return step(s, 0, dt, motion.Control, true, instant)
}

func (p *paper) userAction(at time.Time, typing bool) {
	p.lastAction = at
	p.reveal = true
	p.pin = false
	// An editor action after pointer placement can reveal again once the
	// manual scroll grace period has elapsed.
	p.manualResume = p.manualResume || typing || p.pointerPlaced
	p.pointerPlaced = false
	p.firstClick = ktory.Position{}
	if typing {
		p.lastTyping = at
		p.pairCues.tabReady = at.Add(pairTabIdle)
	}
}

func (p *paper) stopViewportSlide() {
	p.viewport.Snap(p.viewport.Value)
	p.wheel.Reset()
	p.pin = false
}

func (p *paper) pointerAction(at time.Time) {
	p.lastAction = at
	p.reveal = false
	p.pointerPlaced = true
}

func (p *paper) inputScroll(ev ui.InputEvent) {
	if ev.DY == 0 {
		return
	}
	if p.widthLayout.pending {
		p.widthLayout.scroll = append(p.widthLayout.scroll, ev)
		return
	}
	p.pin = false
	p.pointerPlaced = false
	p.manual, p.manualResume = ev.Time, false
	p.viewport.Snap(p.viewport.Value)
	delta := float64(ev.DY)
	if ev.Precise || p.reduced {
		p.wheel.Reset()
		p.applyScroll(delta, false)
		p.wheelUntil = ev.Time.Add(60 * time.Millisecond)
		return
	}
	p.wheel.Add(delta)
}

func (p *paper) applyScroll(delta float64, wheel bool) {
	if edge := p.edge.Value; edge*delta < 0 {
		pulled := motion.Pull(edge, delta, motion.Band(float64(p.viewportHeight)), wheel)
		p.edge.Snap(pulled)
		delta -= pulled - edge
	}
	want := p.viewport.Value + delta
	value := min(max(0, want), p.limit)
	p.viewport.Snap(value)
	if !p.reduced && want != value {
		p.edge.Snap(motion.Pull(p.edge.Value, want-value, motion.Band(float64(p.viewportHeight)), wheel))
	}
}

func (p *paper) scrollY() float32 {
	return float32(p.viewport.Value + p.edge.Value)
}

func (p *paper) makeLayoutKey(e *ktory.Editor, dark bool) paperLayoutKey {
	from, to := e.TranslationLanguages()
	key := paperLayoutKey{editor: e, textRevision: e.TextRevision(), project: p.projectSymbols, projectRevision: p.projectRevision, mode: e.Mode, block: e.Cursor.Block, count: len(e.Blocks), cell: e.Cursor.Field,
		typing: e.SpeakerTyping, dark: dark, width: p.width, left: p.left, zoom: p.zoom,
		from: from, to: to, searchVersion: p.search.version(), errorLine: p.errorLine,
		locale: currentInterfaceLanguage(), fontPreference: p.settings.PaperFont, lineSpacing: p.settings.LineSpacing, customFont: p.customFont}
	if e.Mode == ktory.ScriptMode {
		key.block, key.cell = 0, 0
		key.fontPreference, key.lineSpacing, key.customFont = "", "", storyfont.Face{}
	}
	if block, ok := e.CursorBlock(); ok && block.Draft {
		key.draftLine, key.draftDepth, key.draftSection = block.LineIndex, block.Depth, block.Line.SectionStart
		key.draftIndent = block.Line.Indent
		key.draftFlow = block.Flow
		key.draftRepeat = block.RepeatOption
		if block.Kind == ktory.Option {
			_, key.draftLoop, _ = e.ChoiceToggles()
		}
	}
	if e.Cursor.Field == ktory.FlowNameField || e.SpeakerTyping || key.draftFlow != 0 && e.Cursor.Field == ktory.OptionField {
		if block, ok := e.CursorBlock(); ok {
			if cell, ok := block.Cell(e.Cursor.Field); ok {
				key.flow = cell.Text
			}
		}
		key.flowError = e.FlowError()
	}
	return key
}

func (p *paper) render(c *ui.Context, width, height float32, e *ktory.Editor, focus, typewriter, focused bool, preedit paperPreedit, preview paperPreviewTarget) {
	now := c.Now()
	dt := animationDelta(now, p.lastFrame)
	lastFrame := p.lastFrame
	if p.lastFrame.IsZero() {
		dt = 0
		p.lastAction = now
	}
	p.lastFrame = now
	p.reduced = reduceMotion(c, p.settings.ReduceMotion)
	focusChanged := p.focused != focused
	p.focused = focused
	resized := p.viewportWidth != width || p.viewportHeight != height
	p.viewportWidth, p.viewportHeight = width, height
	p.width = manuscriptWidthFor(width, e.Mode, p.settings.PaperWidth)
	p.left = manuscriptLeft(width, p.width)
	key := p.makeLayoutKey(e, c.Theme().Dark)
	modeChanged := p.ready && key.mode != p.layoutKey.mode
	zoomChanged := p.ready && key.zoom != p.layoutKey.zoom
	cursorChanged := e.Cursor != p.lastCursor
	// A view can give the same beat's caret a different field or offset.
	editorChanged := key.editor != p.layoutKey.editor || key.textRevision != p.layoutKey.textRevision ||
		cursorChanged && (!modeChanged || e.Cursor.Block != p.lastCursor.Block)
	if modeChanged || zoomChanged {
		p.pointerPlaced = false
		p.firstClick = ktory.Position{}
		if r, ok := p.caret(p.lastCursor); ok {
			p.pin, p.pinY = true, p.previousTop+r.Y+r.H/2
			p.wheel.Reset()
			p.edge.Snap(0)
		}
	}
	layoutChanged, resizeAnchor, anchorY := p.layoutWidth(c, e, key, preedit, preview)
	if layoutChanged {
		dt = min(dt, time.Second/60)
	}
	if p.lastAction.After(lastFrame) || p.manual.After(lastFrame) || focus != p.focusMode || typewriter != p.typewriter {
		dt = min(dt, time.Second/60)
	}
	p.focusMode, p.typewriter = focus, typewriter
	previewRow := p.byID[preview.Block]
	current := p.byID[e.Cursor.Block]
	focusRow := p.focusRow(current, previewRow, preview.pendingChoice, editorChanged)
	groupStart, groupEnd := 0, 0
	if focus && p.focusFollowsPreview && preview.pendingChoice {
		groupStart, groupEnd = e.ChoiceGroupRange(previewRow.lineIndex)
	}
	moving, structural := p.placeRows(current, focusRow, groupStart, groupEnd, focus, typewriter, dt)
	shakeMoving, shakeChanged := p.updateFlowShake(e, dt)
	moving = shakeMoving || moving
	geometryChanged := layoutChanged || p.rowMotion.geometryChanged || shakeChanged
	p.updateChoiceGeometry()
	moving = p.updateSectionRules(e, dt) || moving
	moving = p.updatePreviewMarker(previewRow, preview.Field, dt, resizeAnchor != nil) || moving
	p.compose(e.Cursor, preedit)
	geom, lineMid, haveCaret := p.documentGeometry(e.Cursor)
	if p.composed != nil {
		geom, lineMid, haveCaret = p.preeditDocument(p.composition.Caret)
		// Preedit can wrap past the last committed line. Extend the
		// scrollable area for the overlay without moving other rows.
		tail := float32(8)
		if typewriter {
			tail = height / 2
		}
		bottom := p.composeRow.y + p.composed.y + p.composed.height + tail
		p.limit = max(p.limit, float64(bottom-height))
	}
	caretY := geom.Y + geom.H/2
	if resizeAnchor != nil {
		p.viewport.Snap(min(p.limit, max(0, float64(resizeAnchor.y-anchorY)-p.edge.Value)))
	}
	for _, ev := range p.widthLayout.scroll {
		p.inputScroll(ev)
	}
	p.widthLayout.scroll = p.widthLayout.scroll[:0]
	if target := p.widthLayout.reveal; target.Block != 0 {
		if box, middle, ok := p.documentGeometry(target); ok {
			p.slideTo(box, middle, false)
		}
		p.widthLayout.reveal = ktory.Position{}
	}
	if cursorChanged || e.Anchor != p.lastAnchor || focused && focusChanged {
		p.lastAction = now
	}
	if p.reduced {
		p.edge.Snap(0)
		if p.wheel.Active() {
			p.applyScroll(p.wheel.Finish(), false)
		}
	}
	if p.wheel.Active() {
		p.applyScroll(p.wheel.Step(dt), true)
		moving = moving || p.wheel.Active()
	}
	if p.edge.Value != 0 && !p.wheel.Active() {
		switch {
		case now.Before(p.wheelUntil):
			c.After(p.wheelUntil.Sub(now))
		default:
			moving = step(&p.edge, 0, dt, motion.EdgeReturn, false, false) || moving
		}
	}

	following := p.followPreview(preview, resized || p.rowPositionsChanged)
	if !following && resizeAnchor == nil && haveCaret && p.pin {
		p.viewport.Snap(min(p.limit, max(0, float64(p.viewportTop+caretY-p.pinY))))
		p.pin = structural || p.topMoving
	} else if !following && resizeAnchor == nil && haveCaret && !p.pointerPlaced && !p.dragging && (cursorChanged || p.reveal || lineMid != p.lastCaretY || !p.ready) {
		allowed := p.manual.IsZero() || p.manualResume && !now.Before(p.manual.Add(motion.ManualGrace))
		if allowed || !typewriter && p.reveal {
			p.reveal = false
			p.slideTo(geom, lineMid, typewriter)
		} else if p.manualResume && now.Before(p.manual.Add(motion.ManualGrace)) {
			p.reveal = true
			c.After(p.manual.Add(motion.ManualGrace).Sub(now))
		}
	}
	if p.reduced && p.viewport.Active() {
		p.viewport.Step(motion.ViewportLimit)
	}
	moving = p.viewport.Step(dt) || moving
	if p.viewport.Value > p.limit || p.viewport.Value < 0 {
		p.viewport.Snap(min(p.limit, max(0, p.viewport.Value)))
	}
	p.lastCaretY = lineMid
	moving = p.updateCaret(geom, dt, haveCaret && focused && geom.W != 0, resizeAnchor != nil) || moving
	moving = p.updatePlaceholder(c, e, now, dt) || moving
	moving = p.updateSelection(e, dt, geometryChanged) || moving
	moving = p.updatePopup(e, dt) || moving
	moving = p.updatePairCues(c, e, dt, geometryChanged) || moving
	moving = p.updateBlockDeletion(e, dt, geometryChanged) || moving
	p.lastCursor, p.lastAnchor = e.Cursor, e.Anchor
	p.previousTop = p.viewportTop
	p.ready = true
	if moving {
		c.AnimationFrame()
	}
}

func (p *paper) updateLayout(e *ktory.Editor, key paperLayoutKey) {
	p.widthLayout.pending = false
	if !p.reuseWritingLayout(e, key) && !p.reconcileWritingBeat(e, key) {
		p.palette = colors(key.dark)
		p.font = scriptFont(e.Script.Language)
		p.reconcile(e, p.ready && key.mode != p.layoutKey.mode)
	}
	p.layoutKey = key
	p.layoutEditor, p.layoutRevision = e, e.ProjectionRevision()
	p.layoutSelection = e.Anchor != e.Cursor
	p.writingBeat = ktory.Line{}
	p.writingBeatTail = ""
	if (key.mode == ktory.Writing || key.mode == ktory.Performance) && key.cell == ktory.BodyField {
		if block, ok := e.CursorBlock(); ok && !block.Draft && block.Line.IsBeat() {
			p.writingBeat = block.Line
			p.writingBeatTail = e.LineSlice(block.LineIndex, block.Line.BodyEnd, block.Line.End)
		}
	}
}

const revealMargin = 8

func (p *paper) slideTo(geom ui.Rect, lineMid float32, center bool) {
	height := p.viewportHeight
	target := p.viewport.Value
	topMargin := float64(revealMargin)
	if p.search != nil && p.search.open {
		topMargin += float64(min(searchFadeHeight, height/4))
	}
	if center {
		target = float64(lineMid - height/2)
	} else if y := float64(geom.Y); y < target+topMargin {
		target = y - topMargin
	} else if y := float64(geom.Y + geom.H); y > target+float64(height)-revealMargin {
		target = y - float64(height) + revealMargin
	}
	target = min(p.limit, max(0, target))
	if p.reduced || !p.ready {
		p.viewport.Snap(target)
	} else {
		p.viewport.Retarget(target)
	}
}

func (p *paper) rotateLayoutCache() {
	// Keep the last pass's full working set available. A size limit smaller
	// than a long manuscript evicts its unchanged rows before the scan can
	// reuse them. Only layouts used by this pass advance to the next one.
	clear(p.previousLayouts)
	p.layouts, p.previousLayouts = p.previousLayouts, p.layouts
	clear(p.previousChipLayouts)
	p.chipLayouts, p.previousChipLayouts = p.previousChipLayouts, p.chipLayouts
}

func (p *paper) reconcile(e *ktory.Editor, modeChanged bool) {
	p.layoutPatch = ktory.TextPatch{Base: e.SourceText()}
	p.rotateLayoutCache()

	fresh := make(map[int]*paperRow, len(e.Blocks))
	owners := make(map[int]int, len(e.Blocks))
	sections := make(map[string]int)
	for _, block := range e.Blocks {
		if !block.Rule && !block.Draft {
			owners[block.LineIndex] = block.ID
		}
		if block.Kind == ktory.Section && block.Line.Section != "" {
			sections[project.SectionKey(block.Line.Section)] = block.ID
		}
	}
	sectionIndent := make(map[int]int)
	if e.Mode == ktory.Performance {
		for i, line := range e.Script.Lines {
			if line.SectionStart < 0 || line.SectionStart == i || line.Kind == ktory.Blank {
				continue
			}
			if indent, ok := sectionIndent[line.SectionStart]; !ok || line.Indent < indent {
				sectionIndent[line.SectionStart] = line.Indent
			}
		}
	}
	blocks := e.PaperBlocks()
	if e.Mode == ktory.ScriptMode {
		p.measureLineNumbers(len(blocks))
	}
	list := make([]*paperRow, 0, len(blocks))
	layouts := make([]paperRowLayout, len(blocks))
	beatOwners := make(map[int]float32)
	_, target := e.TranslationLanguages()
	projection := paperWidthProjection{blocks: blocks, owners: owners, sectionIndent: sectionIndent}
	if e.Mode == ktory.Performance || e.Mode == ktory.TranslationMode {
		p.widthLayout.projection = projection
	} else {
		p.widthLayout.projection = paperWidthProjection{}
	}
	p.widthLayout.projectionDirty = false
	for i, block := range blocks {
		layouts[i] = p.projectedRow(e, projection, i)
		if e.Mode != ktory.ScriptMode && (block.Kind == ktory.Jump || block.Kind == ktory.Call) {
			name := lineSlice(e, block.Line.BodyStart, block.Line.BodyEnd)
			if destination := sections[project.SectionKey(name)]; destination != 0 {
				layouts[i].transfer = p.transferLink(block, layouts[i], paperTransfer{target: destination})
			} else if loc, ok := p.projectLinks[block.LineIndex]; ok && loc.Path != p.projectPath {
				layouts[i].transfer = p.transferLink(block, layouts[i], paperTransfer{external: loc})
			}
		}
		if block.Line.IsBeat() || block.Draft {
			beatOwners[block.ID] = layouts[i].spacing
		}
	}
	if e.Mode == ktory.TranslationMode && target == "" {
		layouts = append([]paperRowLayout{p.translationIntro()}, layouts...)
	}
	for order, next := range layouts {
		switch {
		case next.choice == ktory.ChoiceStart && order > 0:
			next.choiceOutside = p.s(choiceMargin) + layouts[order-1].spacing
		case next.choice == ktory.ChoiceEnd && order+1 < len(layouts):
			next.choiceOutside = p.s(choiceMargin) + layouts[order+1].spacing
		}
		next.height += next.choiceOutside
		if order+1 < len(layouts) {
			after := layouts[order+1]
			if spacing := beatOwners[next.owner]; spacing > 0 && after.owner != next.owner &&
				(after.kind == ktory.Dialogue || after.kind == ktory.Narration) {
				next.height += spacing
				next.trailing = spacing
			}
		}
		row := p.byID[next.id]
		if row == nil {
			row = &paperRow{paperRowLayout: next}
			row.dim.Snap(1)
			row.swap.Snap(1)
			row.nameSwap.Snap(1)
			if !p.ready || p.reduced {
				row.heightSpring.Snap(float64(next.height))
				row.opacity.Snap(1)
			}
		} else {
			last := row.paperRowLayout
			indentChanged := last.indent != next.indent
			newChoiceGroup := next.choiceInput && next.indent > last.indent
			if !modeChanged && indentChanged && !newChoiceGroup {
				row.slide.Value += float64(last.x - next.x)
			}
			if !modeChanged && (last.flowName.kind == ktory.FlowSection || next.flowName.kind == ktory.FlowSection) &&
				(last.lineIndex != next.lineIndex || last.sectionID != next.sectionID) {
				row.flowSlidePending = true
			}
			rawChange := last.raw != next.raw
			if modeChanged || rawChange {
				// Retain the old adornment, so losing focus or changing
				// view cannot make the source view flash for a frame.
				if row.old != nil {
					row.swap.Value = 1 - row.swap.Value
					row.swap.Velocity = -row.swap.Velocity
				} else {
					row.swap.Snap(0)
					row.widthSpring.Snap(float64(last.contentWidth()))
				}
				row.old = &last
			}
			if !modeChanged && !indentChanged && last.spacing == next.spacing && last.loop == next.loop &&
				!rawChange && !row.exiting && row.heightSpring.Value == row.heightSpring.Target {
				// Ordinary line wrapping is immediate. Structural height
				// differences alone move the rows below a block.
				row.heightSpring.Snap(float64(next.height))
			}
			if len(last.texts) > 0 && len(next.texts) > 0 {
				before, after := last.texts[0], next.texts[0]
				if before.field == ktory.SpeakerField && after.field == ktory.SpeakerField &&
					!before.atomic && after.atomic && before.value != after.value {
					row.oldName = &before
					row.nameSwap.Snap(0)
				}
			}
			row.paperRowLayout = next
		}
		if next.loop || modeChanged {
			row.lastLoopCaption = next.loopCaption
		}
		row.exiting, row.order = false, order
		fresh[row.id] = row
		list = append(list, row)
	}
	// Keep an exiting row before its next surviving neighbour. It takes
	// space until it collapses, but no longer participates in hit testing.
	before := make(map[int][]*paperRow)
	nextOrder := len(list)
	for i := len(p.rows) - 1; i >= 0; i-- {
		old := p.rows[i]
		if current := fresh[old.id]; current != nil {
			nextOrder = current.order
		} else if !p.reduced {
			old.exiting = true
			before[nextOrder] = append(before[nextOrder], old)
		}
	}
	rows := make([]*paperRow, 0, len(list)+len(before))
	for i := 0; i <= len(list); i++ {
		exiting := before[i]
		for j := len(exiting) - 1; j >= 0; j-- {
			rows = append(rows, exiting[j])
		}
		if i < len(list) {
			rows = append(rows, list[i])
		}
	}
	p.rows, p.byID = rows, fresh
	p.rowLayoutVersion++
	p.rowMotion.reconciled = true
	p.speakersFirst, p.speakersLast = nil, nil
	if e.Mode == ktory.TranslationMode {
		for _, row := range list {
			if row.kind == ktory.SpeakerDeclaration {
				if p.speakersFirst == nil {
					p.speakersFirst = row
				}
				p.speakersLast = row
			}
		}
	}
	ends := make(map[int]*paperRow)
	for _, row := range rows {
		if row.choice == ktory.ChoiceEnd {
			ends[row.choiceID] = row
		}
	}
	p.choices = p.choices[:0]
	for _, row := range rows {
		if row.choice == ktory.ChoiceStart && ends[row.choiceID] != nil {
			p.choices = append(p.choices, paperChoice{row, ends[row.choiceID]})
		}
	}
}

func (r paperRowLayout) contentWidth() float32 {
	width := float32(0)
	for _, text := range r.texts {
		if text.x >= r.body {
			width = max(width, text.x-r.body+text.width)
		}
	}
	for _, chip := range r.chips {
		width = max(width, chip.box.X+chip.box.W-r.body)
	}
	if badge := r.sourceBadge; badge != nil {
		width = max(width, badge.bounds.X+badge.bounds.W-r.body)
	}
	return width
}

func (p *paper) focusRow(cursor, marker *paperRow, pending, editorChanged bool) *paperRow {
	owner := 0
	if marker != nil {
		owner = marker.owner
	}
	switch {
	case marker == nil || editorChanged:
		p.focusFollowsPreview = false
	case owner != p.lastPreviewOwner || pending != p.lastPreviewPending:
		p.focusFollowsPreview = true
	}
	p.lastPreviewOwner, p.lastPreviewPending = owner, pending
	if p.focusFollowsPreview {
		return marker
	}
	return cursor
}

func (p *paper) updateCaret(geom ui.Rect, dt time.Duration, visible, resizing bool) bool {
	instant := resizing || p.reduced || !p.caretVisible || p.dragging || p.splitResizing || p.composed != nil
	p.caretVisible = visible
	if !visible {
		return false
	}
	x := step(&p.caretX, float64(geom.X), dt, motion.Caret, false, instant)
	y := step(&p.caretY, float64(geom.Y), dt, motion.Caret, false, instant)
	h := step(&p.caretH, float64(geom.H), dt, motion.Caret, false, instant)
	return x || y || h
}

func (p *paper) updatePlaceholder(c *ui.Context, e *ktory.Editor, now time.Time, dt time.Duration) bool {
	row := p.byID[e.Cursor.Block]
	empty := p.focused && row != nil && e.Cursor.Field == ktory.SpeakerField &&
		len(row.texts) > 0 && row.texts[0].value == "" && p.composed == nil && !e.SpeakerTyping && e.Candidate < 0
	if !empty {
		p.enteredSpeaker = time.Time{}
		p.placeholder.Snap(0)
		return false
	}
	if p.enteredSpeaker.IsZero() || p.lastCursor.Block != e.Cursor.Block || p.lastCursor.Field != ktory.SpeakerField {
		p.enteredSpeaker = now
		p.placeholder.Snap(0)
	}
	ghost := e.GhostSpeaker()
	label := messages().PaperNarration()
	name := row.texts[0]
	if ghost != "" {
		block, _ := e.CursorBlock()
		var language string
		label, language = e.SpeakerDisplayNameFor(ghost, block.Line.OriginalLocale)
		name.font = p.speakerFont(name.font, language)
		if p.placeholderText.value != label {
			p.placeholder.Snap(0)
		}
	} else if wait := p.enteredSpeaker.Add(motion.PlaceholderDelay).Sub(now); wait > 0 {
		p.placeholder.Snap(0)
		c.After(wait)
		return false
	}
	p.placeholderText = p.text(label, styled(name.font, 14*name.font.Size/paperFontSize, name.font.LineHeight*name.font.Size, 400),
		name.room, name.x+row.shiftX(), row.y, ui.End,
		p.palette.speaker.Alpha(.43), ktory.SpeakerField)
	return step(&p.placeholder, 1, dt, motion.Control, true, p.reduced)
}

func (p *paper) documentGeometry(pos ktory.Position) (ui.Rect, float32, bool) {
	row := p.byID[pos.Block]
	if row == nil {
		return ui.Rect{}, 0, false
	}
	for _, item := range row.texts {
		if pos.Field == ktory.StopField {
			break
		}
		if offset, ok := item.index(pos); ok {
			r, mid := item.bound(offset, p.affinityFor(pos))
			r.X += row.shiftX()
			r.Y += row.y
			return r, row.y + mid, true
		}
	}
	if row.stop && pos.Field == ktory.StopField {
		return ui.Rect{X: row.body + row.shiftX(), Y: row.y, H: row.height}, row.y + row.height/2, true
	}
	return ui.Rect{}, 0, false
}

func (p *paper) affinityFor(pos ktory.Position) ui.TextAffinity {
	if pos == p.affinityPos {
		return p.affinity
	}
	return ui.TextDownstream
}

func (p *paper) caret(pos ktory.Position) (ui.Rect, bool) {
	r, _, ok := p.documentGeometry(pos)
	r.Y -= p.scrollY()
	return r, ok
}

func (p *paper) compose(pos ktory.Position, preedit paperPreedit) {
	if preedit.Text == "" {
		p.composed, p.composeRow, p.composeFrom = nil, nil, nil
		return
	}
	row := p.byID[pos.Block]
	if row == nil {
		p.composed, p.composeRow, p.composeFrom = nil, nil, nil
		return
	}
	for _, item := range row.texts {
		start, ok := item.index(ktory.Position{Block: pos.Block, Field: pos.Field, Offset: preedit.Start})
		if !ok {
			continue
		}
		if p.composed != nil && p.composeFrom == item.layout && p.composeRow == row &&
			p.composed.x == item.x && p.composed.y == item.y && p.composed.color == item.color && p.composition == preedit {
			return
		}
		end, _ := item.index(ktory.Position{Block: pos.Block, Field: pos.Field, Offset: preedit.End})
		start, end = min(start, end), max(start, end)
		if item.atomic {
			start, end = 0, len(item.value)
		}
		spans := []ui.Span{{Text: item.value[:start]}, {Text: preedit.Text, Underline: true}, {Text: item.value[end:]}}
		item.value = item.value[:start] + preedit.Text + item.value[end:]
		item.inlineObjects = false
		p.composeFrom = item.layout
		if item.script != nil {
			shapeScript(&item, spans)
		} else {
			gaps := autospaceOffsets(nil, spans[0].Text[:min(start, item.spacingEnd)], 0)
			if end < item.spacingEnd {
				gaps = autospaceOffsets(gaps, spans[2].Text[:item.spacingEnd-end], ui.UTF16Len(spans[0].Text)+ui.UTF16Len(preedit.Text))
			}
			if item.hasSuffix && start >= item.suffix {
				prefix := item.value[:item.suffix]
				staged := p.tagSourceSpan(preedit.Text)
				staged.Underline = true
				spans = []ui.Span{
					{Text: prefix}, p.tagSourceSpan(spans[0].Text[item.suffix:]),
					staged, p.tagSourceSpan(spans[2].Text),
				}
			} else if item.hasSuffix && end <= item.suffix {
				tail := spans[2].Text
				split := item.suffix - end
				spans[2].Text = tail[:split]
				spans = append(spans, p.tagSourceSpan(tail[split:]))
			}
			layout := shapeProse(spans, item.font, item.room, item.align, gaps)
			w, h := layout.Size()
			item.shapedText = shapedText{layout: layout, lines: layout.Lines(), width: w, height: h}
		}
		p.composed, p.composeRow, p.composeBase, p.composeField = &item, row, start, pos.Field
		p.composition = preedit
		return
	}
	p.composed, p.composeRow, p.composeFrom = nil, nil, nil
}

func (p *paper) preeditDocument(offset int) (ui.Rect, float32, bool) {
	if p.composed == nil {
		return ui.Rect{}, 0, false
	}
	r, mid := p.composed.bound(p.composeBase+max(0, min(offset, len(p.composition.Text))), ui.TextDownstream)
	r.X += p.composeRow.shiftX()
	r.Y += p.composeRow.y
	return r, p.composeRow.y + mid, true
}

func (p *paper) preeditCaret(offset int) (ui.Rect, bool) {
	r, _, ok := p.preeditDocument(offset)
	r.Y -= p.scrollY()
	return r, ok
}

// preeditIndexAt returns a byte offset into the native client's full
// composed cell, including the text before and after the marked part.
func (p *paper) preeditIndexAt(x, y float32) (int, bool) {
	if p.composed == nil {
		return 0, false
	}
	t := p.composed
	local := ui.Point{X: x - t.x - p.composeRow.shiftX(), Y: y + p.scrollY() - p.composeRow.y - t.y}
	if local.X < 0 || local.X > t.room || local.Y < 0 || local.Y >= t.height {
		return 0, false
	}
	offset := t.sourceOffset(t.layout.IndexAt(local))
	if t.hasSuffix && p.composeField == ktory.TagField {
		return max(0, offset-t.suffix), true
	}
	return offset + t.origin, true
}

func contains(r ui.Rect, x, y float32) bool {
	return x >= r.X && x < r.X+r.W && y >= r.Y && y < r.Y+r.H
}

func (p *paper) hit(x, y float32) (ktory.Position, bool) {
	y += p.scrollY()
	var closest *paperRow
	distance := float32(math.Inf(1))
	for _, row := range p.rows {
		if row.rule || row.exiting || row.id == translationIntroID {
			continue
		}
		if y >= row.y && y < row.y+float32(row.heightSpring.Value) {
			return p.hitRow(row, ui.Point{X: x, Y: y - row.y})
		}
		d := min(abs(y-row.y), abs(y-row.y-float32(row.heightSpring.Value)))
		if d < distance {
			distance, closest = d, row
		}
	}
	if closest != nil {
		return p.hitRow(closest, ui.Point{X: x, Y: y - closest.y})
	}
	return ktory.Position{}, false
}

func abs(n float32) float32 {
	return float32(math.Abs(float64(n)))
}

func (p *paper) hitRow(r *paperRow, point ui.Point) (ktory.Position, bool) {
	point.X -= r.shiftX()
	if r.choiceInput && (point.X < r.body || point.X >= r.right) {
		return ktory.Position{}, false
	}
	if r.flowName.kind != 0 && !contains(r.flowName.box, point.X, point.Y) {
		return ktory.Position{}, false
	}
	if contains(r.multilineLink, point.X, point.Y) {
		return ktory.Position{Block: r.id, Field: multilineHintField}, true
	}
	if r.stop {
		return ktory.Position{Block: r.id, Field: ktory.StopField}, true
	}
	for _, chip := range r.chips {
		if contains(chip.box, point.X, point.Y) {
			return ktory.Position{Block: r.id, Field: chip.field, Offset: chip.offset}, true
		}
	}
	for _, text := range r.texts {
		if text.field == ktory.TranslationField && (point.Y < text.y || point.X < text.x) {
			continue
		}
		if text.field == ktory.StopField || text.field == originalField || text.field == multilineHintField ||
			text.field == ktory.SpeakerField && point.X >= r.body-p.s(paperGap)/2 {
			continue
		}
		return p.hitText(text, r.id, point), true
	}
	if len(r.chips) > 0 {
		chip := r.chips[0]
		return ktory.Position{Block: r.id, Field: chip.field, Offset: chip.offset}, true
	}
	return ktory.Position{}, false
}

func (p *paper) hitText(text paperText, id int, point ui.Point) ktory.Position {
	pos, affinity := text.position(id, point)
	p.affinityPos, p.affinity = pos, affinity
	return pos
}

func (p *paper) vertical(pos ktory.Position, direction int) (ktory.Position, bool) {
	row := p.byID[pos.Block]
	if p.widthLayout.pending {
		p.resizeWidthRow(p.layoutEditor, row)
	}
	geom, _, ok := p.documentGeometry(pos)
	if !ok || row == nil {
		return ktory.Position{}, false
	}
	if !p.verticalSet {
		p.verticalX, p.verticalSet = geom.X, true
	}
	x := p.verticalX
	var currentText *paperText
	var currentLine ui.TextLine
	if pos.Field != ktory.StopField {
		for i := range row.texts {
			text := &row.texts[i]
			offset, matches := text.index(pos)
			if !matches {
				continue
			}
			affinity := p.affinityFor(pos)
			caret := text.layout.CaretAt(text.visualCaret(text.displayIndex(offset, affinity), affinity))
			for i, line := range text.lines {
				if abs(line.Rect.Y-caret.Y) >= .1 {
					continue
				}
				currentText, currentLine = text, line
				j := i + direction
				if pos.Field != ktory.SpeakerField && j >= 0 && j < len(text.lines) {
					next := text.lines[j]
					if !text.inlineObjects || next.Start < ui.UTF16Len(text.value) {
						return p.hitText(*text, row.id, ui.Point{X: x - row.shiftX(), Y: text.y + next.Rect.Y + next.Rect.H/2}), true
					}
				}
				break
			}
			break
		}
	}
	end := len(p.rows)
	if direction < 0 {
		end = -1
	}
	start := row.index + direction
	for i := start; i != end; i += direction {
		candidate := p.rows[i]
		if candidate.rule || candidate.exiting || candidate.id == translationIntroID || direction*(candidate.order-row.order) <= 0 {
			continue
		}
		if p.widthLayout.pending {
			p.resizeWidthRow(p.layoutEditor, candidate)
		}
		if candidate.stop && pos.Field != ktory.TranslationField {
			return ktory.Position{Block: candidate.id, Field: ktory.StopField}, true
		}
		for _, text := range candidate.texts {
			if text.field == originalField || text.field == multilineHintField ||
				pos.Field == ktory.TranslationField && text.field != ktory.TranslationField ||
				text.field == ktory.StopField || pos.Field == ktory.SpeakerField && text.field != ktory.SpeakerField ||
				pos.Field != ktory.SpeakerField && text.field == ktory.SpeakerField {
				continue
			}
			if pos.Field == ktory.SpeakerField {
				return ktory.Position{Block: candidate.id, Field: ktory.SpeakerField}, true
			}
			y := text.y + text.height/2
			if len(text.lines) > 0 {
				j := 0
				if direction < 0 {
					j = len(text.lines) - 1
					for j > 0 && text.inlineObjects && text.lines[j].Start >= ui.UTF16Len(text.value) {
						j--
					}
				}
				line := text.lines[j].Rect
				y = text.y + line.Y + line.H/2
			}
			return p.hitText(text, candidate.id, ui.Point{X: x - candidate.shiftX(), Y: y}), true
		}
		if pos.Field != ktory.SpeakerField && len(candidate.chips) > 0 {
			chip := candidate.chips[0]
			return ktory.Position{Block: candidate.id, Field: chip.field, Offset: chip.offset}, true
		}
	}
	if currentText == nil || pos.Field == ktory.TagField || pos.Field == ktory.FlowNameField {
		return ktory.Position{}, false
	}
	index, affinity := currentLine.Start, ui.TextDownstream
	if direction > 0 {
		index, affinity = currentLine.End, ui.TextUpstream
	}
	if currentText.hasSuffix {
		index = min(index, ui.UTF16Len(currentText.value[:currentText.suffix]))
	}
	edge := currentText.sourcePosition(row.id, index)
	p.affinityPos, p.affinity = edge, affinity
	offset, _ := currentText.index(edge)
	bound, _ := currentText.bound(offset, affinity)
	p.verticalX = bound.X + row.shiftX()
	return edge, true
}
