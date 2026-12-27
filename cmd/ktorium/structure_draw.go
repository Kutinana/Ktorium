package main

import (
	"math"
	"strconv"

	"github.com/egoist/mygo/ui"
	"ktorium/internal/preview"
	"ktorium/motion"
)

const (
	structureToolWidth    float32 = 231
	structureToolTopInset float32 = 47
)

func (a *lab) renderStructureView(c *ui.Context, width, height float32, pal palette) {
	s := &a.structure
	s.size = ui.Point{X: width, Y: height}
	// The viewport already begins after the mode bar and ends above the status line.
	left := min(width, chromeWorkspaceInset)
	s.canvas = ui.Rect{X: left, W: width - left, H: max(0, structureToolTop(height)-12)}
	if !s.positioned && len(s.graph.Nodes) > 0 {
		block, _ := a.doc.Editor.CursorBlock()
		s.positionInitially(s.graph.nodeAtLine(block.LineIndex))
		s.positioned = true
	}
	if match, ok := a.search.match(); a.search.open && a.search.reveal && ok {
		s.center(match.node, false)
		a.search.reveal = false
	}
	s.advance(a, c)
	matches := make(map[int]bool)
	if a.search.open {
		for _, match := range a.search.matches {
			matches[match.node] = true
		}
	}
	a.chrome.paperHover = paperPointerHit{}
	ui.Box(c).Key("structure-viewport").Size(width, height).Shrink(0).Clip().Children(func() {
		surface := ui.Box(c).Key("structure-surface").Size(width, height).Clip().Role(ui.RoleGroup).
			Label(messages().CommandViewStructure()).AutoFocus().FocusRing(false).Bind(&a.paperRef).HandleInput(a.structureInput)
		x, y, over := surface.PointerPosition()
		index, _ := s.hit(x, y)
		switch {
		case s.dragging:
			surface.Cursor(ui.CursorGrabbing)
		case index >= 0:
			surface.Cursor(ui.CursorPointer)
		default:
			surface.Cursor(ui.CursorGrab)
		}
		surface.Draw(func(out *ui.Painter, frame ui.Rect) {
			s.drawConnections(out, frame, pal)
		}).DrawOver(func(out *ui.Painter, frame ui.Rect) {
			a.search.drawBottomFade(out, frame, pal.paper, frame.H)
		}).Children(func() {
			for i, node := range s.graph.Nodes {
				if box := s.card(i); structureVisible(box, s.size) {
					file := ""
					if node.External.Path != "" {
						file = a.relativeProjectPath(node.External.Path)
					}
					s.renderCard(c, i, node, box, pal, matches[i], file)
				}
			}
			toolOver := x >= width-structureToolWidth-14 && y >= structureToolTop(height)-1
			if over && index < 0 && !s.dragging && !toolOver {
				s.renderEdgeHint(c, x, y, pal)
			}
		})
		s.renderTools(c, pal, width, height, a.locateStructureCursor)
	})
}

