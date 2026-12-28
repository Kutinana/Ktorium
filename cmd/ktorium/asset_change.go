package main

import (
	"context"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	ktory "ktorium"
	"ktorium/internal/stage"
)

// The asset index uses mtime and size for thumbnails. Before mutating a file
// also check its identity, including on a later undo or redo.
type assetVersion struct {
	file stageFile
	info os.FileInfo
}

func readAssetVersion(name string) (assetVersion, bool) {
	entry, err := os.Lstat(name)
	if err != nil || !entry.Mode().IsRegular() {
		return assetVersion{}, false
	}
	// Windows may defer a path-based FileInfo's ID lookup until SameFile.
	// Capture it from the handle while the original name still exists and
	// close the handle before Explorer moves the file to the recycle bin.
	f, err := os.Open(name)
	if err != nil {
		return assetVersion{}, false
	}
	info, err := f.Stat()
	_ = f.Close()
	if err != nil || !info.Mode().IsRegular() || !os.SameFile(entry, info) {
		return assetVersion{}, false
	}
	return assetVersion{stageFile{name, info.ModTime(), info.Size()}, info}, true
}

func (v assetVersion) current() bool {
	info, err := os.Lstat(v.file.path)
	return err == nil && info.Mode().IsRegular() && info.Size() == v.file.size &&
		info.ModTime() == v.file.modified && os.SameFile(info, v.info)
}

func (v assetVersion) remove() {
	if v.current() {
		_ = os.Remove(v.file.path)
	}
}

// Copy and decode off the UI thread. Never move or link the picker source:
// later changes to it must not change the project's copy.
func prepareReplacement(ctx context.Context, source assetVersion, dir string, audio bool) (assetVersion, error) {
	in, err := os.Open(source.file.path)
	if err != nil {
		return assetVersion{}, err
	}
	defer in.Close()
	info, err := in.Stat()
	if err != nil || !os.SameFile(info, source.info) || !source.current() {
		return assetVersion{}, os.ErrInvalid
	}
	out, err := os.CreateTemp(dir, ".ktorium-asset-*")
	if err != nil {
		return assetVersion{}, err
	}
	_, err = io.Copy(out, in)
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	if err == nil {
		err = ctx.Err()
	}
	if err == nil && source.current() {
		kind := "asset-preview"
		if audio {
			kind = "duration"
		}
		_, err = stage.DecodeAsset(ctx, out.Name(), kind, 32, 32)
		if err == nil && ctx.Err() == nil {
			if copy, ok := readAssetVersion(out.Name()); ok {
				return copy, nil
			}
		}
	}
	_ = os.Remove(out.Name())
	if err == nil {
		err = os.ErrInvalid
	}
	return assetVersion{}, err
}

type assetChange struct {
	base, target      string
	active, alternate assetVersion
}

