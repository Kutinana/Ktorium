package main

import (
	"slices"
	"strings"
	"testing"

	ktory "ktorium"
	"ktorium/internal/preview"
	"ktorium/internal/project"
)

func TestStructureGraphTransfersAndChoices(t *testing.T) {
	source := ": Opening\n#choice.loop\n  * [Take the road] -> Road\n  + [Ask]\n    => Advice // comment\n  * [Leave] -> break\n  * [Missing] -> Gone\n  * [Stop] -> end\n-> end\n=== Road ===\n  : First mile\n=== Advice ===\n  : Keep going\n  -> return\n=== Unused ===\n  : Alone"
	graph := buildStructureGraph(source)
	if len(graph.Nodes) != 5 {
		t.Fatalf("nodes = %+v", graph.Nodes)
	}
	n := graph.Nodes[0]
	if !n.Opening || n.Beats != 1 || n.Summary != "Opening" || len(n.Options) != 5 {
		t.Fatalf("opening = %+v", n)
	}
	for _, option := range n.Options {
		if option.Loop != 2 || option.Depth != 1 {
			t.Errorf("option = %+v", option)
		}
	}
	if !n.Options[1].Repeat || !n.Options[2].Break || n.Options[2].Text != "Leave" {
		t.Fatalf("choice metadata = %+v", n.Options)
	}
	assertStructureEdge(t, graph, 0, 1, 2, 0, structureJump)
	assertStructureEdge(t, graph, 0, 2, 4, 1, structureCall)
	assertStructureEdge(t, graph, 0, 4, 6, 3, structureJump)
	assertStructureEdge(t, graph, 0, -1, 7, 4, structureEnd)
	assertStructureEdge(t, graph, 0, -1, 8, -1, structureEnd)
	assertStructureEdge(t, graph, 1, -1, 10, -1, structureEnd)
	if !graph.Nodes[4].Missing || graph.Nodes[4].Name != "Gone" || !slices.Equal(graph.Unreachable, []int{3}) {
		t.Fatalf("missing and unreachable = %+v / %v", graph.Nodes[4], graph.Unreachable)
	}
}

func TestStructureGraphResolvesExternalTargetsWithoutImportingFlow(t *testing.T) {
	const opening, sibling, other = "opening.ktr", "chapters/later.ktr", "chapters/other.ktr"
	source := ": Opening\n=> Advice\n-> Finale\n-> Ambiguous\n-> Missing\n=== Local ===\n  : Local"
	editor := ktory.NewEditor(source)
	symbols := project.NewSymbols([]project.FileSymbols{
		project.CollectSymbols(opening, editor),
		project.CollectSymbols(sibling, ktory.NewEditor("=== Advice ===\n  -> Local\n=== Finale ===\n  : End\n=== Ambiguous ===")),
		project.CollectSymbols(other, ktory.NewEditor("=== Ambiguous ===\n  : Duplicate")),
	})
	g := buildStructureGraphInProject(editor, opening, symbols)
	if len(g.Nodes) != 6 || !slices.Equal(g.Unreachable, []int{1}) {
		t.Fatalf("graph imported foreign control flow or marked external cards unreachable: %+v", g.Nodes)
	}
	for i, line := range []int{0, 2} {
		node := g.Nodes[2+i]
		if node.Missing || node.Unreachable || node.External != (project.Location{Path: sibling, Line: line}) {
			t.Fatalf("external card = %+v", node)
		}
	}
	assertStructureEdge(t, g, 0, 2, 1, -1, structureCall)
	if edge := assertStructureEdge(t, g, 0, 3, 2, -1, structureJump); edge.inactive {
		t.Fatal("possible return from an external call hid the caller's next jump")
	}
	if !g.Nodes[4].Missing || !g.Nodes[5].Missing || g.referenceNodes[3] != 4 || g.referenceNodes[4] != 5 {
		t.Fatalf("unresolved reference cards = %+v / %+v", g.Nodes[4:], g.referenceNodes)
	}
}

