package main

import (
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"
	ktory "ktorium"
)

type assetScanResult struct {
	editor         *ktory.Editor
	text           string
	base           string
	folderRevision uint64
	includePages   bool
	references     scriptReferences
	pages          map[string][]scriptAsset
}

type assetBrowser struct {
	trashItem            func(string) (string, error)
	editor               *ktory.Editor
	base, text, category string
	folderRevision       uint64
	poll, referencesAt   time.Time
	pagesEditor          *ktory.Editor
	pagesBase, pagesText string
	pagesFolderRevision  uint64
	pagesAt              time.Time
	scan                 chan assetScanResult
	scanPending          bool
	scanPages            bool
	runScan              func(text, base string, config *stageConfig, includePages bool) (scriptReferences, map[string][]scriptAsset)
	pages                map[string][]scriptAsset
	references           scriptReferences
	cache                stageAssets
	previewFile          stageFile
	audioOpen            *stageStreamJob
	player               *audio.Player
	hoverFile            stageFile
	hoverSince           time.Time
	hoverAnchor          ui.Rect
	hovered              scriptAsset
}

type assetSnapshot struct {
	editor         *ktory.Editor
	base           string
	folderRevision uint64
}

func (a *lab) currentAssetSnapshot() assetSnapshot {
	return assetSnapshot{
		editor:         a.doc.Editor,
		base:           a.projectContext().root(),
		folderRevision: a.stageConfig.folderRevision,
	}
}

func (b *assetBrowser) matchesReferenceScope(e *ktory.Editor, base string, config *stageConfig) bool {
	return e != nil && b.editor == e && b.base == base && b.folderRevision == config.folderRevision
}

func (b *assetBrowser) matchesReferences(e *ktory.Editor, base string, config *stageConfig) bool {
	return b.matchesReferenceScope(e, base, config) && b.text == e.Text
}

func (b *assetBrowser) referencesFresh(e *ktory.Editor, base string, config *stageConfig, now time.Time) bool {
	return b.matchesReferences(e, base, config) && !b.referencesAt.IsZero() &&
		(b.referencesAt == now || now.Before(b.referencesAt.Add(stagePoll)))
}

func (b *assetBrowser) matchesPageScope(e *ktory.Editor, base string, config *stageConfig) bool {
	return e != nil && base != "" && b.pagesEditor == e && b.pagesBase == base &&
		b.pagesFolderRevision == config.folderRevision && !b.pagesAt.IsZero()
}

func (b *assetBrowser) matchesSnapshot(s assetSnapshot) bool {
	return s.editor != nil && s.base != "" && b.pagesEditor == s.editor && b.pagesBase == s.base &&
		b.pagesFolderRevision == s.folderRevision && !b.pagesAt.IsZero()
}

func (b *assetBrowser) matchesPages(e *ktory.Editor, base string, config *stageConfig) bool {
	return b.matchesPageScope(e, base, config) && b.pagesText == e.Text
}

func (b *assetBrowser) clearPages() {
	b.pages = nil
	b.pagesEditor, b.pagesBase, b.pagesText, b.pagesFolderRevision, b.pagesAt = nil, "", "", 0, time.Time{}
	b.hoverFile, b.hoverSince, b.hoverAnchor, b.hovered = stageFile{}, time.Time{}, ui.Rect{}, scriptAsset{}
}

func (b *assetBrowser) clearReferences() {
	b.references = scriptReferences{}
	b.editor, b.text, b.base, b.folderRevision, b.referencesAt = nil, "", "", 0, time.Time{}
}

func (a *lab) invalidateStaleAssetState(e *ktory.Editor, base string, config *stageConfig) {
	b := &a.assetBrowser
	if (b.pages != nil || !b.pagesAt.IsZero()) && !b.matchesPageScope(e, base, config) {
		b.clearPages()
		if !a.files.transfer.open {
			b.stopAudio()
		}
		a.settingsPage.assetRows = nil
		a.settingsPage.assetSelection = nil
		if a.menu.open && a.menu.settings && strings.HasPrefix(a.menu.id, "asset-") {
			a.menu.open = false
		}
	}
	if (b.editor != nil || !b.referencesAt.IsZero() || len(b.references.assets) != 0 || len(b.references.tags) != 0) &&
		!b.matchesReferenceScope(e, base, config) {
		b.clearReferences()
	}
}

func (a *lab) startAssetScan(e *ktory.Editor, base string, config *stageConfig, includePages bool) {
	b := &a.assetBrowser
	if base == "" {
		return
	}
	if b.scan != nil {
		b.scanPending = true
		if includePages {
			b.scanPages = true
		}
		return
	}
	b.scanPending, b.scanPages = false, false
	text := e.Text
	folderRev := config.folderRevision
	cfg := config.clone()
	done := make(chan assetScanResult, 1)
	b.scan = done
	invalidate := a.ui.Invalidate
	recovery := a.recovery
	runner := b.runScan
	go func() {
		defer recovery.recoverPanic("asset scan")
		defer func() {
			if invalidate != nil {
				invalidate()
			}
		}()
		var refs scriptReferences
		var pages map[string][]scriptAsset
		if runner != nil {
			refs, pages = runner(text, base, cfg, includePages)
		} else {
			refs = collectScriptReferencesFromText(text, base, cfg)
			if includePages {
				pages = scanScriptAssets(base, cfg, refs)
			}
		}
		done <- assetScanResult{
			editor:         e,
			text:           text,
			base:           base,
			folderRevision: folderRev,
			includePages:   includePages,
			references:     refs,
			pages:          pages,
		}
	}()
}