func (s *structureViewState) advance(a *lab, c *ui.Context) {
	dt, reduced := a.frameDelta(), a.reduceMotion(c)
	animate := s.x.Step(dt, motion.Control, false)
	animate = s.y.Step(dt, motion.Control, false) || animate
	animate = s.zoom.Step(dt, motion.Control, true) || animate
	if reduced {
		s.setCamera(s.x.Target, s.y.Target, s.zoom.Target, true)
	}
	var neighbor []bool
	if s.selected >= 0 {
		neighbor = make([]bool, len(s.graph.Nodes))
		neighbor[s.selected] = true
	}
	for i, edge := range s.graph.Edges {
		alpha := 1.
		if s.selected >= 0 {
			switch {
			case edge.To == s.selected:
				neighbor[edge.From] = true
			case edge.From == s.selected:
				if edge.To >= 0 {
					neighbor[edge.To] = true
				}
			default:
				alpha = .30
			}
		}
		animate = step(&s.edges[i], alpha, dt, motion.Selection, true, reduced) || animate
	}
	for i, node := range s.graph.Nodes {
		pose := &s.poses[i]
		pose.problem, pose.referenceIssue = 0, ""
		alpha, border := 1., 0.
		if s.selected >= 0 && !neighbor[i] {
			alpha = .30
		}
		if s.selected == i {
			border = 1
		}
		animate = step(&pose.x, node.X, dt, motion.Layout, false, reduced) || animate
		animate = step(&pose.y, node.Y, dt, motion.Layout, false, reduced) || animate
		animate = step(&pose.alpha, alpha, dt, motion.Selection, true, reduced) || animate
		animate = step(&pose.border, border, dt, motion.Selection, true, reduced) || animate
	}
	if s.source == a.doc.Editor.Text {
		for _, issue := range a.diagnostics.issues {
			if issue.Code == preview.MissingSection || issue.Code == preview.AmbiguousSection {
				if index, exists := s.graph.referenceNodes[issue.Line-1]; exists && s.keys[index].ghost == structureSectionKey(issue.Params.Target) {
					s.poses[index].referenceIssue = issue.Code
				}
			}
		}
		for _, problem := range a.problems.visible {
			index := s.graph.nodeAtLine(problem.line)
			if index >= 0 {
				severity := 1
				if problem.level == problemError {
					severity = 2
				}
				s.poses[index].problem = max(s.poses[index].problem, severity)
			}
		}
	}
	if animate && !reduced {
		c.AnimationFrame()
	}
}

func structureVisible(box ui.Rect, size ui.Point) bool {
	return box.X+box.W >= 0 && box.Y+box.H >= 0 && box.X <= size.X && box.Y <= size.Y
}

func structureToolTop(height float32) float32 {
	return max(0, height-structureToolTopInset)
}

func (s *structureViewState) renderTools(c *ui.Context, pal palette, width, height float32, locate func()) {
	w := min(structureToolWidth, max(0, width-28))
	ui.Row(c).Key("structure-tools").Absolute().Left(width-w-14).Top(structureToolTop(height)).
		Size(w, 34).AlignItems(ui.Center).Justify(ui.Center).PaddingX(5).Gap(1).Radius(12).
		Background(popupFill(pal)).Border(1, pal.text.Alpha(.10)).Children(func() {
		ui.Text(c, strconv.Itoa(int(math.Round(s.zoom.Value*100)))+"%").FontSize(12).TextColor(pal.speaker).
			Width(48).SingleLine().TextAlign(ui.Center)
		barButton(c, messages().StructureFit(), pal, false, s.fit).AccessDisabled(len(s.graph.Nodes) == 0)
		barButton(c, messages().StructureLocate(), pal, false, locate).AccessDisabled(len(s.graph.Nodes) == 0)
	})
}