func TestStructureReferenceLabelsFollowCoreDiagnostics(t *testing.T) {
	a, tt := openTestLab(t, ": Opening\n=> Ambiguous\n-> Gone", 940)
	a.openStructureView()
	tt.Frame()
	missing := messages().StructureMissing("Gone")
	ambiguous := messages().ProjectAmbiguousSection("Ambiguous")
	if !tt.HasText("Gone") || !tt.HasText("Ambiguous") || tt.HasText(missing) || tt.HasText(ambiguous) {
		t.Fatalf("projection assigned errors before analysis: %v", tt.Texts())
	}
	a.diagnostics.issues = []coreError{
		{Line: 2, Code: preview.AmbiguousSection, Severity: 1, Params: preview.ErrorParams{Target: "Ambiguous", Action: "call"}},
		{Line: 3, Code: preview.MissingSection, Severity: 1, Params: preview.ErrorParams{Target: "Gone", Action: "jump"}},
	}
	a.diagnostics.available, a.diagnostics.complete, a.diagnostics.changed = true, true, true
	tt.Frame()
	if !tt.HasText(missing) || !tt.HasText(ambiguous) {
		t.Fatalf("Core errors did not label reference cards: %v", tt.Texts())
	}
}

func TestStructureGraphRootFlowMatchesEmbeddedCore(t *testing.T) {
	client := realCoreClient(t)
	for _, test := range []struct {
		name, opening, end string
		visited            []string
		from               int
	}{
		{"default root skips definitions", ": Opening", "", []string{"Opening", "Tail"}, 0},
		{"natural end after call", "=> A\n: Caller", "", []string{"First", "Tail"}, 1},
		{"explicit end after call", "=> A\n: Caller", "\n  -> end", []string{"First", "Tail"}, 1},
		{"explicit return", "=> A\n: Caller", "\n  -> return", []string{"First", "Caller", "Tail"}, 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			source := test.opening + "\n=== A ===\n  : First" + test.end + "\n=== B ===\n  : Second\n: Tail"
			req := coreRequest{Text: source, TargetLine: 1, ExtraSteps: 8, ChoicePath: []int{}}
			if !client.submit(req) {
				t.Fatal("Core did not accept request")
			}
			reply := waitCoreReply(t, client)
			var visited []string
			for _, item := range reply.Items {
				visited = append(visited, item.Text)
			}
			if !reply.OK || !reply.Ended || !slices.Equal(visited, test.visited) {
				t.Fatalf("Core visited %v, want %v, error %+v", visited, test.visited, reply.Error)
			}
			graph := buildStructureGraph(source)
			if !graph.Nodes[3].Continuation || graph.nodeAtLine(strings.Count(source, "\n")) != 3 || !graph.Nodes[2].Unreachable {
				t.Fatalf("root continuation and named definitions = %+v", graph.Nodes)
			}
			found := false
			for _, edge := range graph.Edges {
				if edge.Kind == structureFallthrough && !edge.inactive && !graph.Nodes[edge.From].Unreachable {
					if edge.To != 3 || edge.From != test.from {
						t.Fatalf("unexpected fallthrough: %+v", edge)
					}
					found = true
				}
			}
			if !found {
				t.Fatalf("no fallthrough from %d: %+v", test.from, graph.Edges)
			}
		})
	}
}