func (a *lab) drainAssetScan(now time.Time) bool {
	b := &a.assetBrowser
	e := a.doc.Editor
	base := a.projectContext().root()
	a.invalidateStaleAssetState(e, base, a.stageConfig)
	if b.scan == nil {
		return false
	}
	select {
	case result := <-b.scan:
		b.scan = nil
		folderRev := a.stageConfig.folderRevision
		if result.editor != e || result.text != e.Text || result.base != base || result.folderRevision != folderRev {
			needPages := b.scanPages || result.includePages
			b.scanPending, b.scanPages = false, false
			if result.includePages {
				b.poll = time.Time{}
			}
			if base != "" {
				a.startAssetScan(e, base, a.stageConfig, needPages)
			}
			return true
		}
		refsChanged := !b.matchesReferences(e, base, a.stageConfig) || !scriptReferencesEqual(b.references, result.references)
		b.editor, b.text, b.base, b.folderRevision = result.editor, result.text, result.base, result.folderRevision
		b.references = result.references
		b.referencesAt = now
		if result.includePages {
			b.pages = result.pages
			b.pagesEditor, b.pagesText, b.pagesBase, b.pagesFolderRevision = result.editor, result.text, result.base, result.folderRevision
			b.pagesAt = now
			b.poll = now.Add(stagePoll)
		}
		if refsChanged || result.includePages {
			a.problems.scanPending = true
		}
		if b.scanPending {
			needPages := b.scanPages
			b.scanPending, b.scanPages = false, false
			if base != "" {
				a.startAssetScan(e, base, a.stageConfig, needPages)
			}
		}
		return true
	default:
		return false
	}
}

func (a *lab) syncScriptOverview(c *ui.Context) {
	s, state, e := a.settingsPage, &a.assetBrowser, a.doc.Editor
	if !s.open {
		return
	}
	now := c.Now()
	project := a.projectContext()
	base := project.root()
	if s.category == "" || s.category == "statistics" {
		a.statistics.sync(c, e)
	}
	if s.category == "" || s.category == "assets" || s.category == "tags" {
		a.drainAssetScan(now)
		wantPages := s.category != "tags"
		if base == "" {
			if !state.matchesReferences(e, "", a.stageConfig) || len(state.pages) != 0 {
				state.editor, state.text, state.base, state.folderRevision = e, e.Text, "", a.stageConfig.folderRevision
				state.referencesAt = now
				state.references = collectScriptReferences(e, "", a.stageConfig)
				state.clearPages()
				state.poll = now.Add(stagePoll)
			}
		} else {
			poll := state.poll.IsZero() || !now.Before(state.poll)
			needsRefs := !state.matchesReferences(e, base, a.stageConfig)
			needsPages := wantPages && !state.matchesPages(e, base, a.stageConfig)
			if poll || needsRefs || needsPages {
				if state.scan == nil {
					state.poll = now.Add(stagePoll)
				}
				a.startAssetScan(e, base, a.stageConfig, wantPages)
			}
			if state.scan == nil && !state.poll.IsZero() && now.Before(state.poll) {
				c.After(state.poll.Sub(now))
			}
		}
	}
	manifestPath := project.tagManifestPath()
	if (s.category == "" || s.category == "tags") && (!now.Before(a.tagPoll) || a.tagCatalog.path != manifestPath) {
		if a.selectTagCatalog(manifestPath) {
			a.tagCatalogChanged()
			if s.category == "tags" && s.child != 0 && a.tagCatalog.file.err == nil &&
				(a.tagCatalog.draft == nil || a.tagCatalog.draft.tags.index(s.tags.name) < 0) {
				a.backSettingsPage()
			}
		}
		a.tagPoll = now.Add(stagePoll)
	}
	if s.category == "tags" && manifestPath != "" {
		c.After(a.tagPoll.Sub(now))
	}
	if s.category == "assets" {
		state.updateAudio(c)
	}
}

func (a *lab) leaveAssetPage() {
	b := &a.assetBrowser
	b.stopAudio()
	b.hoverFile, b.hoverSince, b.hoverAnchor = stageFile{}, time.Time{}, ui.Rect{}
	b.cache.frameStart = b.cache.tick + 1
	b.cache.cancelInvisible()
	a.settingsPage.assetPreedit = ""
	a.settingsPage.assetSelection = nil
}

func (b *assetBrowser) stopAudio() {
	if b.audioOpen != nil {
		close(b.audioOpen.cancel)
		b.audioOpen = nil
	}
	if b.player != nil {
		b.player.Close()
		b.player = nil
	}
	b.previewFile = stageFile{}
}

func (b *assetBrowser) updateAudio(c *ui.Context) {
	if b.audioOpen != nil {
		select {
		case stream := <-b.audioOpen.ready:
			b.audioOpen = nil
			b.player = stream.player
			if b.player == nil {
				b.previewFile = stageFile{}
			} else {
				b.player.Play()
			}
		default:
		}
	}
	if b.player != nil && !b.player.Playing() {
		b.stopAudio()
	}
	if b.audioOpen != nil || b.player != nil {
		c.AnimationFrame()
	}
}

