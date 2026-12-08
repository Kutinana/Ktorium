package main

import (
	"math"
	"strconv"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
	"ktorium/internal/project"
	"ktorium/motion"
)

// The graph is read-only. Keep the manuscript projection underneath it so
// the same source positions and preview rules work in every editing view.
const structureMode = ktory.ScriptMode + 1

const (
	structureCardHeader  float32 = 60
	structureCompact     float32 = 34
	structureExternal    float32 = 46
	structureOptionRow   float32 = 20
	structureMaxOptions          = 6
	structureDetailScale         = .60
)

type structureCardKey struct {
	lineID      int
	ghost, file string
}

type structureCardPose struct {
	x, y, alpha, border motion.Spring
	options             []int
	optionTops          []float32
	loops               []structureLoopRange
	optionBottom        float32
	problem             int
}

type structureLoopRange struct {
	top, bottom float32
	depth       int
}

type structureViewState struct {
	active, positioned, dragging bool
	entryCursor, entryAnchor     ktory.Position
	editor                       *ktory.Editor
	text, source                 string
	path                         string
	symbols                      *project.Symbols
	editedAt                     time.Time
	graph                        structureGraph
	keys                         []structureCardKey
	poses                        []structureCardPose
	edges                        []motion.Spring
	selected, option             int
	optionID                     int
	zoom, x, y                   motion.Spring
	size, drag                   ui.Point
	canvas                       ui.Rect
}

func (a *lab) viewMode() ktory.Mode {
	if a.structure.active {
		return structureMode
	}
	return a.doc.Editor.Mode
}

func (a *lab) openStructureView() {
	e, s := a.doc.Editor, &a.structure
	e.FinishWritingInput()
	s.active, s.dragging = true, false
	s.entryCursor, s.entryAnchor = e.Cursor, e.Anchor
	a.search.replaceOpen, a.search.replaceFocus = false, false
	a.paper.stopViewportSlide()
	a.paperRef.Focus()
	a.ui.Invalidate()
}

func (a *lab) leaveStructureView(restoreCursor bool) {
	e, s := a.doc.Editor, &a.structure
	if a.search.open {
		a.closeSearch()
	}
	s.active, s.dragging = false, false
	if restoreCursor && s.editor == e {
		e.SetCursor(s.entryAnchor, false)
		e.SetCursor(s.entryCursor, s.entryAnchor != s.entryCursor)
	}
	a.paperRef.Focus()
	a.ui.Invalidate()
}

func (a *lab) syncStructure(c *ui.Context) {
	e, s := a.doc.Editor, &a.structure
	path, symbols := a.doc.Path, a.project.symbols
	if s.editor != e {
		*s = structureViewState{active: s.active, editor: e, text: e.Text,
			path: path, symbols: symbols,
			entryCursor: e.Cursor, entryAnchor: e.Anchor, selected: -1, option: -1}
		s.zoom.Snap(1)
		s.rebuild(e)
		return
	}
	if s.text != e.Text {
		s.text, s.editedAt = e.Text, c.Now()
	}
	projectChanged := s.path != path || s.symbols != symbols
	if s.source == s.text && !projectChanged {
		return
	}
	if wait := s.editedAt.Add(problemEditDelay).Sub(c.Now()); s.source != s.text && wait > 0 {
		c.After(wait)
		return
	}
	s.path, s.symbols = path, symbols
	s.rebuild(e)
	if projectChanged && a.search.key.mode == structureMode {
		a.search.key = searchKey{}
	}
}

func (s *structureViewState) rebuild(e *ktory.Editor) {
	old := make(map[structureCardKey]structureCardPose, len(s.poses))
	for i, key := range s.keys {
		old[key] = s.poses[i]
	}
	var selected structureCardKey
	var optionID int
	if s.selected >= 0 && s.selected < len(s.keys) {
		selected = s.keys[s.selected]
		optionID = s.optionID
	}
	s.selected, s.option, s.optionID = -1, -1, 0
	s.graph, s.source = buildStructureGraphInProject(e, s.path, s.symbols), e.Text
	s.keys = make([]structureCardKey, len(s.graph.Nodes))
	s.poses = make([]structureCardPose, len(s.graph.Nodes))
	for i, node := range s.graph.Nodes {
		key := structureCardKey{lineID: e.SourceLineID(node.Line)}
		if node.isReference() {
			key = structureCardKey{ghost: structureSectionKey(node.Name), file: node.External.Path}
		}
		s.keys[i] = key
		pose, exists := old[key]
		if !exists {
			pose.x.Snap(node.X)
			pose.y.Snap(node.Y)
			pose.alpha.Snap(1)
		}
		pose.layoutOptions(node)
		if key == selected {
			s.selected = i
			for j, option := range node.Options {
				if optionID != 0 && e.SourceLineID(option.Line) == optionID {
					s.option, s.optionID = j, optionID
					break
				}
			}
		}
		s.poses[i] = pose
	}
	s.edges = make([]motion.Spring, len(s.graph.Edges))
	for i := range s.edges {
		s.edges[i].Snap(1)
	}
}