func TestStructureGraphLayersDuplicatesAndCollapsedOptions(t *testing.T) {
	source := strings.Join([]string{
		"// heading",
		"=== A ===",
		"  #choice",
		"    * [Visit B]",
		"      #choice",
		"        * [Inner]",
		"          #choice.loop",
		"            + [Deep search] -> B",
		"    * [Visit C] -> C",
		"  -> end",
		"=== B ===",
		"  -> C",
		"=== C ===",
		"  -> A",
		"=== b ===",
		"  : Duplicate",
		"=== D ===",
		"  -> B",
	}, "\n")
	graph := buildStructureGraph(source)
	a, b, c := graph.Nodes[0], graph.Nodes[1], graph.Nodes[2]
	if !a.Start || a.Opening || a.Layer != 0 || a.Y != 0 || b.Layer != 1 || c.Layer != 2 || c.Y <= b.Y || b.Y <= a.Y {
		t.Fatalf("layers = %+v", graph.Nodes)
	}
	if !a.Nested || len(a.Options) != 4 || !a.Options[2].Nested || a.Options[2].Text != "Deep search" || a.Options[2].Depth != 3 {
		t.Fatalf("nested choices = %+v", a.Options)
	}
	assertStructureEdge(t, graph, 0, 1, 7, 2, structureJump)
	if edge := assertStructureEdge(t, graph, 2, 0, 13, -1, structureJump); !edge.Back {
		t.Fatalf("cycle edge was not routed backwards: %+v", edge)
	}
	duplicate, detached := graph.Nodes[3], graph.Nodes[4]
	if duplicate.Name != "b" || !slices.Equal(graph.Unreachable, []int{3, 4}) ||
		duplicate.X <= max(a.X, b.X, c.X) || detached.X != duplicate.X || detached.Y <= duplicate.Y {
		t.Fatalf("unreachable layout = %+v / %v", graph.Nodes, graph.Unreachable)
	}
}

func TestStructureGraphExcludesTransfersAfterUnconditionalFlow(t *testing.T) {
	graph := buildStructureGraph(": Opening\n-> end\n-> Later\n=== Later ===\n  : Unreachable")
	edge := assertStructureEdge(t, graph, 0, 1, 2, -1, structureJump)
	if !edge.inactive || !graph.Nodes[1].Unreachable {
		t.Fatalf("edge and node = %+v / %+v", edge, graph.Nodes[1])
	}
}

func assertStructureEdge(t *testing.T, g structureGraph, from, to, line, option int, kind string) structureEdge {
	t.Helper()
	for _, edge := range g.Edges {
		if edge.From == from && edge.To == to && edge.Line == line && edge.Option == option && edge.Kind == kind {
			return edge
		}
	}
	t.Fatalf("no %s from %d to %d at line %d option %d in %+v", kind, from, to, line, option, g.Edges)
	return structureEdge{}
}

func TestStructureRoutesAvoidNonEndpointCards(t *testing.T) {
	const script = `: 开篇
#choice.loop
  + [走小路] -> 岔路
  * [离开] -> break
-> 码头
=== 岔路 ===
  #choice
    * [往仓库] -> 仓库
    * [往灯塔] -> 灯塔
  -> end
=== 仓库 ===
  -> 码头
=== 灯塔 ===
  -> 码头
=== 码头 ===
  -> ROOT
=== 未达 ===
  -> 灯塔`
	s := structureViewState{selected: -1}
	s.rebuild(ktory.NewEditor(script))
	jump := assertStructureEdge(t, s.graph, 0, 4, 4, -1, structureJump)
	if len(jump.waypoints) != 2 {
		t.Fatalf("opening jump does not reserve a route across two layers: %+v", jump)
	}
	if edge := assertStructureEdge(t, s.graph, 4, 0, 15, -1, structureJump); !edge.Back {
		t.Fatalf("return to opening is not a back edge: %+v", edge)
	}
	for _, zoom := range []float64{1, .60, .59, .25} {
		s.zoom.Snap(zoom)
		for _, edge := range s.graph.Edges {
			if edge.To < 0 {
				continue
			}
			for _, curve := range s.route(edge) {
				for i := 0; i <= 256; i++ {
					p := curve.at(float32(i) / 256)
					for card := range s.graph.Nodes {
						if card == edge.From || card == edge.To {
							continue
						}
						box := s.card(card)
						box.X, box.Y, box.W, box.H = box.X-4, box.Y-4, box.W+8, box.H+8
						if box.Contains(p.X, p.Y) {
							t.Fatalf("edge %d -> %d enters card %d at %+v (scale %v)", edge.From, edge.To, card, p, zoom)
						}
					}
				}
			}
		}
	}
}
