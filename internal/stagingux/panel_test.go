package stagingux

import (
	"strings"
	"testing"

	"ktorium/internal/stage"
)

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