func (pose *structureCardPose) layoutOptions(node structureNode) {
	pose.options, pose.optionTops, pose.loops = pose.options[:0], pose.optionTops[:0], pose.loops[:0]
	pose.optionBottom = structureCardHeader
	var loopIndexes map[int]int
	for i, option := range node.Options {
		if option.Depth > 2 {
			continue
		}
		pose.options = append(pose.options, i)
		if len(pose.options) > structureMaxOptions {
			continue
		}
		if option.Loop != 0 {
			if loopIndexes == nil {
				loopIndexes = make(map[int]int)
			}
			group, known := loopIndexes[option.Loop]
			if !known {
				group = len(pose.loops)
				loopIndexes[option.Loop] = group
				pose.loops = append(pose.loops, structureLoopRange{top: pose.optionBottom, depth: option.Depth})
				pose.optionBottom += 16
			}
		}
		for ancestor := i; ancestor >= 0; ancestor = node.Options[ancestor].parent {
			if group, ok := loopIndexes[node.Options[ancestor].Loop]; ok {
				pose.loops[group].bottom = pose.optionBottom + structureOptionRow
			}
		}
		pose.optionTops = append(pose.optionTops, pose.optionBottom)
		pose.optionBottom += structureOptionRow
	}
	if len(pose.loops) > 0 {
		pose.optionBottom += 4
	}
}

func structureNodeTitle(node structureNode) string {
	switch {
	case node.Ambiguous:
		return messages().ProjectAmbiguousSection(node.Name)
	case node.Missing:
		return messages().StructureMissing(node.Name)
	case node.Opening:
		return messages().StructureOpening()
	case node.Continuation:
		return messages().StructureContinuation(strconv.Itoa(node.Line + 1))
	default:
		return node.Name
	}
}

func (s *structureViewState) detailed() bool {
	return s.zoom.Value >= structureDetailScale
}

func (s *structureViewState) cardHeight(index int, detailed bool) float32 {
	node := s.graph.Nodes[index]
	if !detailed || node.Missing {
		return structureCompact
	}
	if node.External.Path != "" {
		return structureExternal
	}
	pose := s.poses[index]
	height := pose.optionBottom
	if len(pose.options) > structureMaxOptions {
		height += structureOptionRow
	}
	if node.Nested {
		height += structureOptionRow
	}
	return height
}

func (s *structureViewState) rect(world ui.Rect) ui.Rect {
	zoom := float32(s.zoom.Value)
	return ui.Rect{X: world.X*zoom + float32(s.x.Value), Y: world.Y*zoom + float32(s.y.Value),
		W: world.W * zoom, H: world.H * zoom}
}

func (s *structureViewState) card(index int) ui.Rect {
	pose := s.poses[index]
	return s.rect(ui.Rect{X: float32(pose.x.Value), Y: float32(pose.y.Value),
		W: structureCardWidth, H: s.cardHeight(index, s.detailed())})
}

func (s *structureViewState) hit(x, y float32) (int, int) {
	for i := len(s.graph.Nodes) - 1; i >= 0; i-- {
		box := s.card(i)
		if !box.Contains(x, y) {
			continue
		}
		if s.detailed() {
			pose := s.poses[i]
			local := (y - box.Y) / float32(s.zoom.Value)
			for row, top := range pose.optionTops {
				if local >= top && local < top+structureOptionRow {
					return i, pose.options[row]
				}
			}
		}
		return i, -1
	}
	return -1, -1
}

func (s *structureViewState) center(index int, instant bool) {
	if index < 0 || index >= len(s.graph.Nodes) {
		return
	}
	node := s.graph.Nodes[index]
	x := float64(s.canvas.X+s.canvas.W/2) - (node.X+structureCardWidth/2)*s.zoom.Target
	y := float64(s.canvas.Y+s.canvas.H/2) - (node.Y+float64(s.cardHeight(index, s.zoom.Target >= structureDetailScale))/2)*s.zoom.Target
	s.setCamera(x, y, s.zoom.Target, instant)
}

