package main

import (
	"slices"
	"testing"

	"github.com/egoist/mygo/ui"
	"ktorium/locales"
)

func TestEnglishSettingsLabelsFitAtMinimumWindowWidth(t *testing.T) {
	previous := locales.InterfaceChoice()
	t.Cleanup(func() { locales.SetInterfaceChoice(previous) })
	a, tt := openTestLab(t, ": text", 760)
	a.files.state.Settings.Language = "en"
	a.refreshLanguage()
	tt.SetSize(760, 520)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	checkRoot := func(button int, labels ...string) {
		t.Helper()
		anchor := a.chromeButtonRect(button)
		tt.ClickAt(anchor.X+anchor.W/2, anchor.Y+anchor.H/2)
		for _, key := range labels {
			label := tr(key)
			box, ok := tt.Find(label)
			want := newPreviewText(label, interfaceFont(13, 18, 400), 0, 0, 0).box.W
			if !ok || box.W+.5 < want {
				t.Fatalf("root label %q needs %.1f px, got %+v", label, want, box)
			}
		}
	}
	checkRoot(chromeSettings, "settingsGeneral", "settingsStage", "settingsFiles")
	checkRoot(chromeScript, "settingsScriptSpeakers", "commandScriptTags", "commandFileHistory")
	if !tt.Focused(messages().ScriptInspectorSearch()) {
		t.Fatal("the inspector did not focus its own search field")
	}
	tt.Type(tr("commandScriptAssets"))
	if !slices.ContainsFunc(a.settingsPage.targets, func(target settingsTarget) bool { return target.category == "assets" && target.item == "" }) {
		t.Fatal("inspector search did not find its Assets page")
	}

	a.openSettingsPage("editing", "")
	tt.Frame()
	for _, key := range []string{"settingsAutoPair", "settingsPhoneticSpeakers", "settingsSpeakerEnglishInput"} {
		label := tr(key)
		text, textOK := tt.AccessByRole(ui.RoleText, label)
		control, controlOK := tt.AccessByRole(ui.RoleSwitch, label)
		if !textOK || !controlOK || text.Bounds.X+text.Bounds.W > control.Bounds.X || control.Bounds.X+control.Bounds.W > 760 {
			t.Fatalf("form label %q and its switch did not fit side by side: text=%+v switch=%+v", label, text.Bounds, control.Bounds)
		}
		want := newPreviewText(label, interfaceFont(14, 18, 400), text.Bounds.W, 0, 0).box.H
		if text.Bounds.H+.5 < want {
			t.Fatalf("form label %q needs %.1f px height, got %+v", label, want, text.Bounds)
		}
	}
}
