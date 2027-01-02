package stagingux

import (
	"slices"
	"strings"
	"testing"
	"time"

	"ktorium/internal/stage"
)

func TestScrollSelectionKeepsOnlyCurrentGesture(t *testing.T) {
	var s State
	s.Open(ChooseArgument, 1, 0, false)
	at := time.Unix(1, 0)
	scroll := func(dy float32, want int) {
		t.Helper()
		at = at.Add(10 * time.Millisecond)
		before := s.Selected
		moved := s.ScrollBy(dy, true, false, at, 12)
		if s.Selected != want || moved != (before != want) {
			t.Fatalf("scroll %v from %d: selected %d, moved %v, want %d", dy, before, s.Selected, moved, want)
		}
	}
	scroll(40, 1)
	scroll(16, 2) // 12 left over from the first event
	scroll(24, 2)
	scroll(-28, 1)
	scroll(-24, 1)
	at = at.Add(250 * time.Millisecond)
	scroll(-4, 1)
	scroll(1000, 3)
	scroll(24, 3)
	s.Navigate(1, 12)
	scroll(4, 4)
	s.ResetSelection()
	scroll(24, 0)
	s.Close()
	s.Open(ChooseTag, 1, 0, false)
	scroll(4, 0)
	scroll(-28, 0)
}

func TestArgumentResolvesPositionalAndNamedValues(t *testing.T) {
	for _, fixture := range []struct{ source, want string }{
		{"#.bg(transition=fade, |)", "id"},
		{"#.bg(fog, |)", "seconds"},
		{"#.bg(fog, from:|left)", "from"},
		{"#.bg(fog, transition=|fade)", "transition"},
		{"#.bg(\"fog|\")", ""},
		{"#.next.bg(|fog)", "id"},
	} {
		t.Run(fixture.source, func(t *testing.T) {
			caret := strings.IndexByte(fixture.source, '|')
			site := Site{Source: strings.Replace(fixture.source, "|", "", 1), Caret: caret, Field: Raw}
			arg, ok := site.Argument()
			tag, _ := (stage.Catalog{}).Lookup(arg.Tag)
			param, found := Parameter(tag, arg)
			if got := param.Name; got != fixture.want || ok != found {
				t.Fatalf("parameter = %q (argument %v, resolved %v), want %q", got, ok, found, fixture.want)
			}
		})
	}
}

func TestTagCompletionBoundaries(t *testing.T) {
	catalog := stage.MergeCatalog([]stage.TagDefinition{
		{Name: "custom"},
		{Name: "required", Params: []stage.TagParam{{Name: "id", Required: true}}},
	})
	for _, tc := range []struct {
		source string
		want   bool
	}{
		{"#.next|", true}, {"#.wait|", true}, {"#.custom|", true}, {"#.custom .skippable|", true},
		{"#.next.bg(cliff)|", true}, {"#.next.bg(cliff) .wait|", true},
		{"#.required|", false}, {"#.unknown|", false}, {"#.ne|xt", false}, {"#.next|(2)", false},
		{"#.wait(seconds=0|5)", false}, {"#.next.bg(cliff|webp)", false}, {"#.bg(\"a|b\")", false},
		{"#.bg(nested(1) |)", false}, {"#.bg(nested(1)|", false}, {"#.next // .wait|", false},
	} {
		t.Run(tc.source, func(t *testing.T) {
			site := Site{Source: strings.Replace(tc.source, "|", "", 1), Caret: strings.IndexByte(tc.source, '|'), Field: Raw}
			if got := site.CanInsert(catalog); got != tc.want {
				t.Fatalf("CanInsert = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestParameterizedArgumentCompletionScope(t *testing.T) {
	for _, tc := range []struct {
		source, value, parameter, edited string
		options                          []string
	}{
		{"#.portraitEnter(saki, animation=sli|de(from=top))", "", "animation", "slide", []string{"instant", "fade", "scale", "slide", "jump"}},
		{"#.portraitEnter(saki, animation=slide(from=bo|ttom,seconds=0.5), side=left)", "slide", "from", "bottom", []string{"left", "right", "top", "bottom"}},
		{"#.portraitExit(saki, animation=slide(|))", "slide", "slide", "", []string{"to=", "seconds=", "easing="}},
		{"#.portraitEnter(saki, animation=slide(f|,Seconds=1))", "slide", "slide", "f", []string{"from=", "easing="}},
		{"#.showUi(animation=jump(he|))", "jump", "jump", "he", []string{"from=", "height=", "seconds=", "easing="}},
		{"#.hideUi(animation=fade(easing=ea|))", "fade", "easing", "ea", []string{"linear", "easeIn", "easeOut", "easeInOut"}},
		{"#.hideUi(animation=scale(from=1, to=1.|2))", "scale", "to", "1.2", nil},
		{"#.showUi(animation=fade(to=0.|", "fade", "to", "0.", nil},
		{`#.showUi(animation=memory(note="a,b)", key=|))`, "memory", "", "", nil},
		{`#.portraitEnter(saki, animation=memory(note="a,b)"), side=le|ft)`, "", "side", "left", []string{"left", "center", "right"}},
		{"#.showUi(animation=slide(to=|))", "slide", "", "", nil},
		{"#.hideUi(animation=instant(|))", "instant", "", "", nil},
	} {
		t.Run(tc.source, func(t *testing.T) {
			site := Site{Source: strings.Replace(tc.source, "|", "", 1), Caret: strings.IndexByte(tc.source, '|'), Field: Raw}
			arg, ok := site.Argument()
			if !ok || arg.Value != tc.value || site.Source[arg.Start:arg.End] != tc.edited {
				t.Fatalf("unexpected range %+v", arg)
			}
			tag, _ := (stage.Catalog{}).Lookup(arg.Tag)
			p, found := Parameter(tag, arg)
			if found != (tc.parameter != "") || found && (p.Name != tc.parameter || !slices.Equal(p.Enum, tc.options)) {
				t.Fatalf("param=%+v found=%v", p, found)
			}
		})
	}
}
