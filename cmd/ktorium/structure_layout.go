package main

import (
	"cmp"
	"slices"
)

const (
	structureCardWidth = 220.0
	structureCardGap   = 76.0
)

// Layout only the component rooted at the opening. Reversing DFS back edges
// gives a DAG for ranking while leaving every drawn arrow in source direction.
func (g *structureGraph) layout() {
	count := len(g.Nodes)
	outgoing := make([][]int, count)
	for i, edge := range g.Edges {
		if edge.To >= 0 && !edge.inactive {
			outgoing[edge.From] = append(outgoing[edge.From], i)
		}
	}
	visitState := make([]uint8, count)
	var visit func(int)
	visit = func(node int) {
		visitState[node] = 1
		for _, index := range outgoing[node] {
			edge := &g.Edges[index]
			switch visitState[edge.To] {
			case 0:
				visit(edge.To)
			case 1:
				edge.Back = true
			}
		}
		visitState[node] = 2
	}
	visit(0)

	forward, backward := make([][]int, count), make([][]int, count)
	for _, edge := range g.Edges {
		from, to := edge.From, edge.To
		if edge.inactive || to < 0 || to == from || visitState[from] == 0 || visitState[to] == 0 {
			continue
		}
		if edge.Back {
			from, to = to, from
		}
		forward[from] = append(forward[from], to)
		backward[to] = append(backward[to], from)
	}

	in := make([]int, count)
	var queue []int
	for i := range g.Nodes {
		in[i] = len(backward[i])
		if visitState[i] != 0 && in[i] == 0 {
			queue = append(queue, i)
		}
	}
	layerCount := 1
	for i := 0; i < len(queue); i++ {
		from := queue[i]
		for _, to := range forward[from] {
			n := &g.Nodes[to]
			n.Layer = max(n.Layer, g.Nodes[from].Layer+1)
			layerCount = max(layerCount, n.Layer+1)
			in[to]--
			if in[to] == 0 {
				queue = append(queue, to)
			}
		}
	}

	layers := make([][]int, layerCount)
	var detachedGhosts []int
	for i := range g.Nodes {
		n := &g.Nodes[i]
		if visitState[i] != 0 {
			layers[n.Layer] = append(layers[n.Layer], i)
		} else {
			n.Layer = -1
			if n.isReference() {
				detachedGhosts = append(detachedGhosts, i)
			} else {
				n.Unreachable = true
				g.Unreachable = append(g.Unreachable, i)
			}
		}
	}
	// Subdivide long edges before the barycenter sweeps so each layer can
	// reserve a lane for the edge and order it alongside the cards.
	type virtualNode struct{ edge, waypoint int }
	var virtual []virtualNode
	connect := func(from, to int) {
		forward[from] = append(forward[from], to)
		backward[to] = append(backward[to], from)
	}
	forward, backward = make([][]int, count), make([][]int, count)
	for i := range g.Edges {
		edge := &g.Edges[i]
		if edge.To < 0 || edge.Back {
			continue
		}
		from, to := g.Nodes[edge.From].Layer, g.Nodes[edge.To].Layer
		if from < 0 || to <= from {
			continue
		}
		previous := edge.From
		for layer := from + 1; layer < to; layer++ {
			id := count + len(virtual)
			layers[layer] = append(layers[layer], id)
			virtual = append(virtual, virtualNode{i, len(edge.waypoints)})
			edge.waypoints = append(edge.waypoints, 0)
			forward, backward = append(forward, nil), append(backward, nil)
			connect(previous, id)
			previous = id
		}
		connect(previous, edge.To)
	}
	orderStructureLayers(layers, forward, backward)

	gap := func(a, b int) float64 {
		switch {
		case a < count && b < count:
			return structureCardGap
		case a >= count && b >= count:
			return 18
		default:
			return structureCardGap / 2
		}
	}
	layerWidths := make([]float64, len(layers))
	var width, y float64
	for rank, layer := range layers {
		for i, id := range layer {
			if i > 0 {
				layerWidths[rank] += gap(layer[i-1], id)
			}
			if id < count {
				layerWidths[rank] += structureCardWidth
			}
		}
		width = max(width, layerWidths[rank])
	}
	g.reachableWidth = float32(width)
	g.layerBottom = make([]float32, len(layers))
	g.layerTop = make([]float32, len(layers))
	for rank, layer := range layers {
		x := (width - layerWidths[rank]) / 2
		rowHeight := 0.0
		for i, id := range layer {
			if i > 0 {
				x += gap(layer[i-1], id)
			}
			if id >= count {
				v := virtual[id-count]
				g.Edges[v.edge].waypoints[v.waypoint] = float32(x)
				continue
			}
			n := &g.Nodes[id]
			n.X, n.Y = x, y
			x += structureCardWidth
			rowHeight = max(rowHeight, structureNodeHeight(*n))
		}
		g.layerTop[rank] = float32(y)
		g.layerBottom[rank] = float32(y + rowHeight)
		y += rowHeight + 116
	}

	y = 38
	for _, id := range g.Unreachable {
		n := &g.Nodes[id]
		n.X, n.Y = width+128, y
		y += structureNodeHeight(*n) + 60
	}
	for _, id := range detachedGhosts {
		n := &g.Nodes[id]
		n.X, n.Y = width+128, y
		y += 98
	}
	for i := range g.Edges {
		edge := &g.Edges[i]
		if edge.To >= 0 && g.Nodes[edge.To].Y <= g.Nodes[edge.From].Y {
			edge.Back = true
		}
	}
}

func structureNodeHeight(n structureNode) float64 {
	if n.isReference() {
		return 50
	}
	count := 0
	loops := make(map[int]bool)
	for _, option := range n.Options {
		if option.Depth <= 2 {
			count++
			if count <= 6 && option.Loop != 0 {
				loops[option.Loop] = true
			}
		}
	}
	height := 72.0 + 23*float64(min(count, 6)) + 18*float64(len(loops))
	if count > 6 {
		height += 20
	}
	if n.Nested {
		height += 20
	}
	return height
}

func orderStructureLayers(layers [][]int, forward, backward [][]int) {
	positions := make([]float64, len(forward))
	weights := make([]float64, len(forward))
	update := func(layer []int) {
		for i, id := range layer {
			positions[id] = float64(i) - float64(len(layer)-1)/2
		}
	}
	reorder := func(layer []int, adjacent [][]int) {
		for _, id := range layer {
			neighbors := adjacent[id]
			weights[id] = positions[id]
			if len(neighbors) == 0 {
				continue
			}
			sum := 0.0
			for _, neighbor := range neighbors {
				sum += positions[neighbor]
			}
			weights[id] = sum / float64(len(neighbors))
		}
		slices.SortStableFunc(layer, func(a, b int) int {
			return cmp.Or(cmp.Compare(weights[a], weights[b]), cmp.Compare(a, b))
		})
		update(layer)
	}
	for _, layer := range layers {
		update(layer)
	}
	for i := 1; i < len(layers); i++ {
		reorder(layers[i], backward)
	}
	for i := len(layers) - 2; i > 0; i-- {
		reorder(layers[i], forward)
	}
}
