package main

import (
	"slices"
	"testing"
)

func TestMacMenuMirrorsWorkspaceCommands(t *testing.T) {
	a, _ := openTestLab(t, ": Opening\n\n=== Chapter ===\n  : Inside\n", 1000)
	menu := a.updateMacMenu()
	order := []string{"chromeSettings", "chromeFile", "chromeEdit", "chromeNavigation", "chromeScript", "chromeDisplay", "chromeHelp"}
	var actual []string
	for _, item := range menu.Items() {
		actual = append(actual, item.ID)
	}
	if !slices.Equal(actual, order) {
		t.Fatalf("menu order %v, want %v", actual, order)
	}
	for _, command := range []string{"app.settings", "file.exportWeb", "edit.undo", "nav.start", "script.assets", "view.previewStage", "app.docs", "app.syntaxReference", "app.reportIssue", "app.about"} {
		if item := menu.ItemByID(command); item == nil || item.Click == nil {
			t.Fatalf("missing a native command for %s", command)
		}
	}
	if docs := menu.ItemByID("app.docs"); docs.Badge != a.shortcutText("app.docs") || docs.Badge != "F1" {
		t.Fatalf("app.docs shortcut badge = %q, want F1", docs.Badge)
	}
	if item := menu.ItemByID("edit.undo"); item.IsEnabled() || item.Badge != a.shortcutText("edit.undo") {
		t.Fatalf("Undo did not reflect the editor state or shortcut: %+v", item)
	}
	focus := menu.ItemByID("view.focus")
	if focus.IsChecked() {
		t.Fatal("focus must start unchecked")
	}
	focus.Click(focus, nil)
	if rebuilt := a.updateMacMenu(); rebuilt != nil || !a.focus || !focus.IsChecked() {
		t.Fatal("menu click did not update focus mode and its checkmark")
	}
	navigation := menu.ItemByID("chromeNavigation")
	chapter := navigation.Submenu[len(navigation.Submenu)-1]
	if chapter.Label != "Chapter" {
		t.Fatalf("outline entry is %q", chapter.Label)
	}
	chapter.Click(chapter, nil)
	a.updateMacMenu()
	if !a.macMenu.menu.ItemByID(chapter.ID).IsChecked() {
		t.Fatal("navigation did not mark the current section")
	}
	a.files.confirm = &fileConfirmation{}
	a.updateMacMenu()
	if menu.ItemByID("file.save").IsEnabled() {
		t.Fatal("the menu must respect file confirmation")
	}
}
