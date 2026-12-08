package main

import "path/filepath"

// projectContext locates the resources shared by a manuscript. Take a fresh
// view from lab when resolving paths, since Save As can change the path on
// the current document without replacing its editor.
type projectContext struct {
	documentPath string
}

func (a *lab) projectContext() projectContext {
	return projectContext{documentPath: a.doc.Path}
}

func (p projectContext) root() string {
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
