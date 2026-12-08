package main

import (
	"path/filepath"

	"ktorium/internal/project"
)

// projectContext locates the resources shared by a manuscript. Take a fresh
// view from lab when resolving paths, since Save As can change the path on
// the current document without replacing its editor.
type projectContext struct {
	documentPath string
	workspace    *project.Workspace
}

func (a *lab) projectContext() projectContext {
	return projectContext{documentPath: a.doc.Path, workspace: a.project.workspace}
}

func (p projectContext) root() string {
	if p.workspace != nil {
		return p.workspace.Root()
	}
	if p.documentPath == "" {
		return ""
	}
	return filepath.Dir(p.documentPath)
}

func (p projectContext) tagManifestPath() string {
	root := p.root()
	if root == "" {
		return ""
	}
	return filepath.Join(root, tagCatalogName)
}
