package main

import (
	"strings"
	"unicode"

	ktory "ktorium"
	"ktorium/internal/project"
)

const (
	structureJump        = "jump"
	structureCall        = "call"
	structureFallthrough = "fallthrough"
	structureEnd         = "end"
)

type structureNode struct {
	Name, Summary                         string
	Line, EndLine, Beats, Layer           int
	Start, Opening, Continuation, Missing bool
	Unreachable, Nested                   bool
	External                              project.Location
	X, Y                                  float64
	Options                               []structureOption
}

func (n structureNode) isReference() bool {
	return n.Missing || n.External.Path != ""
}

type structureOption struct {
	Text                  string
	Line, Loop, Depth     int
	Repeat, Break, Nested bool
	parent                int
}

type structureEdge struct {
	From, To, Line, Option int
	Kind, Target           string
	Back                   bool
	inactive               bool
	waypoints              []float32
}

type structureGraph struct {
	Nodes                 []structureNode
	Edges                 []structureEdge
	Unreachable           []int
	lineNodes             []int
	referenceNodes        map[int]int // Transfer line to card for a reference without a local destination.
	layerTop, layerBottom []float32
	reachableWidth        float32
}

func (g structureGraph) nodeAtLine(line int) int {
	if len(g.lineNodes) == 0 || len(g.Nodes) == 0 {
		return -1
	}
	return g.lineNodes[min(max(line, 0), len(g.lineNodes)-1)]
}

type structureTransfer struct {
	kind             ktory.Kind
	target           string
	line, to, option int
	external         bool
}

func buildStructureGraph(source string) structureGraph {
	return buildStructureGraphForEditor(ktory.NewEditor(source))
}

func buildStructureGraphForEditor(editor *ktory.Editor) structureGraph {
	return buildStructureGraphInProject(editor, "", nil)
}

// The graph shows the active manuscript. Other manuscripts contribute target
// cards and locations without contributing their control flow.
func buildStructureGraphInProject(editor *ktory.Editor, path string, symbols *project.Symbols) structureGraph {
	source, lines := editor.SourceText(), editor.Script.Lines
	var g structureGraph
	g.lineNodes = make([]int, len(lines))
	section := -1
	for i, line := range lines {
		root := line.SectionStart < 0 && structureStep(line)
		switch {
		case line.Kind == ktory.Section:
			g.addNode(structureNode{Name: line.Section, Line: i})
			section = i
		case root && (len(g.Nodes) == 0 || g.Nodes[len(g.Nodes)-1].Line == section):
			g.addNode(structureNode{Line: i, Opening: section < 0, Continuation: section >= 0})
		}
		g.lineNodes[i] = max(0, len(g.Nodes)-1)
	}
	if len(g.Nodes) == 0 {
		return g
	}
	g.Nodes[len(g.Nodes)-1].EndLine = len(lines)
	g.Nodes[0].Start = !g.Nodes[0].Opening && !g.Nodes[0].Continuation

	for i, line := range lines {
		if !line.IsBeat() {
			continue
		}
		n := &g.Nodes[g.lineNodes[i]]
		n.Beats++
		if n.Summary == "" {
			n.Summary = structureSummary(editor.DialoguePreviewText(i))
		}
	}
	choices, owners := editor.SourceChoices()
	options := make(map[int]int, len(choices))
	for _, choice := range choices {
		node := g.lineNodes[choice.Line]
		n := &g.Nodes[node]
		parent := -1
		if choice.Parent >= 0 && g.lineNodes[choice.Parent] == node {
			parent = options[choice.Parent]
		}
		options[choice.Line] = len(n.Options)
		n.Options = append(n.Options, structureOption{Text: choice.Text, Line: choice.Line, Loop: choice.Loop,
			Depth: choice.Depth, Repeat: choice.Repeat, Nested: choice.Depth > 2, parent: parent})
		n.Nested = n.Nested || choice.Depth > 2
	}

	names := make(map[string]int)
	nextRoot := make([]int, len(g.Nodes))
	root := -1
	for i := len(g.Nodes) - 1; i >= 0; i-- {
		n := &g.Nodes[i]
		nextRoot[i] = root
		if n.Opening || n.Continuation {
			root = i
		}
	}
	if root >= 0 {
		names["ROOT"] = root
	}
	for i := range g.Nodes {
		n := &g.Nodes[i]
		if n.Opening || n.Continuation {
			continue
		}
		name := structureSectionKey(n.Name)
		if name == "ROOT" {
			continue // This reserved name always resolves to Core's root block.
		}
		if _, exists := names[name]; !exists {
			names[name] = i
		}
	}

	nodeCount := len(g.Nodes)
	transfers := make([][]structureTransfer, nodeCount)
	callers := make([][]int, nodeCount)
	for i, line := range lines {
		var transfer ktory.OptionTransfer
		switch line.Kind {
		case ktory.EndJump, ktory.Return, ktory.Break:
			transfer = ktory.OptionTransfer{Kind: line.Kind, Target: strings.ToLower(source[line.BodyStart:line.BodyEnd])}
		default:
			transfer = ktory.TransferTarget(source, line)
		}
		if transfer.Kind == ktory.Unknown || transfer.Target == "" {
			continue
		}
		from := g.lineNodes[i]
		option := -1
		if owner := owners[i]; owner >= 0 && g.lineNodes[owner] == from {
			option = options[owner]
		}
		to := -1
		if transfer.Kind == ktory.Jump || transfer.Kind == ktory.Call {
			name := structureSectionKey(transfer.Target)
			if target, ok := names[name]; ok {
				to = target
			} else if name != "ROOT" {
				to = len(g.Nodes)
				names[name] = to
				node := structureNode{Name: transfer.Target, Missing: true, Line: -1}
				location, status := symbols.ResolveSection(path, transfer.Target)
				if status == project.Resolved && location.Path != "" && location.Path != path {
					node.External, node.Missing = location, false
				}
				g.Nodes = append(g.Nodes, node)
			}
			if to >= nodeCount && g.Nodes[to].Missing {
				if g.referenceNodes == nil {
					g.referenceNodes = make(map[int]int)
				}
				g.referenceNodes[i] = to
			}
			if transfer.Kind == ktory.Call && to >= 0 && to < nodeCount {
				callers[to] = append(callers[to], from)
			}
		}
		if transfer.Kind == ktory.Break && option >= 0 {
			g.Nodes[from].Options[option].Break = true
		}
		external := to >= nodeCount && g.Nodes[to].External.Path != ""
		transfers[from] = append(transfers[from], structureTransfer{transfer.Kind, transfer.Target, i, to, option, external})
	}

	// Compute which calls may resume. Explicit returns preserve the caller;
	// reaching the end of a named section clears the stack even after a call.
	// A choice can be skipped by Core when it offers no selectable options.
	returns := make([]bool, nodeCount)
	pending := make([]int, nodeCount)
	for i, n := range g.Nodes[:nodeCount] {
		pending[i] = i
		if (n.Opening || n.Continuation) && nextRoot[i] >= 0 {
			callers[nextRoot[i]] = append(callers[nextRoot[i]], i)
		}
	}
	for len(pending) > 0 {
		i := pending[len(pending)-1]
		pending = pending[:len(pending)-1]
		if returns[i] {
			continue
		}
		n := g.Nodes[i]
		exits, next := scanStructureTransfers(n.Options, transfers[i], returns, nil)
		if exits || next && (n.Opening || n.Continuation) && nextRoot[i] >= 0 && returns[nextRoot[i]] {
			returns[i] = true
			pending = append(pending, callers[i]...)
		}
	}
	for i, n := range g.Nodes[:nodeCount] {
		_, next := scanStructureTransfers(n.Options, transfers[i], returns, func(t structureTransfer, active bool) {
			g.addTransfer(i, t, nextRoot[i], active)
		})
		if next {
			line := n.Line
			for j := n.EndLine - 1; j > n.Line; j-- {
				if structureStep(lines[j]) {
					line = j
					break
				}
			}
			kind := structureEnd
			if nextRoot[i] >= 0 {
				kind = structureFallthrough
			}
			g.Edges = append(g.Edges, structureEdge{From: i, To: nextRoot[i], Line: line, Option: -1, Kind: kind})
		}
	}
	g.layout()
	return g
}