func (a *lab) toggleAssetAudio(file scriptAsset) {
	b := &a.assetBrowser
	same := b.previewFile.path == file.file.path
	b.stopAudio()
	if !same {
		b.previewFile = file.file
		b.audioOpen = loadAssetAudio(file.file.path, a.assetVolume(file), a.recovery)
	}
	a.ui.Invalidate()
}

func (a *lab) assetVolume(file scriptAsset) float64 {
	settings := a.files.state.Settings
	volume := settings.EffectsVolume
	if file.music {
		volume = settings.MusicVolume
	}
	return float64(volume) / 100
}

func (b *assetBrowser) categoryName() string {
	if b.category == "" {
		return "background"
	}
	return b.category
}

func assetKindLabel(kind string) string {
	switch kind {
	case "background":
		return tr("assetsBackground")
	case "portrait":
		return tr("assetsPortrait")
	case "cg":
		return tr("assetsCG")
	case "ambience":
		return tr("assetsAmbience")
	case "voice":
		return tr("assetsVoice")
	case "music":
		return tr("assetsMusic")
	case "sound":
		return tr("assetsSound")
	default:
		return tr("assetsAudio")
	}
}

func (a *lab) missingAssetCount() int {
	if !a.assetBrowser.matchesReferenceScope(a.doc.Editor, a.projectContext().root(), a.stageConfig) {
		return 0
	}
	count := 0
	for _, ref := range a.assetBrowser.references.assets {
		if ref.file.path == "" {
			count++
		}
	}
	return count
}

func (a *lab) assetSummary() string {
	base := a.projectContext().root()
	if base == "" {
		return tr("assetsSaveFirst")
	}
	paths := make(map[string]bool)
	if a.assetBrowser.matchesPageScope(a.doc.Editor, base, a.stageConfig) {
		for _, assets := range a.assetBrowser.pages {
			for _, file := range assets {
				paths[file.file.path] = true
			}
		}
	}
	result := counted("overviewCount", len(paths))
	if n := a.missingAssetCount(); n > 0 {
		result += " · " + counted("assetsMissingCount", n)
	}
	return result
}

func (a *lab) assetToolbar(c *ui.Context, pal palette, left, top, width float32) {
	s, b := a.settingsPage, &a.assetBrowser
	category := b.categoryName()
	choices := settingRow{id: "asset-category"}
	for _, option := range []settingOption{{"background", "assetsBackground"}, {"portrait", "assetsPortrait"}, {"audio", "assetsAudio"}} {
		choices.options = append(choices.options, settingChoice{option.name, category == option.value, func() {
			b.category = option.value
			s.resetAssetResults()
		}})
	}
	ui.Row(c).Key("assets-toolbar").Absolute().Left(left).Top(top).Size(width, 28).
		AlignItems(ui.Center).Justify(ui.SpaceBetween).Children(func() {
		a.settingControl(c, pal, choices, measureSettingControl(c, choices), false)
		ui.Row(c).Height(28).Gap(8).AlignItems(ui.Center).Children(func() {
			ui.Text(c, tr("assetsManage")).FontSize(12).TextColor(pal.speaker).SingleLine()
			a.settingToggle(c, pal, settingRow{id: "assets-manage-folders", name: tr("assetsManageFolders"), on: s.assetManaging, toggle: func() {
				s.assetManaging = !s.assetManaging
				s.assetFoldersOpen = false
				b.stopAudio()
				s.assetPreedit = ""
				s.resetAssetResults()
			}})
		})
	})
}

func (s *settingsPage) resetAssetResults() {
	s.assetSelection = nil
	s.scroll.reset()
}