func (s *structureViewState) renderCard(c *ui.Context, i int, node structureNode, box ui.Rect, pal palette, match bool, file string) {
	pose := &s.poses[i]
	title := structureNodeTitle(node)
	z := float32(s.zoom.Value)
	pad := 12 * z
	border, ink := pal.text.Alpha(.12), pal.text
	switch pose.referenceIssue {
	case preview.MissingSection:
		title = messages().StructureMissing(node.Name)
	case preview.AmbiguousSection:
		title = messages().ProjectAmbiguousSection(node.Name)
	}
	if pose.referenceIssue != "" {
		border, ink = errorInk(pal.dark).Alpha(.64), errorInk(pal.dark)
	}
	label := title
	if file != "" {
		label += " · " + file
	}
	card := ui.Box(c).Key(strconv.Itoa(i)).Role(ui.RoleGroup).Label(label).IgnoreInput(true).Absolute().
		Left(box.X).Top(box.Y).Size(box.W, box.H).Radius(10 * z).Background(popupFill(pal)).
		Opacity(float32(pose.alpha.Value)).Clip().
		Draw(func(out *ui.Painter, frame ui.Rect) {
			if match {
				out.Fill(frame, pal.text.Alpha(.08), 10*z)
			}
			if node.Missing {
				drawDashedOutline(out, frame, 10*z, z, border)
			} else {
				out.Stroke(frame, border, 10*z, z)
			}
			if s.detailed() {
				for _, loop := range pose.loops {
					outline := offsetRect(structureLoopBox(loop, z), frame.X, frame.Y)
					drawDashedOutline(out, outline, 6*z, 1, pal.text.Alpha(.20))
				}
			}
			if selected := float32(pose.border.Value); selected > 0 {
				out.Stroke(frame, pal.text.Alpha(selected), 10*z, 2*z)
			}
		})
	card.Children(func() {
		titleWidth := box.W - 2*pad
		if pose.problem != 0 {
			color := ui.Hex("#B77A1C")
			if pal.dark {
				color = ui.Hex("#E2A643")
			}
			if pose.problem == 2 {
				color = errorInk(pal.dark)
			}
			ui.Box(c).Absolute().Left(box.W-18*z).Top(14*z).Size(6*z, 6*z).Radius(3 * z).Background(color)
			titleWidth -= 14 * z
		}
		if s.detailed() && node.Start {
			titleWidth -= 34 * z
			structureText(c, messages().StructureStart(), pad+titleWidth+3*z, 10*z, 31*z, 10*z, pal.speaker)
		}
		if file != "" {
			titleWidth -= 17 * z
			structureText(c, "↗", pad+titleWidth+3*z, 8*z, 14*z, 13*z, pal.speaker)
		}
		structureText(c, title, pad, 8*z, titleWidth, 13*z, ink).FontWeight(600)
		if !s.detailed() || node.Missing {
			return
		}
		if file != "" {
			structureText(c, file, pad, 27*z, box.W-2*pad, 11*z, pal.speaker)
			return
		}
		structureText(c, messages().StructureBeatCount(node.Beats), pad, 27*z, box.W-2*pad, 11*z, pal.speaker)
		if node.Summary != "" {
			structureText(c, node.Summary, pad, 42*z, box.W-2*pad, 12*z, pal.speaker)
		}
		s.renderCardOptions(c, i, node, pal)
	})
}

func (s *structureViewState) renderCardOptions(c *ui.Context, i int, node structureNode, pal palette) {
	pose := &s.poses[i]
	z := float32(s.zoom.Value)
	for _, loop := range pose.loops {
		box := structureLoopBox(loop, z)
		structureText(c, messages().StructureLoop(), box.X+6*z, box.Y+2*z, box.W-12*z, 10*z, pal.speaker)
	}

	for row, top := range pose.optionTops {
		index := pose.options[row]
		option := node.Options[index]
		x, y := float32(12+max(0, option.Depth-1)*12)*z, top*z
		if s.selected == i && s.option == index {
			ui.Box(c).Absolute().Left(x-3*z).Top(y).Size(structureCardWidth*z-x-7*z, structureOptionRow*z).
				Radius(4 * z).Background(pal.text.Alpha(.10))
		}
		ui.Box(c).Absolute().Left(x).Top(y+5*z).Size(10*z, 10*z).
			Draw(func(out *ui.Painter, box ui.Rect) { drawStructureOptionMark(out, box, z, pal.speaker, option.Repeat) })
		textRight := float32(structureCardWidth-11) * z
		if option.Break {
			textRight -= 52 * z
			structureText(c, messages().StructureBreak(), textRight+3*z, y+3*z, 49*z, 10*z, pal.speaker)
		}
		structureText(c, option.Text, x+14*z, y+2*z, textRight-x-14*z, 11*z, pal.text)
	}
	bottom := pose.optionBottom
	if extra := len(pose.options) - structureMaxOptions; extra > 0 {
		structureText(c, messages().StructureMoreOptions(extra), 12*z, (bottom+3)*z, 196*z, 11*z, pal.speaker)
		bottom += structureOptionRow
	}
	if node.Nested {
		structureText(c, messages().StructureNestedOptions(), 12*z, (bottom+3)*z, 196*z, 11*z, pal.speaker)
	}
}