func (s *structureViewState) setCamera(x, y, zoom float64, instant bool) {
	for _, axis := range [...]struct {
		spring *motion.Spring
		target float64
	}{{&s.x, x}, {&s.y, y}, {&s.zoom, zoom}} {
		spring, target := axis.spring, axis.target
		if instant {
			spring.Snap(target)
		} else if spring.Target != target {
			spring.Target, spring.Velocity = target, 0
		}
	}
}

func (s *structureViewState) zoomAt(x, y, factor float64) {
	z := min(2, max(.25, s.zoom.Target*factor))
	if z == s.zoom.Target {
		return
	}
	ratio := z / s.zoom.Value
	s.setCamera(x-(x-s.x.Value)*ratio, y-(y-s.y.Value)*ratio, z, false)
}

func (s *structureViewState) positionInitially(index int) {
	bounds := s.graphBounds()
	if bounds.W <= s.canvas.W && bounds.H <= s.canvas.H {
		s.fitBounds(bounds, true)
		return
	}
	node := s.graph.Nodes[max(0, index)]
	x := float64(s.canvas.X+s.canvas.W/2) - (node.X + structureCardWidth/2)
	y := float64(s.canvas.Y+48) - node.Y
	s.setCamera(x, y, 1, true)
}

func (s *structureViewState) fit() {
	if len(s.graph.Nodes) != 0 {
		s.fitBounds(s.graphBounds(), false)
	}
}

func (s *structureViewState) fitBounds(bounds ui.Rect, instant bool) {
	zoom := min(1, max(.25, float64(min(s.canvas.W/bounds.W, s.canvas.H/bounds.H))))
	x := float64(s.canvas.X+s.canvas.W/2) - float64(bounds.X+bounds.W/2)*zoom
	y := float64(s.canvas.Y+s.canvas.H/2) - float64(bounds.Y+bounds.H/2)*zoom
	s.setCamera(x, y, zoom, instant)
}

func (s *structureViewState) graphBounds() ui.Rect {
	// Measure with the target card poses at 100%, independently of animation.
	world := *s
	world.setCamera(0, 0, 1, true)
	world.poses = append([]structureCardPose(nil), s.poses...)
	minX, minY := float32(math.Inf(1)), float32(math.Inf(1))
	maxX, maxY := -minX, -minY
	include := func(box ui.Rect) {
		minX, minY = min(minX, box.X), min(minY, box.Y)
		maxX, maxY = max(maxX, box.X+box.W), max(maxY, box.Y+box.H)
	}
	for i, node := range world.graph.Nodes {
		world.poses[i].x.Snap(node.X)
		world.poses[i].y.Snap(node.Y)
		box := world.card(i)
		if node.Unreachable {
			box = ui.Rect{X: box.X - 14, Y: box.Y - 30, W: box.W + 28, H: box.H + 44}
		}
		include(box)
	}
	for _, edge := range world.graph.Edges {
		switch {
		case edge.Kind == structureEnd:
			origin, option := world.edgeAnchor(edge, 1)
			include(structureEndBox(origin, option, 1))
		case edge.To >= 0:
			route := world.route(edge)
			for _, curve := range route {
				include(curve.bounds())
			}
			if edge.Kind == structureCall {
				mid := route.callLabelPoint()
				include(ui.Rect{X: mid.X + 5, Y: mid.Y - 13, W: 28, H: 14})
			}
		}
	}
	return ui.Rect{X: minX - 4, Y: minY - 4, W: maxX - minX + 8, H: maxY - minY + 8}
}

func (a *lab) focusStructureLine(line int, selectNode bool) {
	s := &a.structure
	if selectNode && (s.source != a.doc.Editor.Text || s.path != a.doc.Path || s.symbols != a.project.symbols) {
		s.text, s.path, s.symbols = a.doc.Editor.Text, a.doc.Path, a.project.symbols
		s.rebuild(a.doc.Editor)
	}
	index := s.graph.nodeAtLine(line)
	if selectNode && index >= 0 {
		a.selectStructureNode(index, -1)
	}
	s.center(index, false)
	a.ui.Invalidate()
}

func (a *lab) locateStructureCursor() {
	if block, ok := a.doc.Editor.CursorBlock(); ok {
		a.focusStructureLine(block.LineIndex, false)
	}
}