func (g *structureGraph) addNode(n structureNode) {
	if len(g.Nodes) != 0 {
		g.Nodes[len(g.Nodes)-1].EndLine = n.Line
	}
	g.Nodes = append(g.Nodes, n)
}

func structureStep(line ktory.Line) bool {
	return line.IsBeat() || line.IsTransfer() || line.Kind == ktory.Command || line.Kind == ktory.Option
}

func structureSummary(text string) string {
	text = strings.TrimSpace(text)
	if end := strings.IndexAny(text, "\r\n"); end >= 0 {
		text = text[:end]
	}
	// Keep a full stop in run-together identifiers or decimals.
	for i, r := range text {
		switch r {
		case '\u3002', '\uff01', '\uff1f':
			return text[:i+3]
		case '.', '!', '?':
			if tail := text[i+1:]; tail == "" || strings.TrimLeftFunc(tail, unicode.IsSpace) != tail {
				return text[:i+1]
			}
		}
	}
	return text
}

func structureSectionKey(name string) string {
	return project.SectionKey(name)
}

func scanStructureTransfers(options []structureOption, transfers []structureTransfer, returns []bool, visit func(structureTransfer, bool)) (exits, next bool) {
	stopped := make(map[int]bool)
	for _, t := range transfers {
		active := !stopped[-1]
		for option := t.option; active && option >= 0; option = options[option].parent {
			active = !stopped[option]
		}
		if visit != nil {
			visit(t, active)
		}
		if !active {
			continue
		}
		switch t.kind {
		case ktory.Return:
			exits = true
		case ktory.Call:
			// An external call might return to this file. Keep the local
			// continuation available without assuming the sibling's behavior.
			if t.external || t.to >= 0 && t.to < len(returns) && returns[t.to] {
				continue
			}
		}
		stopped[t.option] = true
	}
	return exits, !stopped[-1]
}

func (g *structureGraph) addTransfer(from int, t structureTransfer, nextRoot int, active bool) {
	edge := structureEdge{From: from, To: t.to, Line: t.line, Option: t.option, Target: t.target, inactive: !active}
	switch t.kind {
	case ktory.Jump:
		edge.Kind = structureJump
	case ktory.Call:
		edge.Kind = structureCall
	case ktory.EndJump:
		edge.Kind = structureEnd
	default:
		return
	}
	if edge.Kind == structureJump && edge.To < 0 {
		edge.Kind = structureEnd // Empty Core root.
	}
	g.Edges = append(g.Edges, edge)
	n := g.Nodes[from]
	if t.kind == ktory.EndJump && nextRoot >= 0 && !n.Opening && !n.Continuation {
		edge.To, edge.Kind = nextRoot, structureFallthrough
		g.Edges = append(g.Edges, edge)
	}
}