func structureLoopBox(loop structureLoopRange, z float32) ui.Rect {
	inset := float32(7+max(0, loop.depth-1)*10) * z
	return ui.Rect{X: inset, Y: loop.top * z, W: structureCardWidth*z - 2*inset, H: (loop.bottom - loop.top) * z}
}

func structureText(c *ui.Context, text string, x, y, w, size float32, color ui.Color) ui.Element {
	return ui.Text(c, text).Absolute().Left(x).Top(y).Width(max(0, w)).SingleLine().Ellipsis("…").
		FontSize(size).TextColor(color)
}

func drawStructureOptionMark(out *ui.Painter, box ui.Rect, zoom float32, ink ui.Color, repeat bool) {
	x, y := box.X+box.W/2, box.Y+box.H/2
	if !repeat {
		out.Fill(ui.Rect{X: x - 2*zoom, Y: y - 2*zoom, W: 4 * zoom, H: 4 * zoom}, ink, 2*zoom)
		return
	}
	var path ui.Path
	path.MoveTo(x+2*zoom, y-2.5*zoom).CubeTo(x-2*zoom, y-6*zoom, x-6*zoom, y+2*zoom, x-2*zoom, y+3*zoom).
		QuadTo(x+2*zoom, y+4*zoom, x+3*zoom, y+zoom)
	path.MoveTo(x+3*zoom, y-4.5*zoom).LineTo(x+3*zoom, y-2*zoom).LineTo(x+.5*zoom, y-2*zoom)
	out.StrokePath(&path, zoom, ink)
}

func drawDashedOutline(out *ui.Painter, frame ui.Rect, radius, zoom float32, ink ui.Color) {
	x, y, right, bottom := frame.X, frame.Y, frame.X+frame.W, frame.Y+frame.H
	r := min(radius, frame.W/2, frame.H/2)
	var path ui.Path
	path.MoveTo(x+r, y).LineTo(right-r, y).QuadTo(right, y, right, y+r).
		LineTo(right, bottom-r).QuadTo(right, bottom, right-r, bottom).
		LineTo(x+r, bottom).QuadTo(x, bottom, x, bottom-r).
		LineTo(x, y+r).QuadTo(x, y, x+r, y).Close().Dash(0, 4*zoom, 4*zoom)
	out.StrokePath(&path, zoom, ink)
}

type structureCurve [4]ui.Point

func (p structureCurve) at(t float32) ui.Point {
	r := 1 - t
	a, b, c, d := r*r*r, 3*r*r*t, 3*r*t*t, t*t*t
	return ui.Point{X: a*p[0].X + b*p[1].X + c*p[2].X + d*p[3].X, Y: a*p[0].Y + b*p[1].Y + c*p[2].Y + d*p[3].Y}
}

func (p structureCurve) bounds() ui.Rect {
	minX, maxX, minY, maxY := p[0].X, p[0].X, p[0].Y, p[0].Y
	for _, point := range p[1:] {
		minX, maxX = min(minX, point.X), max(maxX, point.X)
		minY, maxY = min(minY, point.Y), max(maxY, point.Y)
	}
	return ui.Rect{X: minX, Y: minY, W: maxX - minX, H: maxY - minY}
}

func (s *structureViewState) edgeAnchor(edge structureEdge, side float32) (ui.Point, bool) {
	card := s.card(edge.From)
	if s.detailed() && edge.Option >= 0 {
		pose := &s.poses[edge.From]
		option := s.graph.Nodes[edge.From].Options[edge.Option]
		x, z := card.X+card.W*(side+1)/2, float32(s.zoom.Value)
		for row, top := range pose.optionTops {
			if pose.options[row] == edge.Option {
				return ui.Point{X: x, Y: card.Y + (top+structureOptionRow/2)*z}, true
			}
		}
		top := pose.optionBottom
		if option.Depth > 2 && len(pose.options) > structureMaxOptions {
			top += structureOptionRow
		}
		return ui.Point{X: x, Y: card.Y + (top+structureOptionRow/2)*z}, true
	}
	return ui.Point{X: card.X + card.W/2, Y: card.Y + card.H}, false
}