func (a *lab) assetSettings(c *ui.Context, pal palette, width float32, content *settingsContent) []scriptAsset {
	s, b := a.settingsPage, &a.assetBrowser
	if !s.paintingOutgoing {
		s.assetRows = nil
	}
	base := a.projectContext().root()
	a.invalidateStaleAssetState(a.doc.Editor, base, a.stageConfig)
	category := b.categoryName()
	if base == "" {
		content.add("asset-add", 88, func() { a.assetAddButton(c, pal, width, 88, "") })
		content.space(10)
		overviewNote(c, pal, width, content, tr("assetsNeedsSave"))
		return nil
	}
	if s.assetManaging && s.assetFoldersOpen {
		a.assetFolderSettings(c, pal, width, content, base, category)
		return nil
	}
	if n := a.missingAssetCount(); !s.assetManaging && n > 0 {
		a.assetMissingSection(c, pal, width, content, n)
	}
	content.add("assets-search-row", 32, func() {
		if s.collectFocus && s.focusFirst && s.pendingFocus == nil {
			s.pendingFocus = s.control("asset-search")
		}
		filter := []string{"assetsAll", "assetsUsed", "assetsUnused"}
		label := tr(filter[s.assetFilter])
		filterWidth := settingsDropdownWidth(c, label)
		var entries []menuItem
		for i, key := range filter {
			entries = append(entries, menuItem{label: tr(key), checked: i == s.assetFilter, action: func() {
				s.assetFilter = i
				s.resetAssetResults()
			}})
		}
		ui.Row(c).Width(width).Height(32).Gap(8).AlignItems(ui.Center).Children(func() {
			pageSearch(c, "asset-search", max(1, width-filterWidth-8), pal, &s.assetQuery, tr("assetsSearch"),
				s.focusControl("asset-search"), &s.assetPreedit, new(bool), s.resetAssetResults, func(ev ui.InputEvent) bool {
					if ev.Kind == ui.InputKeyDown && ev.Mods == 0 && ev.Key == ui.KeyDown && len(s.assetRows) != 0 {
						first := 0
						if !s.assetManaging && len(s.assetRows) > 1 {
							first++ // Skip the import tile when there are search results.
						}
						a.focusAsset(first)
						return true
					}
					return a.handleApplicationOverlayKey(ev)
				})
			a.settingsDropdown(c, pal, "asset-filter", tr("assetsFilter"), label, filterWidth, false, false, entries)
		})
	})
	content.space(10)
	if category == "portrait" && !s.assetManaging {
		overviewNote(c, pal, width, content, a.assetDialogueHint())
	}
	query := searchQuery(s.assetQuery, s.assetPreedit)
	var filtered []scriptAsset
	if !s.assetManaging {
		filtered = append(filtered, scriptAsset{}) // First grid cell opens the importer.
	}
	folders := make(map[string]map[string]bool)
	for _, file := range b.pages[category] {
		if folders[file.stem] == nil {
			folders[file.stem] = make(map[string]bool)
		}
		folders[file.stem][file.folder] = true
		if matchesSettingsText(query, file.id) && (s.assetFilter == 0 || (s.assetFilter == 1) == (len(file.lines) != 0)) {
			filtered = append(filtered, file)
		}
	}
	if !s.paintingOutgoing && len(s.assetSelection) > 0 {
		// A rescan may change usage, replace a file, or remove it entirely.
		remaining := 0
		for _, file := range filtered {
			if !file.external && s.assetSelection[file.file.path] == file.file {
				remaining++
			}
		}
		if remaining != len(s.assetSelection) {
			s.assetSelection = nil
		}
	}
	if len(filtered) == 0 {
		a.centerAssetState(c, pal, width, content, tr("assetsNoResults"))
		return nil
	}
	columns, rowHeight, cellWidth, imageHeight := assetGrid(category, width)
	// Use the settled grid size for the cache while the card animates its width.
	settledWidth := float32(s.width.Target) - 2*settingsContentInset
	_, _, thumbWidth, thumbHeight := assetGrid(category, settledWidth)
	if !s.paintingOutgoing {
		s.assetRows = make([]assetFocusRow, len(filtered))
	}
	for i := 0; i < len(filtered); i += columns {
		files := filtered[i:min(i+columns, len(filtered))]
		top := content.height
		content.add(fmt.Sprintf("asset-row-%d", i/columns), rowHeight, func() {
			ui.Row(c).Size(width, rowHeight).Gap(8).Children(func() {
				for j, file := range files {
					if file.file.path == "" {
						if category == "audio" {
							a.assetAddButton(c, pal, width, 38, category)
						} else {
							a.assetAddButton(c, pal, cellWidth, imageHeight, category)
						}
						continue
					}
					showFolder := len(folders[file.stem]) > 1
					if s.assetManaging {
						if category == "audio" {
							a.assetSelectionTile(c, pal, width, rowHeight, file, i+j, stageAssetKey{})
						} else {
							a.assetSelectionTile(c, pal, cellWidth, rowHeight, file, i+j, assetThumbnailKey(c, file, thumbWidth, thumbHeight))
						}
					} else if category == "audio" {
						a.assetAudioRow(c, pal, width, file, showFolder, i+j)
					} else {
						key := assetThumbnailKey(c, file, thumbWidth, thumbHeight)
						a.assetTile(c, pal, cellWidth, imageHeight, file, i+j, key)
					}
				}
			})
		})
		content.items[len(content.items)-1].virtual = true
		if !s.paintingOutgoing {
			for j, file := range files {
				s.assetRows[i+j] = assetFocusRow{assetKey(file), top, rowHeight, file, columns}
			}
		}
		if category != "audio" {
			content.space(8)
		}
	}
	if !s.assetManaging && len(filtered) == 1 && len(b.pages[category]) > 0 {
		overviewNote(c, pal, width, content, tr("assetsNoResults"))
	}
	return filtered
}

func (a *lab) centerAssetState(c *ui.Context, pal palette, width float32, content *settingsContent, label string) {
	_, windowHeight := c.Size()
	available := min(float32(560), windowHeight-24) - settingsHeaderHeight - 24 - content.height
	content.space(max(0, (available-90)/2))
	a.overviewEmpty(c, pal, width, content, label, settingAction{})
}

func assetGrid(category string, width float32) (columns int, rowHeight, cellWidth, imageHeight float32) {
	if category == "audio" {
		return 1, 44, 0, 0
	}
	columns = 3
	if width < 420 {
		columns = 2
	}
	cellWidth = (width - float32(columns-1)*8) / float32(columns)
	imageHeight = cellWidth * 9 / 16
	if category == "portrait" {
		imageHeight = cellWidth * 4 / 3
	}
	return columns, imageHeight + 34, cellWidth, imageHeight
}

