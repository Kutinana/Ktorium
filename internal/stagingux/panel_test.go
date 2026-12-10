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
