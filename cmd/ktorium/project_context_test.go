package main

import (
	"path/filepath"
	"testing"

	ktory "ktorium"
)

func TestProjectContextFollowsSaveAsAndDocumentReplacement(t *testing.T) {
	a := newLab(ktory.NewDocument())
	a.stageMode, a.splitShown = true, true
	t.Cleanup(a.closeStage)
	if project := a.projectContext(); project.root() != "" || project.tagManifestPath() != "" {
		t.Fatalf("untitled manuscript got resource paths: %+v", project)
	}

	editor := a.doc.Editor
	var previous *stageView
	for _, root := range []string{t.TempDir(), t.TempDir()} {
		script := filepath.Join(root, "scene.ktr")
		manifest := writeOverviewFile(t, root, tagCatalogName, `{"tags":{"scene":{}}}`)
		asset := writeOverviewFile(t, root, "backgrounds/shore.png", "")
		if !a.writeSaveAs(script, nil) || a.doc.Editor != editor {
			t.Fatal("Save As should update the document path on the existing editor")
		}
		project := a.projectContext()
		if project.root() != root || project.tagManifestPath() != manifest {
			t.Fatalf("project after Save As = %q, %q", project.root(), project.tagManifestPath())
		}
		if !a.selectTagCatalog(project.tagManifestPath()) || a.tagCatalog.path != manifest || a.tagCatalog.draft == nil {
			t.Fatalf("active tag manifest = %q, want %q", a.tagCatalog.path, manifest)
		}
		a.syncStageVisibility()
		stage := a.preview.stage
		if stage == previous {
			t.Fatal("stage retained the previous document's resource context")
		}
		stage.target.Background = "shore"
		stage.locate()
		if path := stage.locations[stageResource{"background", "shore"}].file.path; path != asset {
			t.Fatalf("stage background = %q, want %q", path, asset)
		}
		previous = stage
	}

	a.replaceDocument(ktory.NewDocument(), 0, false)
	project := a.projectContext()
	a.selectTagCatalog(project.tagManifestPath())
	if project.root() != "" || a.tagCatalog.path != "" || a.tagCatalog.draft != nil {
		t.Fatal("replacing a named document with an untitled one kept its project resources")
	}
}