func (a *lab) assetMissingSection(c *ui.Context, pal palette, width float32, content *settingsContent, count int) {
	s := a.settingsPage
	content.add("asset-missing", 26, func() {
		label := counted("assetsMissing", count)
		button := a.settingTextButton(c, pal, "asset-missing", label, func() { s.assetsMissing = !s.assetsMissing })
		direction := ui.KeyRight
		if s.assetsMissing {
			direction = ui.KeyDown
		}
		button.PaddingLeft(16).Draw(func(p *ui.Painter, box ui.Rect) {
			drawSettingsChevron(p, box.X+6, box.Y+box.H/2, direction, pal.speaker)
		})
	})
	if s.assetsMissing {
		snapshotEditor := a.doc.Editor
		snapshotText := snapshotEditor.Text
		staleRefs := !a.assetBrowser.matchesReferences(snapshotEditor, a.projectContext().root(), a.stageConfig)
		for _, ref := range a.assetBrowser.references.assets {
			if ref.file.path != "" {
				continue
			}
			key := "asset-missing-" + ref.resource.kind + "-" + ref.resource.id
			content.add(key, 28, func() {
				b := ui.ButtonBase(c).Key(key).Size(width, 28).Radius(6).Label(ref.resource.id).
					Disabled(staleRefs).Bind(s.focusControl(key, staleRefs)).HandleInput(a.handleApplicationOverlayKey).OnClick(func() {
					if a.doc.Editor != snapshotEditor || a.doc.Editor.Text != snapshotText ||
						!a.assetBrowser.matchesReferences(a.doc.Editor, a.projectContext().root(), a.stageConfig) {
						return
					}
					a.jumpToOverviewUse(key, ref.lines)
				})
				if !staleRefs && b.Hovered() {
					b.Background(pal.text.Alpha(.06))
				}
				b.Children(func() {
					overviewValueRow(c, pal, width, 28, ref.resource.id,
						assetKindLabel(ref.resource.kind)+" · "+assetUseLabel(len(ref.lines)))
				})
			})
		}
	}
	content.space(4)
}

func (a *lab) assetDialogueHint() string {
	e := a.doc.Editor
	index, _, _ := e.DialoguePortrait()
	if index < 0 {
		return tr("assetsNoCurrentDialogue")
	}
	line := e.Script.Lines[index]
	name, _ := e.SpeakerDisplayNameFor(line.Speaker, line.OriginalLocale)
	value := []rune(strings.TrimSpace(e.DialoguePreviewText(index)))
	excerpt := string(value[:min(12, len(value))])
	if len(value) > 12 {
		excerpt += "…"
	}
	return speakerMessage("assetsCurrentDialogue", map[string]any{"name": name, "text": excerpt})
}

func (a *lab) openOverviewPath(path string, reveal bool) {
	if a.window == nil {
		return
	}
	if reveal {
		mygo.Shell.ShowItemInFolder(path)
		return
	}
	if err := mygo.Shell.OpenPath(path); err != nil {
		a.showAssetFileError("assetsFolderError", err)
	}
}

func (a *lab) showAssetFileError(key string, err error) {
	a.showFileToast(speakerMessage(key, map[string]any{"reason": err.Error()}))
	a.files.toast.aboveSettings = true
}

type assetFocusRow struct {
	key         string
	top, height float32
	file        scriptAsset
	columns     int
}

func assetKey(file scriptAsset) string {
	if file.file.path == "" {
		return "asset-add"
	}
	return "asset-" + file.file.path
}

func (a *lab) focusAsset(index int) {
	s := a.settingsPage
	if index < 0 || index >= len(s.assetRows) {
		return
	}
	row := s.assetRows[index]
	s.scroll.revealRow(row.top, row.height)
	s.pendingFocus = s.control(row.key)
	a.ui.Invalidate()
}

func (a *lab) assetInput(ev ui.InputEvent, index int) bool {
	rows := a.settingsPage.assetRows
	if ev.Kind == ui.InputKeyDown && ev.Mods == 0 && index < len(rows) {
		row := rows[index]
		switch ev.Key {
		case ui.KeyUp:
			a.focusAsset(index - row.columns)
		case ui.KeyDown:
			a.focusAsset(index + row.columns)
		case ui.KeyLeft:
			a.focusAsset(index - 1)
		case ui.KeyRight:
			a.focusAsset(index + 1)
		case ui.KeyF2:
			if row.file.file.path == "" || row.file.external {
				return false
			}
			a.openAssetEditor(row.file)
		case ui.KeySpace:
			if a.settingsPage.assetManaging || row.file.kind != "audio" || !a.assetBrowser.matchesPageScope(a.doc.Editor, a.projectContext().root(), a.stageConfig) {
				return false
			}
			a.toggleAssetAudio(row.file)
		default:
			return a.handleApplicationOverlayKey(ev)
		}
		return true
	}
	return a.handleApplicationOverlayKey(ev)
}

func (a *lab) assetTile(c *ui.Context, pal palette, width, height float32, file scriptAsset, index int, thumbnail stageAssetKey) {
	s := a.settingsPage
	snapshot := a.currentAssetSnapshot()
	key := assetKey(file)
	frame := ui.Box(c).Key(key+"-frame").Size(width, height+34)
	hover := frame.Hovered()
	frame.Children(func() {
		ui.Column(c).Size(width, height+34).Children(func() {
			tile := ui.ButtonBase(c).Key(key).Label(file.id).Size(width, height+17).Column().
				Bind(s.focusControl(key)).HandleInput(func(ev ui.InputEvent) bool { return a.assetInput(ev, index) })
			tile.OnClick(func() {
				if snapshot != a.currentAssetSnapshot() || !a.assetBrowser.matchesSnapshot(snapshot) {
					return
				}
				if file.kind == "portrait" && a.assetDialogueIndex() < 0 {
					a.openAssetMenu(key+"-menu", tile.Bounds(), a.assetMenuItems(c, file))
					return
				}
				a.insertAssetForSnapshot(snapshot, file, assetPrimaryKind(file))
			})
			tile.Children(func() {
				a.assetBitmap(c, pal, thumbnail, width, height)
				title := file.id
				if file.primary == "cg" {
					title = "CG · " + title
				}
				ui.Text(c, title).Size(width, 17).FontSize(11).TextColor(pal.text).SingleLine().Ellipsis("…")
			})
			a.assetUseButton(c, pal, key, file, 11, 17, width)
			if !a.menu.open && a.files.confirm == nil && !a.commandPalette.open && !s.paintingOutgoing && tile.Hovered() {
				a.assetBrowser.hovered, a.assetBrowser.hoverAnchor = file, tile.Bounds()
			}
		})
		a.assetMenuButton(c, pal, file, hover, width-26, 2)
	})
}

