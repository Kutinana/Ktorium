package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
)

const benchmarkViewport = 960

// Showing or hiding the project files animates the manuscript width for
// several frames; each of those frames must stay as cheap as a divider drag.
func BenchmarkPhosphorescenceProjectToggle(b *testing.B) {
	source, err := os.ReadFile(filepath.Join("..", "..", "samples", "phosphorescence", "phosphorescence.ktr"))
	if err != nil {
		b.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		mode ktory.Mode
	}{{"Script", ktory.ScriptMode}, {"Writing", ktory.Writing}} {
		b.Run(tc.name, func(b *testing.B) {
			a, tester := openTestLab(b, string(source), 1534)
			b.Cleanup(a.closePreview)
			a.requestProjectPath(filepath.Dir(a.doc.Path))
			a.setMode(tc.mode)
			tester.Advance(3 * time.Second)
			var elapsed, slowest time.Duration
			frames := 0
			b.ReportAllocs()
			for b.Loop() {
				a.toggleProjectFiles()
				for range 40 {
					start := time.Now()
					tester.Advance(time.Second / 60)
					duration := time.Since(start)
					elapsed += duration
					slowest = max(slowest, duration)
					frames++
				}
			}
			b.ReportMetric(float64(elapsed.Nanoseconds())/float64(frames), "ns/frame")
			b.ReportMetric(float64(slowest.Nanoseconds()), "max-ns/frame")
		})
	}
}

func BenchmarkPhosphorescenceDividerDrag(b *testing.B) {
	source, err := os.ReadFile(filepath.Join("..", "..", "samples", "phosphorescence", "phosphorescence.ktr"))
	if err != nil {
		b.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		mode ktory.Mode
	}{{"Script", ktory.ScriptMode}, {"Writing", ktory.Writing}} {
		b.Run(tc.name, func(b *testing.B) {
			a, tester := openTestLab(b, string(source), 1534)
			b.Cleanup(a.closePreview)
			a.requestProjectPath(filepath.Dir(a.doc.Path))
			if a.projectSidebarWidth() == 0 {
				b.Fatal("project sidebar not shown")
			}
			a.setMode(tc.mode)
			e := a.doc.Editor
			for _, block := range slices.Backward(e.Blocks) {
				if block.Line.IsBeat() && !block.Draft {
					e.SetCursor(previewBlockStart(block), false)
					break
				}
			}
			req := coreRequestAt(e)
			req.ID, req.Locale, req.SecondaryLocale = 1, new("zh"), new("ja")
			run, closeTransport := benchmarkCoreRoundTrip(b, coreWASM)
			reply, err := run(req)
			closeTransport()
			if err != nil || !reply.OK || len(reply.Items) < 20 {
				b.Fatalf("cannot prepare preview history: %v, %+v", err, reply.Error)
			}
			if a.previewSession.client != nil {
				a.previewSession.client.close()
			}
			a.previewSession = previewSession{started: true, observed: true, base: coreRequestAt(e), anchor: previewAnchorAt(e), cursor: e.Cursor}
			a.preview.request = req
			a.preview.apply(reply)
			tester.Advance(3 * time.Second)
			const frames = 60
			x, y := a.projectSidebarWidth()+a.editorWidth+.5, float32(340)
			initial := a.editorWidth
			tester.Press(x, y)
			var elapsed, slowest time.Duration
			b.ReportAllocs()
			for b.Loop() {
				for frame := 1; frame <= frames; frame++ {
					// Sweep through both narrower and wider manuscript widths.
					offset := frame * 8
					switch {
					case frame <= 15:
						offset = -offset
					case frame <= 45:
						offset -= 240
					default:
						offset = 480 - offset
					}
					start := time.Now()
					tester.Move(x+float32(offset), y)
					duration := time.Since(start)
					elapsed += duration
					slowest = max(slowest, duration)
					if frame == 45 && a.editorWidth < initial+110 {
						b.Fatalf("drag did not reach the expected width: %.1f", a.editorWidth)
					}
				}
			}
			tester.Release(x, y)
			b.ReportMetric(float64(elapsed.Nanoseconds())/float64(b.N*frames), "ns/frame")
			b.ReportMetric(float64(slowest.Nanoseconds()), "max-ns/frame")
		})
	}
}

