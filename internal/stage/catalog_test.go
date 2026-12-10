package stage

import (
	"testing"
	"time"
)

func TestStandardTagOverridesAndCueLifecycle(t *testing.T) {
	catalog := MergeCatalog([]TagDefinition{
		{Name: "BG", Params: []TagParam{{Name: "override"}}},
		{Name: "timeline"},
		{Name: "marker"},
	})
	if len(catalog.Tags()) != 27 || catalog.Tags()[0].Name != "BG" ||
		catalog.Tags()[0].Params[0].Name != "override" || catalog.Class("bg") != Standard ||
		catalog.Class("Timeline") != CustomDeclared || catalog.Class("unknown") != Undeclared {
		t.Fatalf("merged catalog: %+v", catalog.Tags())
	}
	reply := stageJSON(t, `{"stage":{"events":[
		{"name":"marker","reached":true,"beat":1},
		{"name":"cg","reached":true,"atCurrent":true,"beat":2,"positionalArgs":["ending"]},
		{"name":"timeline","reached":true,"atCurrent":true,"beat":2,"positionalArgs":["door_open"]},
		{"name":"unknown","reached":true,"atCurrent":true,"beat":2,"namedArgs":{"count":1}},
		{"name":"custom2","reached":true,"atCurrent":true,"beat":2},
		{"name":"custom3","reached":true,"atCurrent":true,"beat":2},
		{"name":"future","beat":3}]}}`)
	target := ReduceWithCatalog(&reply, 0, catalog)
	if len(target.Issues) != 3 || len(target.Cues) != 4 || target.CG != "ending" {
		t.Fatalf("cues=%v, issues=%v", target.Cues, target.Issues)
	}
	var cue CueState
	start := time.Unix(10, 0)
	cue.Set(target.CueBeat, target.Cues, false, start)
	rows, more := cue.Folded()
	if more != 1 || len(rows) != 3 || rows[0].Class != CustomDeclared || rows[1].Class != Undeclared || rows[0].Label() != "timeline(door_open)" {
		t.Fatalf("rows=%v overflow=%d", rows, more)
	}
	if alpha, _, _ := cue.Presentation(start.Add(time.Hour), false); alpha != 1 {
		t.Fatal("frozen cue faded")
	}
	cue.Set(target.CueBeat, target.Cues, true, start)
	for _, check := range []struct {
		dt      time.Duration
		reduced bool
		alpha   float32
	}{
		{CueFadeIn / 2, false, .5}, {CueFadeIn, false, 1}, {CueHold, false, 1},
		{CueHold + CueFadeOut/2, false, .5}, {CueHold + CueFadeOut, false, 0},
		{0, true, 1}, {CueHold, true, 0},
	} {
		if alpha, _, _ := cue.Presentation(start.Add(check.dt), check.reduced); alpha != check.alpha {
			t.Errorf("%v alpha=%v want %v", check, alpha, check.alpha)
		}
	}
	cue.Expanded = true
	cue.Set(CueBeat{Index: 1}, nil, true, start.Add(time.Second))
	if alpha, _, _ := cue.Presentation(start.Add(time.Second), false); alpha != 0 || cue.Expanded {
		t.Fatal("previous beat leaked")
	}
}

func TestStageStandardTagImplementations(t *testing.T) {
	for _, def := range (Catalog{}).Tags() {
		if _, rendered := Parameters(def.Name); !rendered {
			t.Errorf("no native implementation of %s", def.Name)
		}
	}
}

func TestTagSummaryFallsBackByLanguage(t *testing.T) {
	en, zh, ja := "Set background", "切换背景", "背景を切り替える"
	def := TagDefinition{Description: map[string]string{"en": en, "zh-Hans": zh, "zh-Hant-HK": "切換背景", "ja": ja}}
	for tag, want := range map[string]string{
		"zh": zh, "zh_HANT": zh, "zh-TW": zh, "zh_hant_hk": "切換背景", "ja_JP": ja, "de-DE": en, "": en,
	} {
		if got := def.Summary(tag); got != want {
			t.Errorf("%q summary = %q, want %q", tag, got, want)
		}
	}
	def.SummaryText = "Project-specific background"
	if got := def.Summary("ja-JP"); got != def.SummaryText {
		t.Errorf("project summary = %q", got)
	}
}