func (a *lab) renderAssetHover(c *ui.Context, pal palette, width, height float32) {
	b := &a.assetBrowser
	if b.hoverAnchor.W <= 0 {
		b.hoverFile, b.hoverSince = stageFile{}, time.Time{}
		return
	}
	file := b.hovered
	if b.hoverFile != file.file {
		b.hoverFile, b.hoverSince = file.file, time.Time{}
	}
	if !a.chromeHover(c, &b.hoverSince, true) {
		return
	}
	cardWidth := min(float32(240), width-16)
	imgWidth := cardWidth - 10
	imgHeight := imgWidth * 9 / 16
	if file.kind == "portrait" {
		imgHeight = imgWidth * 4 / 3
	}
	imgHeight = min(imgHeight, height-26)
	cardHeight := imgHeight + 10
	anchor := b.hoverAnchor
	x := max(8, min(width-cardWidth-8, anchor.X+(anchor.W-cardWidth)/2))
	y := anchor.Y - cardHeight - 6
	if y < 8 {
		y = min(height-cardHeight-8, anchor.Y+anchor.H+6)
	}
	key := assetThumbnailKey(c, file, imgWidth, imgHeight)
	ui.Overlay(c, func() {
		ui.Box(c).Key("asset-hover-preview").Absolute().Left(x).Top(max(8, y)).Size(cardWidth, cardHeight).
			IgnoreInput(true).Role(ui.RoleTooltip).Padding(5).Radius(8).Background(popupFill(pal)).
			Border(1, pal.text.Alpha(.10)).Shadow(0, 3, 16, 0, ui.Hex("#000000").Alpha(.20)).
			Children(func() { a.assetBitmap(c, pal, key, imgWidth, imgHeight) })
	})
}

func assetThumbnailKey(c *ui.Context, file scriptAsset, width, height float32) stageAssetKey {
	kind := "asset-background"
	if file.kind == "portrait" {
		kind = "asset-portrait"
	}
	return thumbnailKey(c, file.file, kind, width, height)
}

func (a *lab) assetBitmap(c *ui.Context, pal palette, key stageAssetKey, width, height float32) {
	slot := ui.Box(c).Size(width, height).Radius(6).Clip().Background(pal.text.Alpha(.06))
	if a.settingsPage.paintingOutgoing || !a.settingsPage.open {
		return
	}
	if asset, ready := a.assetBrowser.cache.get(key); ready && asset.image != nil {
		slot.Children(func() { ui.Image(c, asset.image).Size(width, height).Fit(ui.Cover).ObjectPosition(.5, 0) })
	}
}

func (a *lab) assetUseButton(c *ui.Context, pal palette, key string, file scriptAsset, size, height, width float32) {
	label := assetUseLabel(len(file.lines))
	ink := pal.speaker
	if len(file.lines) == 0 {
		ink = ink.Alpha(.60)
		ui.Text(c, label).FontSize(size).TextColor(ink).Height(height).SingleLine().Shrink(0)
		return
	}
	snapshotEditor := a.doc.Editor
	snapshotText := snapshotEditor.Text
	staleUses := !a.assetBrowser.matchesPages(snapshotEditor, a.projectContext().root(), a.stageConfig)
	if staleUses {
		ink = ink.Alpha(.60)
	}
	b := ui.ButtonBase(c).Key(key + "-usage").Label(label).Height(height).Shrink(0).AlignSelf(ui.Start).
		Disabled(staleUses).Bind(a.settingsPage.focusControl(key+"-usage", staleUses)).HandleInput(a.handleApplicationOverlayKey).
		OnClick(func() {
			if a.doc.Editor != snapshotEditor || a.doc.Editor.Text != snapshotText ||
				!a.assetBrowser.matchesPages(a.doc.Editor, a.projectContext().root(), a.stageConfig) {
				return
			}
			a.jumpToOverviewUse(key, file.lines)
		})
	if width > 0 {
		b.MaxWidth(width)
	}
	b.Children(func() {
		text := ui.Text(c, label).FontSize(size).TextColor(ink).SingleLine()
		if !staleUses && b.Hovered() {
			text.Underline()
		}
	})
}