func benchmarkScript(tb testing.TB, lines int) string {
	tb.Helper()
	path := filepath.Join("..", "..", "testdata", "benchmarks", strconv.Itoa(lines)+".ktr")
	raw, err := os.ReadFile(path)
	if err != nil {
		tb.Fatal(err)
	}
	source := string(raw)
	if got := strings.Count(source, "\n") + 1; got != lines {
		tb.Fatalf("%s has %d lines, want %d", path, got, lines)
	}
	return source
}

func benchmarkScripts(b *testing.B, run func(b *testing.B, source string)) {
	for _, lines := range []int{5000, 10000} {
		b.Run(fmt.Sprintf("%dLines", lines), func(b *testing.B) {
			b.ReportAllocs()
			run(b, benchmarkScript(b, lines))
		})
	}
}

func BenchmarkEditorIdleFrame(b *testing.B) {
	benchmarkScripts(b, func(b *testing.B, source string) {
		a, tester := openTestLab(b, source, benchmarkViewport)
		tester.Advance(3 * time.Second)
		if !a.paper.caretVisible {
			b.Fatal("idle manuscript has no visible caret")
		}
		if tester.Now().Sub(a.paper.lastFrame) > 50*time.Millisecond {
			b.Fatal("the idle caret stopped requesting frames during warmup")
		}
		lastFrame := a.paper.lastFrame
		frames := 0
		for b.Loop() {
			tester.Advance(16 * time.Millisecond)
			if a.paper.lastFrame != lastFrame {
				frames++
				lastFrame = a.paper.lastFrame
			}
		}
		b.ReportMetric(float64(frames)/float64(b.N), "frames/op")
		if frames > 0 {
			b.ReportMetric(float64(b.Elapsed().Nanoseconds())/float64(frames), "ns/frame")
		}
	})
}

func TestEditorIdleFrameAllocations(t *testing.T) {
	for _, lines := range []int{5000, 10000} {
		t.Run(strconv.Itoa(lines), func(t *testing.T) {
			a, tester := openTestLab(t, benchmarkScript(t, lines), benchmarkViewport)
			tester.Advance(3 * time.Second)
			frames := 0
			allocations := testing.AllocsPerRun(3, func() {
				frames = 0
				for range 125 {
					before := a.paper.lastFrame
					tester.Advance(16 * time.Millisecond)
					if a.paper.lastFrame.After(before) {
						frames++
					}
				}
			})
			if frames == 0 || allocations > 85*float64(frames) {
				t.Fatalf("%.0f allocations across %d painted frames", allocations, frames)
			}
			t.Logf("%.2f allocations per painted frame (%d frames)", allocations/float64(frames), frames)
		})
	}
}

func BenchmarkEditorMoveCursor(b *testing.B) {
	benchmarkScripts(b, func(b *testing.B, source string) {
		a, tester := openTestLab(b, source, benchmarkViewport)
		tester.SetPreferences(ui.Preferences{ReduceMotion: true})
		// Start inside the first section's dialogue, where two ordinary
		// manuscript rows are adjacent and both fit in the viewport width.
		var start ktory.Position
		for _, block := range a.doc.Editor.Blocks {
			if block.LineIndex == 20 {
				start = ktory.Position{Block: block.ID, Field: ktory.BodyField}
				break
			}
		}
		if start.Block == 0 {
			b.Fatal("fixture dialogue row is missing")
		}
		a.doc.Editor.SetCursor(start, false)
		tester.Frame()
		first := a.doc.Editor.Cursor
		tester.Key(0, ui.KeyDown)
		second := a.doc.Editor.Cursor
		if first.Field != ktory.BodyField || second.Field != ktory.BodyField || second.Block == first.Block {
			b.Fatalf("Down moved from %+v to %+v, want adjacent body fields", first, second)
		}
		tester.Key(0, ui.KeyUp)
		if got := a.doc.Editor.Cursor; got != first {
			b.Fatalf("Up from %+v moved to %+v, want %+v", second, got, first)
		}

		key := ui.KeyDown
		for b.Loop() {
			tester.Key(0, key)
			if key == ui.KeyDown {
				key = ui.KeyUp
			} else {
				key = ui.KeyDown
			}
		}
		want := first
		if key == ui.KeyUp {
			want = second
		}
		if a.doc.Editor.Cursor != want || a.doc.Editor.Text != source {
			b.Fatal("the cursor did not alternate between manuscript rows")
		}
	})
}