func (a *lab) selectStructureNode(index, option int) {
	s, e := &a.structure, a.doc.Editor
	s.selected, s.option, s.optionID = index, option, 0
	if index < 0 || s.graph.Nodes[index].isReference() || s.editor != e || s.source != e.Text {
		return
	}
	line := s.graph.Nodes[index].Line
	if option >= 0 {
		line = s.graph.Nodes[index].Options[option].Line
		s.optionID = e.SourceLineID(line)
	}
	pos := manuscriptPosition(e, line)
	if pos.Block != 0 {
		a.freezePreviewAtCursor(a.now)
		e.SetCursor(pos, false)
	}
}

func (a *lab) revealStructureSelection() {
	s, e := &a.structure, a.doc.Editor
	if s.selected < 0 || s.editor != e || s.source != e.Text {
		return
	}
	node := s.graph.Nodes[s.selected]
	if node.Missing {
		return
	}
	if node.External.Path != "" {
		a.requestProjectLocation(node.External.Path, node.External.Line+1)
		return
	}
	line := node.Line
	if s.option >= 0 {
		line = s.graph.Nodes[s.selected].Options[s.option].Line
	}
	a.leaveStructureView(false)
	a.positionSourceLine(line, true)
	a.markPaperLine(e.SourceLineID(line))
}

func (s *structureViewState) nextNode(key ui.Key, current int) int {
	if len(s.graph.Nodes) == 0 {
		return -1
	}
	if s.selected < 0 {
		return max(0, current)
	}
	node := s.graph.Nodes[s.selected]
	best, score := -1, math.Inf(1)
	for i, other := range s.graph.Nodes {
		dx, dy := other.X-node.X, other.Y-node.Y
		along, across := dx, dy
		switch key {
		case ui.KeyLeft:
			along = -dx
		case ui.KeyUp:
			along, across = -dy, dx
		case ui.KeyDown:
			along, across = dy, dx
		}
		if along > 0 {
			distance := math.Abs(across)*2 + along
			if distance < score {
				best, score = i, distance
			}
		}
	}
	return best
}

func (a *lab) structureInput(ev ui.InputEvent) bool {
	if a.overlayKey(ev) || a.searchKey(ev) || a.applicationShortcut(ev) {
		return true
	}
	s := &a.structure
	switch ev.Kind {
	case ui.InputScroll:
		switch {
		case ev.Mods&ui.Ctrl != 0:
			s.zoomAt(float64(ev.X), float64(ev.Y), math.Pow(1.0025, -float64(ev.DY)))
		case ev.Mods&ui.Shift != 0:
			delta := ev.DX
			if delta == 0 {
				delta = ev.DY
			}
			s.setCamera(s.x.Target-float64(delta), s.y.Target, s.zoom.Target, false)
		default:
			s.setCamera(s.x.Target-float64(ev.DX), s.y.Target-float64(ev.DY), s.zoom.Target, false)
		}
		return true
	case ui.InputPointerDown:
		if ev.Button != 0 {
			return false
		}
		a.paperRef.Focus()
		index, option := s.hit(ev.X, ev.Y)
		a.selectStructureNode(index, option)
		if index < 0 {
			s.dragging, s.drag = true, ui.Point{X: ev.X, Y: ev.Y}
		} else if ev.Clicks >= 2 {
			a.revealStructureSelection()
		}
		return true
	case ui.InputPointerMove:
		if s.dragging {
			s.setCamera(s.x.Target+float64(ev.X-s.drag.X), s.y.Target+float64(ev.Y-s.drag.Y), s.zoom.Target, false)
			s.drag = ui.Point{X: ev.X, Y: ev.Y}
		}
		return s.dragging
	case ui.InputPointerUp:
		wasDragging := s.dragging
		s.dragging = false
		return wasDragging
	case ui.InputKeyDown:
		if ev.Mods != 0 {
			return false
		}
		switch ev.Key {
		case ui.KeyEscape:
			a.selectStructureNode(-1, -1)
		case ui.KeyEnter:
			a.revealStructureSelection()
		case ui.KeyLeft, ui.KeyRight, ui.KeyUp, ui.KeyDown:
			block, _ := a.doc.Editor.CursorBlock()
			if next := s.nextNode(ev.Key, s.graph.nodeAtLine(block.LineIndex)); next >= 0 {
				a.selectStructureNode(next, -1)
				s.center(next, false)
			}
		default:
			return false
		}
		return true
	}
	return false
}