func (a *lab) assetAudioRow(c *ui.Context, pal palette, width float32, file scriptAsset, showFolder bool, index int) {
	s, browser := a.settingsPage, &a.assetBrowser
	snapshot := a.currentAssetSnapshot()
	key := assetKey(file)
	frame := ui.Box(c).Key(key+"-frame").Size(width, 44)
	hover := frame.Hovered()
	playing := browser.previewFile.path == file.file.path
	frame.Children(func() {
		ui.Row(c).Size(width-28, 44).Gap(7).AlignItems(ui.Center).Children(func() {
			label := tr("assetsListen")
			if playing {
				label = tr("assetsStop")
			}
			button := ui.ButtonBase(c).Key(key+"-audio").Label(label).Size(28, 28).Shrink(0).Radius(14).
				Border(1, pal.text.Alpha(.16)).Bind(s.focusControl(key + "-audio")).
				HandleInput(func(ev ui.InputEvent) bool {
					if ev.Kind == ui.InputKeyDown && ev.Mods == 0 && ev.Key == ui.KeyEnter {
						a.insertAssetForSnapshot(snapshot, file, assetPrimaryKind(file))
						return true
					}
					return a.assetInput(ev, index)
				}).OnClick(func() {
				if snapshot != a.currentAssetSnapshot() || !a.assetBrowser.matchesSnapshot(snapshot) {
					return
				}
				a.toggleAssetAudio(file)
			})
			if button.Hovered() || playing {
				button.Background(pal.text.Alpha(.08))
			}
			button.Draw(func(p *ui.Painter, box ui.Rect) {
				x, y := box.X+14, box.Y+14
				if playing {
					p.Stroke(ui.Rect{X: x - 4, Y: y - 4, W: 8, H: 8}, pal.text, 1, 1.4)
				} else {
					p.StrokePolyline([][2]float32{{x - 3, y - 5}, {x + 5, y}, {x - 3, y + 5}, {x - 3, y - 5}}, 1.4, pal.text)
				}
			})
			ui.Column(c).Grow(1).MinWidth(0).Children(func() {
				ui.Row(c).AlignItems(ui.Center).Gap(4).Children(func() {
					ui.Text(c, file.id).FontSize(13).SingleLine().MinWidth(0).TextColor(pal.text).Tooltip(file.id)
					if showFolder {
						ui.Text(c, file.folder).FontSize(10).SingleLine().MinWidth(0).TextColor(pal.speaker).Tooltip(file.folder)
					}
				})
				source := assetKindLabel(assetPrimaryKind(file))
				if file.music && file.sound {
					source += " · " + assetKindLabel("sound")
				}
				ui.Text(c, source).FontSize(10).TextColor(pal.speaker).SingleLine()
			})
			a.assetUseButton(c, pal, key, file, 11, 20, 0)
			duration := a.assetDuration(file)
			ui.Text(c, duration).Width(30).Shrink(0).TextAlign(ui.End).FontSize(11).TextColor(pal.speaker)
			a.settingActionButton(c, pal, key, settingAction{name: tr("assetsInsert"), run: func() {
				a.insertAssetForSnapshot(snapshot, file, assetPrimaryKind(file))
			}}, 24, 7, 11).Shrink(0).HandleInput(func(ev ui.InputEvent) bool { return a.assetInput(ev, index) })
		})
		a.assetMenuButton(c, pal, file, hover, width-26, 2)
		if playing && browser.player != nil && browser.player.Duration() > 0 {
			player := browser.player
			duration := player.Duration()
			progress := float32(player.Position()) / float32(duration)
			ui.Box(c).Absolute().Top(38).Left(0).Size(width, 6).
				Draw(func(p *ui.Painter, box ui.Rect) {
					p.Fill(ui.Rect{X: box.X, Y: box.Y + 4, W: box.W * min(1, progress), H: 2}, pal.text, 1)
				}).HandleInput(func(ev ui.InputEvent) bool {
				if ev.Kind == ui.InputPointerDown && ev.Button == 0 && !ev.Canceled && browser.player == player {
					player.Seek(time.Duration(float64(duration) * float64(max(0, min(1, ev.X/width)))))
					return true
				}
				return false
			})
		}
	})
}

func (a *lab) assetDuration(file scriptAsset) string {
	if !a.settingsPage.open || a.settingsPage.paintingOutgoing {
		return ""
	}
	key := stageAssetKey{file: file.file, kind: "duration"}
	if item, ready := a.assetBrowser.cache.get(key); ready && item.duration > 0 {
		seconds := int(item.duration / time.Second)
		return fmt.Sprintf("%d:%02d", seconds/60, seconds%60)
	}
	return ""
}

func assetPrimaryKind(file scriptAsset) string {
	if file.primary != "" {
		return file.primary
	}
	if file.kind != "audio" {
		return file.kind
	}
	if file.music {
		return "music"
	}
	return "sound"
}

func (a *lab) assetDialogueIndex() int {
	index, _, _ := a.doc.Editor.DialoguePortrait()
	return index
}

func (a *lab) assetMenuButton(c *ui.Context, pal palette, file scriptAsset, hover bool, x, y float32) {
	key := assetKey(file) + "-menu"
	s := a.settingsPage
	if !hover && !a.menu.open && !s.control(key).Focused(c) {
		return
	}
	if !hover && a.menu.id != key && !s.control(key).Focused(c) {
		return
	}
	b := ui.ButtonBase(c).Key(key).Label("…").Size(24, 24).Radius(8).
		Border(1, pal.text.Alpha(.15)).Absolute().Left(x).Top(y).Background(popupFill(pal)).
		HasPopup(ui.PopupMenu).Bind(s.focusControl(key)).HandleInput(a.handleApplicationOverlayKey).
		Draw(func(p *ui.Painter, box ui.Rect) {
			x, y := box.X+box.W/2, box.Y+box.H/2
			for _, dx := range []float32{-4, 0, 4} {
				p.Fill(ui.Rect{X: x + dx - 1, Y: y - 1, W: 2, H: 2}, pal.speaker, 1)
			}
		})
	a.bindSettingsMenu(key, b, a.assetMenuItems(c, file))
}

