package ktory

import (
	"reflect"
	"testing"
)

func TestOrdinaryCursorMovementReusesProjection(t *testing.T) {
	const source = "@defaultLang: en\n@speaker alice: en=Alice | ja=アリス\nalice: First beat\n  @ja: 最初\nalice: Second beat\n  @ja: 次"
	for _, mode := range []struct {
		name  string
		mode  Mode
		field Field
	}{
		{"writing", Writing, BodyField},
		{"speaker display", Writing, SpeakerField},
		{"performance", Performance, BodyField},
		{"translation", TranslationMode, TranslationField},
		{"script", ScriptMode, RawField},
	} {
		t.Run(mode.name, func(t *testing.T) {
			e := NewEditor(source)
			e.SetMode(mode.mode)
			gotoField(t, e, 2, mode.field, 0)
			original, _ := e.CursorBlock()
			gotoField(t, e, 4, mode.field, 0)
			preserved, _ := e.block(original.ID)
			if &preserved.Fields[0] != &original.Fields[0] {
				t.Fatal("moving the cursor rebuilt the existing field projection")
			}
			blocks := append([]Block(nil), e.Blocks...)
			e.project()
			if !reflect.DeepEqual(blocks, e.Blocks) {
				t.Fatal("the retained projection differs from a full projection at the new cursor")
			}
		})
	}
}