type structureRoute []structureCurve

func (r structureRoute) visible(size ui.Point) bool {
	for _, curve := range r {
		if structureVisible(curve.bounds(), size) {
			return true
		}
	}
	return false
}

func (s *structureViewState) route(edge structureEdge) structureRoute {
	source, target := s.card(edge.From), s.card(edge.To)
	fromLayer, toLayer := s.graph.Nodes[edge.From].Layer, s.graph.Nodes[edge.To].Layer
	to := ui.Point{X: target.X + target.W/2, Y: target.Y}
	z := float32(s.zoom.Value)
	cameraX, cameraY := float32(s.x.Value), float32(s.y.Value)
	// Leave over four screen pixels even at 25% zoom where a return
	// bend can project eight world pixels into the clearance band.
	clearance := 26 * z
	exitY := source.Y + source.H + clearance
	if fromLayer >= 0 {
		exitY = max(exitY, cameraY+s.graph.layerBottom[fromLayer]*z+clearance)
	}

	side := float32(1)
	if to.X < source.X+source.W/2 {
		side = -1
	}
	forward := !edge.Back && fromLayer >= 0 && toLayer > fromLayer
	outside := cameraX - 32*z
	if !forward {
		switch {
		case fromLayer < 0 && toLayer < 0:
			outside = max(source.X+source.W, target.X+target.W) + 32*z
			side = 1
		case fromLayer < 0 || toLayer < 0:
			outside = cameraX + (s.graph.reachableWidth+64)*z
			side = 1
			if fromLayer < 0 {
				side = -1
			}
		default:
			side = -1
		}
	}

	from, option := s.edgeAnchor(edge, side)
	route := make(structureRoute, 0, 5+2*len(edge.waypoints))
	appendLine := func(to ui.Point) {
		if from != to {
			route = append(route, structureCurve{from, from, to, to})
			from = to
		}
	}
	if option {
		guide := ui.Point{X: from.X + side*21*z, Y: source.Y + source.H + 11*z}
		route = append(route, structureCurve{from, {X: guide.X, Y: from.Y}, {X: guide.X, Y: (guide.Y + from.Y) / 2}, guide})
		from = guide
	}
	appendLine(ui.Point{X: from.X, Y: exitY})

	if forward {
		// Move sideways in the space between layers and pass each occupied
		// layer vertically at the virtual node's x coordinate.
		appendGap := func(to ui.Point) {
			mid := (from.Y + to.Y) / 2
			route = append(route, structureCurve{from, {X: from.X, Y: mid}, {X: to.X, Y: mid}, to})
			from = to
		}
		for i, x := range edge.waypoints {
			layer := fromLayer + i + 1
			x = cameraX + x*z
			appendGap(ui.Point{X: x, Y: cameraY + s.graph.layerTop[layer]*z - clearance})
			appendLine(ui.Point{X: x, Y: cameraY + s.graph.layerBottom[layer]*z + clearance})
		}
		appendGap(ui.Point{X: to.X, Y: to.Y - clearance})
		appendLine(to)
		return route
	}

	// Return along the exterior, or use the corridor beside detached cards.
	// Rounded bends stay within the blank bands above and below the cards.
	entryY := to.Y - clearance
	turn := min(8*z, float32(math.Abs(float64(entryY-exitY)))/2)
	if entryY < exitY {
		turn = -turn
	}
	out := ui.Point{X: outside, Y: exitY + turn}
	route = append(route, structureCurve{from, {X: (from.X + outside) / 2, Y: exitY}, {X: outside, Y: exitY}, out})
	from = out
	appendLine(ui.Point{X: outside, Y: entryY - turn})
	in := ui.Point{X: to.X, Y: entryY}
	route = append(route, structureCurve{from, {X: outside, Y: entryY}, {X: to.X, Y: entryY}, in})
	route = append(route, structureCurve{in, in, to, to})
	return route
}