// Publish only to a vacant name. For replacements the previous version
// remains recoverable in the trash. Swapping again reverses the same edit.
func (change *assetChange) swap(trash func(string) (string, error)) error {
	old, target := change.active, change.target
	from := old.file.path
	if !old.current() || !localAssetPath(change.base, from) || !localAssetPath(change.base, target) {
		return os.ErrInvalid
	}
	sameName := from == target
	if !sameName {
		info, err := os.Lstat(target)
		if err == nil {
			// macOS commonly resolves a case-only rename to the original.
			// Two separate directory entries (even hard links) are a conflict.
			if !strings.EqualFold(from, target) || !os.SameFile(info, old.info) {
				return os.ErrExist
			}
			list, err := os.ReadDir(filepath.Dir(from))
			if err != nil {
				return err
			}
			for _, f := range list {
				if f.Name() == filepath.Base(target) {
					return os.ErrExist
				}
			}
			sameName = true
		} else if !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	if sameName && change.alternate.info == nil {
		if err := os.Rename(from, target); err != nil {
			return err
		}
		change.active.file.path, change.target = target, from
		return nil
	}
	next := old
	if change.alternate.info != nil {
		next = change.alternate
		if !next.current() {
			return os.ErrInvalid
		}
	}
	if sameName {
		// Check hard-link support and keep a local rollback copy before
		// handing the original to the system trash.
		dir, err := os.MkdirTemp(filepath.Dir(from), ".ktorium-swap-*")
		if err != nil {
			return err
		}
		defer os.Remove(dir)
		backup := filepath.Join(dir, "original")
		if err := os.Link(from, backup); err != nil {
			return err
		}
		defer os.Remove(backup)
		if err := os.Link(next.file.path, filepath.Join(dir, "next")); err != nil {
			return err
		}
		defer os.Remove(filepath.Join(dir, "next"))
		removed, err := trash(from)
		if err != nil {
			return err
		}
		if err = os.Link(filepath.Join(dir, "next"), target); err != nil {
			// Never overwrite a file created while the trash UI ran.
			_ = os.Link(backup, from)
			return err
		}
		old.file.path = removed
		next.remove()
		change.alternate = old
	} else if err := os.Link(next.file.path, target); err != nil {
		return err
	}
	if !sameName {
		var err error
		if change.alternate.info == nil {
			err = os.Remove(from)
		} else {
			old.file.path, err = trash(from)
			if err == nil {
				change.alternate = old
				next.remove()
			}
		}
		if err != nil {
			next.file.path = target
			next.remove()
			return err
		}
	}
	next.file.path = target
	change.active, change.target = next, from
	return nil
}

// Match the file the stage actually resolves, not just the ID. For example
// a music track and a sound effect may share an ID but live in different folders.
func assetReferenceEdits(e *ktory.Editor, base string, cfg *stageConfig, old, target string) ([]ktory.ScriptSettingsEdit, error) {
	if old == target {
		return nil, nil
	}
	text := e.SourceText()
	ext := filepath.Ext(target)
	name := strings.TrimSuffix(filepath.Base(target), ext)
	oldName := filepath.Base(old)
	oldStem := strings.TrimSuffix(oldName, filepath.Ext(oldName))
	ids := make(map[stageResource]string)
	var edits []ktory.ScriptSettingsEdit
	for i := range e.Script.Lines {
		for _, tag := range ktory.SourceLineTags(text, e.Script.Lines, i) {
			args := tag.Arguments(text)
			ref, ok := problemStageResource(stageEvent{Name: tag.Name, Positional: args.Positional, Named: args.Named})
			if !ok {
				continue
			}
			// Avoid a filesystem search for every unrelated ID in large scripts.
			leaf := path.Base(ref.id)
			if !strings.EqualFold(leaf, oldName) && !strings.EqualFold(leaf, oldStem) {
				continue
			}
			id, seen := ids[ref]
			if !seen {
				if sameAssetPath(locateStageResource(base, cfg, ref).file.path, old) {
					id = path.Join(path.Dir(ref.id), name)
					if path.Ext(ref.id) != "" {
						id += ext
					} else {
						// A format change can lower the priority of a bare ID.
						// Look past the file being replaced up to the new target.
						for _, candidate := range stageCandidates(base, cfg, stageResource{ref.kind, id}) {
							if candidate == target {
								break
							}
							if existingStageFile(candidate).path != "" && !sameAssetPath(candidate, old) {
								return nil, os.ErrExist
							}
						}
					}
					if dst := locateStageResource(base, cfg, stageResource{ref.kind, id}).file.path; dst != "" && !sameAssetPath(dst, old) {
						return nil, os.ErrExist
					}
				}
				ids[ref] = id
			}
			if id == "" || id == ref.id {
				continue
			}
			parameter := "id"
			if ref.kind == "music" || ref.kind == "ambience" {
				parameter = "track"
			}
			edit, ok := tag.AssetIDEdit(text, parameter, id)
			if !ok || args.Duplicate != "" {
				return nil, os.ErrInvalid
			}
			edits = append(edits, edit)
		}
	}
	return edits, nil
}

func (a *lab) saveAssetEdit() {
	d := &a.files.transfer
	edit := d.edit
	if edit == nil || !d.open || d.pending != nil || a.files.selecting || edit.deleting || d.preedit != "" {
		return
	}
	d.clearProblem()
	old := edit.original.file.path
	renaming := edit.name != path.Base(edit.file.stem)
	replacing := edit.replacement.info != nil
	if !renaming && !replacing {
		return
	}
	if renaming && (!validImportID(edit.name) || strings.Contains(edit.name, "/")) {
		d.problem = tr("assetsEditInvalid")
		return
	}
	if !a.validAssetEdit(edit) {
		d.problem = tr("assetsEditStale")
		return
	}
	ext := filepath.Ext(old)
	if replacing {
		if other := strings.ToLower(filepath.Ext(edit.replacement.file.path)); !strings.EqualFold(other, ext) {
			ext = other
		}
	}
	target := filepath.Join(filepath.Dir(old), edit.name+ext)
	a.assetBrowser.stopAudio()
	if !replacing {
		a.commitAssetEdit(edit, target, assetVersion{})
		return
	}
	source, audio := edit.replacement, edit.file.kind == "audio"
	a.runTransfer("assetsEditSaving", func(ctx context.Context) func() {
		temp, err := prepareReplacement(ctx, source, filepath.Dir(old), audio)
		return func() {
			defer temp.remove()
			if d.canceled || d.edit != edit {
				a.dismissTransfer()
				return
			}
			if err != nil {
				d.problem = tr("assetsEditFormat")
				var fileErr *os.PathError
				if errors.As(err, &fileErr) {
					d.problem = messages().AssetsEditFailed(err.Error())
				}
				return
			}
			a.commitAssetEdit(edit, target, temp)
		}
	})
}

func (a *lab) commitAssetEdit(edit *assetEdit, target string, temp assetVersion) {
	d := &a.files.transfer
	if !a.validAssetEdit(edit) {
		d.problem = tr("assetsEditStale")
		return
	}
	base, e := edit.snapshot.base, edit.snapshot.editor
	old := edit.original.file.path
	id := path.Join(path.Dir(edit.file.stem), edit.name)
	if id != edit.file.stem {
		for _, kind := range assetKinds(edit.file.kind) {
			if !slices.ContainsFunc(a.stageConfig.Folders[kind], func(dir string) bool { return filepath.Clean(dir) == edit.file.folder }) {
				continue
			}
			if dst := locateStageResource(base, a.stageConfig, stageResource{kind, id}).file.path; dst != "" && !sameAssetPath(dst, old) {
				d.problem = messages().ImportIDConflict(id)
				return
			}
		}
	}
	edits, err := assetReferenceEdits(e, base, a.stageConfig, old, target)
	change := assetChange{base: base, target: target, active: edit.original, alternate: temp}
	if err == nil {
		err = change.swap(a.moveAssetToTrash)
	}
	if err != nil {
		d.problem = messages().AssetsEditFailed(err.Error())
		if errors.Is(err, os.ErrExist) {
			d.problem = messages().ImportIDConflict(id)
		}
		return
	}
	swap := func() bool {
		if a.projectContext().root() != base || a.doc.Editor != e {
			a.showFileToast(tr("assetsEditStale"))
			a.files.toast.aboveSettings = true
			return false
		}
		a.assetBrowser.stopAudio()
		if err := change.swap(a.moveAssetToTrash); err != nil {
			a.showAssetFileError("assetsEditFailed", err)
			return false
		}
		a.assetsChanged()
		a.files.toast = fileToast{}
		return true
	}
	if !e.ApplyAssetReferenceEdits(swap, edits...) {
		swap()
		d.problem = tr("assetsEditStale")
		return
	}
	a.dismissTransfer()
	a.assetsChanged()
	revision := e.TextRevision()
	a.showFileToastFor(messages().AssetsEditSaved(id), actionToastHold)
	a.files.toast.aboveSettings = true
	a.files.toast.Actions = []fileNoticeAction{{messages().CommandEditUndo(), func() {
		if a.doc.Editor != e || e.TextRevision() != revision || a.projectContext().root() != base {
			a.showFileToast(tr("assetsEditStale"))
		} else if e.Undo() {
			a.showFileToast(tr("assetsEditRestored"))
		}
		a.files.toast.aboveSettings = true
	}}}
}