func (a *lab) openAssetMenu(key string, anchor ui.Rect, menu []menuItem) {
	a.openDropdown(key, anchor, menu)
	if a.menu.open && a.menu.id == key {
		a.menu.settings = true
		a.settingsPage.menuFocus = a.settingsPage.control(strings.TrimSuffix(strings.TrimSuffix(key, "-menu"), "-speakers"))
	}
}

func (a *lab) assetMenuItems(c *ui.Context, file scriptAsset) []menuItem {
	var entries []menuItem
	snapshot := a.currentAssetSnapshot()
	validSnapshot := func() bool {
		return snapshot == a.currentAssetSnapshot() && a.assetBrowser.matchesSnapshot(snapshot)
	}
	insert := func(key, kind, id string) menuItem {
		file := file
		file.id = id
		return menuItem{label: tr(key), action: func() { a.insertAssetForSnapshot(snapshot, file, kind) }}
	}
	switch file.kind {
	case "background":
		if file.primary == "cg" {
			entries = append(entries, insert("assetsInsertCG", "cg", file.id))
		} else {
			entries = append(entries, insert("assetsInsertBackground", "background", file.id))
		}
	case "portrait":
		index, _, exists := a.doc.Editor.DialoguePortrait()
		label := "assetsInsertPortrait"
		if exists {
			label = "assetsReplacePortrait"
		}
		entry := insert(label, "portrait", file.id)
		entry.disabled = index < 0
		entries = append(entries, entry, menuItem{label: tr("assetsSetDefault"), action: func() {
			if !validSnapshot() {
				return
			}
			anchor := a.menu.anchor
			entries, _ := a.speakerSettingsState().model()
			var choices []menuItem
			original, _ := a.scriptSettingsLanguages()
			for _, entry := range entries {
				choices = append(choices, menuItem{label: speakerDisplayName(entry, original), disabled: entry.Error != "", action: func() {
					if !validSnapshot() {
						return
					}
					side := entry.PortraitSide
					if !slices.Contains([]string{"left", "center", "right"}, side) {
						side = "left"
					}
					editor := a.doc.Editor
					before := editor.Mode
					text := editor.Text
					a.applySpeakerPortrait(entry.Key, file.id, side)
					if editor.Text != text {
						if before == ktory.TranslationMode {
							a.setMode(ktory.Performance)
						}
						a.revealScriptLineWithFocus(entry.Line, false)
						a.showOverviewToast(a.assetInsertedLabel("portrait", file.id), before)
					}
				}})
			}
			if len(choices) == 0 {
				choices = append(choices, menuItem{label: tr("assetsNoSpeakers"), disabled: true})
			}
			a.openAssetMenu(assetKey(file)+"-speakers", anchor, choices)
		}})
	case "audio":
		switch file.primary {
		case "ambience":
			entries = append(entries, insert("assetsInsertAmbience", "ambience", file.id))
		case "voice":
			entries = append(entries, insert("assetsInsertVoice", "voice", file.id))
		}
		if file.musicID != "" {
			entries = append(entries, insert("assetsInsertMusic", "music", file.musicID))
		}
		if file.soundID != "" {
			entries = append(entries, insert("assetsInsertSound", "sound", file.soundID))
		}
	}
	entries = append(entries, menuItem{label: tr("assetsEdit"), disabled: file.external, action: func() {
		if validSnapshot() {
			a.openAssetEditor(file)
		}
	}})
	services := c.Services()
	return append(entries, menuItem{label: tr("assetsCopyID"), action: func() {
		if validSnapshot() {
			services.WriteClipboard(file.id)
		}
	}},
		menuItem{label: tr("assetsReveal"), action: func() {
			if validSnapshot() {
				a.openOverviewPath(file.file.path, true)
			}
		}})
}

func (a *lab) assetInsertedLabel(kind, id string) string {
	return speakerMessage("assetsInserted", map[string]any{"kind": assetKindLabel(kind), "id": id})
}

var assetTagNames = map[string]string{
	"background": "bg", "portrait": "portrait", "cg": "cg", "music": "playBgm",
	"sound": "playSe", "ambience": "playAmbience", "voice": "voice",
}

func (a *lab) insertAssetForSnapshot(snapshot assetSnapshot, file scriptAsset, kind string) {
	current := a.currentAssetSnapshot()
	if snapshot != current || !a.assetBrowser.matchesSnapshot(current) {
		return
	}
	a.insertAsset(file, kind)
}

func (a *lab) insertAsset(file scriptAsset, kind string) {
	if a.client.marked != nil {
		return
	}
	if a.settingsPage.open && a.settingsPage.category == "assets" &&
		!a.assetBrowser.matchesPageScope(a.doc.Editor, a.projectContext().root(), a.stageConfig) {
		return
	}
	e := a.doc.Editor
	before := e.Mode
	var line int
	var changed bool
	if kind == "portrait" {
		line, changed = e.SetDialoguePortrait(file.id)
	} else {
		name := assetTagNames[kind]
		if name == "" {
			return
		}
		line, changed = e.InsertStageAsset(name, file.id)
	}
	if changed {
		if before == ktory.TranslationMode {
			a.setMode(ktory.Performance)
		}
		a.revealScriptLineWithFocus(line, false)
		a.showOverviewToast(a.assetInsertedLabel(kind, file.id), before)
	}
}