func (s *structureViewState) drawConnections(out *ui.Painter, frame ui.Rect, pal palette) {
	z := float32(s.zoom.Value)
	s.drawUnreachable(out, frame, pal, z)
	ends := make(map[ui.Point]bool)
	for i, edge := range s.graph.Edges {
		alpha := float32(s.edges[i].Value)
		if edge.Kind == structureEnd {
			origin, option := s.edgeAnchor(edge, 1)
			if !ends[origin] {
				s.drawEnd(out, frame, origin, option, pal, alpha, z)
				ends[origin] = true
			}
			continue
		}
		if edge.To < 0 {
			continue
		}
		route := s.route(edge)
		if !route.visible(s.size) {
			continue
		}
		ink := pal.text.Alpha(.55 * alpha)
		if edge.From == s.selected && s.option >= 0 && edge.Option == s.option {
			ink = pal.text.Alpha(.90 * alpha)
		}
		route.draw(out, frame, edge.Kind, ink, z)
		if edge.Kind == structureCall {
			mid := route.callLabelPoint()
			out.Text(frame.X+mid.X+5*z, frame.Y+mid.Y-13*z, messages().StructureCall(), 11*z, ink)
		}
	}
}

func (r structureRoute) callLabelPoint() ui.Point {
	return r[1].at(.3)
}

func (r structureRoute) draw(out *ui.Painter, frame ui.Rect, kind string, ink ui.Color, zoom float32) {
	x, y := frame.X, frame.Y
	width := 1.5 * zoom
	var path ui.Path
	p := r[0]
	path.MoveTo(x+p[0].X, y+p[0].Y)
	for _, curve := range r {
		p = curve
		path.CubeTo(x+p[1].X, y+p[1].Y, x+p[2].X, y+p[2].Y, x+p[3].X, y+p[3].Y)
	}
	switch kind {
	case structureCall:
		path.Dash(0, 6*zoom, 4*zoom)
	case structureFallthrough:
		width = zoom
		path.Cap(ui.RoundCap).Dash(0, zoom, 4*zoom)
	}
	out.StrokePath(&path, width, ink)
	if kind == structureFallthrough {
		return
	}
	q := p.at(.95)
	angle := math.Atan2(float64(p[3].Y-q.Y), float64(p[3].X-q.X))
	x, y = x+p[3].X, y+p[3].Y
	left := [2]float32{x - 7*zoom*float32(math.Cos(angle+.49)), y - 7*zoom*float32(math.Sin(angle+.49))}
	right := [2]float32{x - 7*zoom*float32(math.Cos(angle-.49)), y - 7*zoom*float32(math.Sin(angle-.49))}
	out.StrokePolyline([][2]float32{left, {x, y}, right}, width, ink)
}

func (s *structureViewState) drawUnreachable(out *ui.Painter, frame ui.Rect, pal palette, z float32) {
	ids := s.graph.Unreachable
	if len(ids) == 0 {
		return
	}
	first := s.card(ids[0])
	bounds := ui.Rect{X: first.X - 14*z, Y: first.Y - 30*z, W: first.W + 28*z, H: first.H + 44*z}
	for _, i := range ids[1:] {
		next := s.card(i)
		right, bottom := max(bounds.X+bounds.W, next.X+next.W+14*z), max(bounds.Y+bounds.H, next.Y+next.H+14*z)
		bounds.X, bounds.Y = min(bounds.X, next.X-14*z), min(bounds.Y, next.Y-30*z)
		bounds.W, bounds.H = right-bounds.X, bottom-bounds.Y
	}
	if structureVisible(bounds, s.size) {
		bounds = offsetRect(bounds, frame.X, frame.Y)
		drawDashedOutline(out, bounds, 10*z, z, pal.text.Alpha(.20))
		count := strconv.Itoa(len(ids))
		out.Text(bounds.X+14*z, bounds.Y+8*z, messages().ProjectStructureDetached(count), 11*z, pal.speaker)
	}
}