func BenchmarkEditorType(b *testing.B) {
	benchmarkScripts(b, func(b *testing.B, source string) {
		a, tester := openTestLab(b, source, benchmarkViewport)
		tester.SetPreferences(ui.Preferences{ReduceMotion: true})
		// Undo one merged typing run outside the measurement to keep the
		// edited line and the undo history from growing with b.N.
		typed := 0
		for b.Loop() {
			if typed == 32 {
				b.StopTimer()
				if !a.doc.Editor.Undo() || a.doc.Editor.Text != source {
					b.Fatal("typing run did not undo to the initial manuscript")
				}
				tester.Frame()
				typed = 0
				b.StartTimer()
			}
			tester.Type("x")
			typed++
		}
		if len(a.doc.Editor.Text) != len(source)+typed {
			b.Fatal("keyboard input did not reach the manuscript")
		}
	})
}

func BenchmarkParse(b *testing.B) {
	benchmarkScripts(b, func(b *testing.B, source string) {
		for b.Loop() {
			ktory.Parse(source)
		}
	})
}

func BenchmarkPaperReconcile(b *testing.B) {
	benchmarkScripts(b, func(b *testing.B, source string) {
		editor := ktory.NewEditor(source)
		edited := ktory.NewEditor(source)
		edited.Type("x", time.Unix(1, 0))
		if edited.Text == source {
			b.Fatal("fixture cursor does not accept input")
		}
		width := manuscriptWidth(benchmarkViewport)
		p := paper{width: width, left: manuscriptLeft(benchmarkViewport, width), reduced: true}
		p.updateLayout(editor, p.makeLayoutKey(editor, false))
		p.ready = true
		for b.Loop() {
			p.updateLayout(edited, p.makeLayoutKey(edited, false))
			editor, edited = edited, editor
		}
	})
}

func TestLongManuscriptReusesLayoutsWhileTypingAndScrolling(t *testing.T) {
	source := benchmarkScript(t, 5000)
	a, tester := openTestLab(t, source, benchmarkViewport)
	tester.SetPreferences(ui.Preferences{ReduceMotion: true})
	p := &a.paper
	edited := a.doc.Editor.Cursor.Block
	bodyLayout := func(row *paperRow) *ui.TextLayout {
		if row != nil {
			for _, item := range row.texts {
				if item.field == ktory.BodyField {
					return item.layout
				}
			}
		}
		return nil
	}
	unchanged := make(map[int]*ui.TextLayout)
	unique := make(map[*ui.TextLayout]bool)
	for _, row := range p.rows {
		if row.id == edited {
			continue
		}
		if layout := bodyLayout(row); layout != nil {
			unchanged[row.id] = layout
			unique[layout] = true
		}
	}
	if len(unique) <= 2500 {
		t.Fatalf("fixture must exceed the old cache capacity, got %d distinct body layouts", len(unique))
	}

	for i := range 6 {
		tester.Type("x")
		if len(a.doc.Editor.Text) != len(source)+i+1 {
			t.Fatalf("input %d did not edit the manuscript", i+1)
		}
		before := p.scrollY()
		tester.Scroll(benchmarkViewport/2, toolbarHeight+120, 0, 720)
		if p.scrollY() <= before {
			t.Fatalf("scroll %d did not move the viewport", i+1)
		}
		for id, want := range unchanged {
			if bodyLayout(p.byID[id]) != want {
				t.Fatalf("unchanged row %d lost its layout after input %d", id, i+1)
			}
		}
	}
}