func structureEndBox(anchor ui.Point, option bool, z float32) ui.Rect {
	badge := ui.Rect{X: anchor.X - 48*z, Y: anchor.Y + 6*z, W: 96 * z, H: 20 * z}
	if option {
		badge.X, badge.Y = anchor.X+5*z, anchor.Y-10*z
	}
	return badge
}

func (s *structureViewState) drawEnd(out *ui.Painter, frame ui.Rect, anchor ui.Point, option bool, pal palette, alpha, z float32) {
	badge := structureEndBox(anchor, option, z)
	if !structureVisible(badge, s.size) {
		return
	}
	badge = offsetRect(badge, frame.X, frame.Y)
	out.Fill(badge, popupFill(pal).Alpha(alpha), 10*z)
	out.Stroke(badge, pal.text.Alpha(.15*alpha), 10*z, z)
	ink := pal.speaker.Alpha(alpha)
	out.Fill(ui.Rect{X: badge.X + 10*z, Y: badge.Y + 7*z, W: 6 * z, H: 6 * z}, ink, z)
	out.Text(badge.X+22*z, badge.Y+2*z, messages().PaperEnd(), 11*z, ink)
}

func (s *structureViewState) renderEdgeHint(c *ui.Context, x, y float32, pal palette) {
	edge, found := s.edgeNear(ui.Point{X: x, Y: y})
	if !found {
		return
	}
	target := edge.Target
	switch edge.Kind {
	case structureJump:
		target = "-> " + target
	case structureCall:
		target = "=> " + target
	case structureFallthrough:
		target = messages().StructureFallthrough(structureNodeTitle(s.graph.Nodes[edge.To]))
	}
	label := messages().StructureEdgeTooltip(strconv.Itoa(edge.Line+1), target)
	w, _ := c.MeasureText(0, ui.Span{Text: label, Size: 11})
	w = min(w+16, max(0, s.size.X-12))
	ui.Row(c).Key("structure-edge-tooltip").Absolute().Left(max(0, min(x+12, s.size.X-w-6))).
		Top(max(0, min(y+14, s.size.Y-24))).Size(w, 23).IgnoreInput(true).
		PaddingX(8).AlignItems(ui.Center).Radius(6).Background(popupFill(pal)).Border(1, pal.text.Alpha(.12)).
		Children(func() {
			ui.Text(c, label).FontSize(11).TextColor(pal.text).SingleLine().Ellipsis("…").MinWidth(0)
		})
}

func (s *structureViewState) edgeNear(point ui.Point) (structureEdge, bool) {
	best, distance := -1, float32(25)
	for i, edge := range s.graph.Edges {
		if edge.To < 0 || edge.Line < 0 {
			continue
		}
		for _, curve := range s.route(edge) {
			bounds := curve.bounds()
			if point.X < bounds.X-5 || point.Y < bounds.Y-5 || point.X > bounds.X+bounds.W+5 || point.Y > bounds.Y+bounds.H+5 {
				continue
			}
			previous := curve[0]
			for j := 1; j <= 16; j++ {
				next := curve.at(float32(j) / 16)
				if d := structureSegmentDistance(point, previous, next); d < distance {
					best, distance = i, d
				}
				previous = next
			}
		}
	}
	if best < 0 {
		return structureEdge{}, false
	}
	return s.graph.Edges[best], true
}

func structureSegmentDistance(p, a, b ui.Point) float32 {
	x, y := b.X-a.X, b.Y-a.Y
	if length := x*x + y*y; length > 0 {
		t := max(float32(0), min(1, ((p.X-a.X)*x+(p.Y-a.Y)*y)/length))
		a.X, a.Y = a.X+t*x, a.Y+t*y
	}
	x, y = p.X-a.X, p.Y-a.Y
	return x*x + y*y
}
