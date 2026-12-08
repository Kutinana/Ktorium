package main

import (
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
	"ktorium/internal/history"
)

type historyListResult struct {
	snapshots []history.Snapshot
	summaries []history.Summary
	other     bool
	err       error
}

type historyNameDialog struct {
	open, focus           bool
	title, value, preedit string
	choose                func(string)
	doc                   *ktory.Document
	path                  string
	motion                overlayMotion
}

type historyEditKey struct{ path, file string }

type historyEdit struct {
	after, saved history.Snapshot
	done         chan struct{}
	err          error
}

type historySettingsPage struct {
	edits  map[historyEditKey]*historyEdit
	path   string
	list   historyListResult
	ready  bool
	task   <-chan historyListResult
	dialog historyNameDialog
	detail historyDetail
}

func (s *historySettingsPage) refreshList() {
	s.ready, s.task = false, nil
}

func (a *lab) historyDetailOpen() bool {
	s := a.settingsPage
	return s != nil && s.open && s.category == "history" && s.child != 0 &&
		s.history.detail.doc == a.doc && s.history.detail.path == a.doc.Path
}

func (a *lab) syncSettingsHistory(c *ui.Context) {
	page := a.settingsPage
	s := &page.history
	path := a.doc.Path
	if s.path != path {
		s.path, s.list = path, historyListResult{}
		s.refreshList()
	}
	if page.category == "history" && page.child != 0 {
		if !a.historyDetailOpen() {
			a.backSettingsPage()
		} else {
			a.syncHistoryComparison(c)
			return
		}
	}
	if path == "" || page.category != "" && page.category != "history" {
		return
	}
	if s.task != nil {
		select {
		case s.list = <-s.task:
			s.ready, s.task = true, nil
		default:
		}
	}
	if s.ready || s.task != nil {
		return
	}
	root, err := a.settingsDirectory()
	if err != nil {
		s.list, s.ready = historyListResult{err: err}, true
		return
	}
	task := make(chan historyListResult, 1)
	s.task = task
	recovery, services := a.recovery, c.Services()
	go func() {
		defer recovery.recoverPanic("history scan")
		snapshots, err := history.Load(root, path)
		result := historyListResult{snapshots: snapshots, err: err}
		if err == nil && len(snapshots) != 0 {
			result.summaries, result.err = history.Summarize(root, path, snapshots)
		}
		if err == nil && len(snapshots) == 0 {
			result.other, result.err = history.HasOther(root, path)
		}
		task <- result
		services.Invalidate()
	}()
}

func (a *lab) historySummary() string {
	count := len(a.settingsPage.history.list.snapshots)
	if count == 0 {
		return tr("historyNone")
	}
	return counted("historyCount", count)
}

func historySnapshotName(s history.Snapshot) string {
	if s.Name != "" {
		return s.Name
	}
	switch s.Source {
	case history.Manual:
		return tr("historyManual")
	case history.BeforeRestore:
		return tr("historyBeforeRestore")
	default:
		return tr("historySaveBackup")
	}
}

func historyFullTime(at time.Time) string { return at.Local().Format("2006-01-02 15:04:05") }

func historyRestoreTime(at, now time.Time) string {
	at, now = at.Local(), now.Local()
	if history.DayOf(at, now) == history.Today {
		return tr("historyToday") + " " + at.Format("15:04")
	}
	return historyRelativeTime(at, now)
}

func historyRelativeTime(at, now time.Time) string {
	at, now = at.Local(), now.Local()
	switch history.DayOf(at, now) {
	case history.Today:
		since := now.Sub(at)
		switch {
		case since < time.Minute:
			return tr("historyJustNow")
		case since < time.Hour:
			return counted("historyMinutesAgo", int(since/time.Minute))
		default:
			return counted("historyHoursAgo", int(since/time.Hour))
		}
	case history.Yesterday:
		return historyMessage("historyYesterdayAt", "time", at.Format("15:04"))
	default:
		return at.Format("2006-01-02 15:04")
	}
}

func historyMessage(key, field string, value any) string {
	return scriptLanguageMessage(key, map[string]any{field: value})
}

func historyListChange(summary history.Summary) string {
	if summary.Oldest {
		return counted("historyWordTotal", summary.Total)
	}
	if summary.Added == 0 && summary.Removed == 0 {
		return tr("historyNoWordChanges")
	}
	change := scriptLanguageMessage("historyWordChange", map[string]any{
		"added": summary.Added, "removed": summary.Removed,
	})
	if summary.Sections > 0 {
		section := historySectionName(summary.FirstSection)
		if summary.Sections == 1 {
			change += " · " + historyMessage("historySection", "section", section)
		} else {
			change += " · " + scriptLanguageMessage("historySections", map[string]any{
				"section": section, "count": summary.Sections,
			})
		}
	}
	return change
}

func (a *lab) historySettings(c *ui.Context, pal palette, left, top, width, height float32, content *settingsContent) float32 {
	if a.settingsPage.child != 0 {
		return a.historyDetailSettings(c, pal, left, top, width, height, content)
	}
	if a.doc.Path == "" {
		content.add("history-untitled", 86, func() {
			ui.Column(c).Width(width).Height(86).Gap(10).AlignItems(ui.Center).Justify(ui.Center).Children(func() {
				ui.Text(c, tr("historyUntitled")).FontSize(13).TextColor(pal.speaker).TextAlign(ui.Center)
				a.settingButton(c, pal, "history-save-as", settingAction{name: tr("historySaveAs"), run: a.saveAs}).AlignSelf(ui.Center)
			})
		})
		return 0
	}
	topOffset := float32(68)
	if !a.files.state.Settings.Backup {
		topOffset += 22
	}
	ui.Column(c).Key("history-list-top").Absolute().Left(left).Top(top).Size(width, topOffset).Gap(5).Children(func() {
		a.settingButton(c, pal, "history-create", settingAction{name: tr("commandFileSnapshot"), run: a.openManualSnapshot})
		if !a.files.state.Settings.Backup {
			ui.Text(c, tr("historyBackupOff")).Height(17).FontSize(11).TextColor(pal.speaker).SingleLine()
		}
		ui.Row(c).Height(30).Radius(6).PaddingX(8).AlignItems(ui.Center).Background(pal.text.Alpha(.05)).Children(func() {
			ui.Text(c, tr("historyCurrent")).Grow(1).FontSize(13).TextColor(pal.text)
			label := tr("historySaved")
			if a.doc.Dirty() {
				label = tr("historyUnsaved")
			}
			ui.Text(c, label).FontSize(11).TextColor(pal.speaker)
		})
	})
	content.space(8)
	s := &a.settingsPage.history
	switch {
	case s.list.err != nil:
		a.historyReadError(c, pal, content, func() {
			s.list.err = nil
			s.refreshList()
		})
	case !s.ready && len(s.list.snapshots) == 0:
		a.historyNotice(c, pal, content, "historyReading")
	case len(s.list.snapshots) == 0:
		a.historyNotice(c, pal, content, "historyNone")
		if s.list.other {
			content.add("history-other-path", 38, func() {
				ui.Text(c, tr("historyOtherPath")).Width(width).FontSize(12).TextColor(pal.speaker)
			})
		}
	default:
		now := a.fileNow()
		var last history.Day
		for i, snapshot := range s.list.snapshots {
			day := history.DayOf(snapshot.At.Local(), now.Local())
			if i == 0 || day != last {
				if i != 0 {
					content.space(8)
				}
				key := "historyEarlier"
				switch day {
				case history.Today:
					key = "historyToday"
				case history.Yesterday:
					key = "historyYesterday"
				}
				content.heading(c, pal, tr(key))
				last = day
			}
			var summary history.Summary
			if i < len(s.list.summaries) {
				summary = s.list.summaries[i]
			}
			content.add(historyRowKey(snapshot), 48, func() {
				a.historySnapshotRow(c, pal, width, i, snapshot, summary, now)
			})
		}
	}
	content.space(8)
	content.add("history-folder", 24, func() {
		a.settingTextButton(c, pal, "history-folder", tr("settingsOpenBackups"), a.openBackups)
	})
	return topOffset
}

func (a *lab) historyNotice(c *ui.Context, pal palette, content *settingsContent, key string) {
	content.add(key, 26, func() {
		ui.Text(c, tr(key)).Height(24).FontSize(13).TextColor(pal.speaker)
	})
}

func (a *lab) historyReadError(c *ui.Context, pal palette, content *settingsContent, retry func()) {
	content.add("history-read-error", 32, func() {
		ui.Row(c).FillWidth().Height(32).AlignItems(ui.Center).Gap(8).Children(func() {
			ui.Text(c, tr("historyReadError")).FontSize(13).TextColor(pal.speaker)
			a.settingTextButton(c, pal, "history-retry", messages().FileRetry(), func() {
				retry()
				c.AnimationFrame()
			})
		})
	})
}

func historyRowKey(snapshot history.Snapshot) string { return "history-entry-" + snapshot.File }

func (a *lab) historySnapshotRow(c *ui.Context, pal palette, width float32, index int, snapshot history.Snapshot, summary history.Summary, now time.Time) {
	s := a.settingsPage
	edit, pending := s.history.edits[historyEditKey{a.doc.Path, snapshot.File}]
	if pending {
		snapshot = edit.after
	}
	key, name := historyRowKey(snapshot), historySnapshotName(snapshot)
	frame := ui.Box(c).Key(key+"-frame").Size(width, 46)
	hover := frame.Hovered()
	frame.Children(func() {
		row := ui.ButtonBase(c).Key(key).Label(name).Size(width, 46).Radius(6).HasPopup(ui.PopupDialog).
			Bind(s.focusControl(key)).HandleInput(a.handleApplicationOverlayKey).
			OnClick(func() { a.openHistoryDetail(index, snapshot) })
		if hover {
			row.Background(pal.text.Alpha(.06))
		}
		row.Children(func() {
			ui.Column(c).Width(max(1, width-44)).PaddingY(5).Gap(2).Children(func() {
				ui.Row(c).AlignItems(ui.Center).Gap(5).Children(func() {
					if snapshot.Pinned {
						ui.Box(c).Size(13, 13).Shrink(0).Tooltip(tr("historyPinned")).Draw(func(p *ui.Painter, box ui.Rect) {
							x, y := box.X, box.Y
							p.StrokePolyline([][2]float32{{x + 4, y + 2}, {x + 10, y + 2}, {x + 9, y + 6}, {x + 11, y + 9}, {x + 3, y + 9}, {x + 5, y + 6}, {x + 4, y + 2}}, 1, pal.speaker)
							p.StrokePolyline([][2]float32{{x + 7, y + 9}, {x + 7, y + 12}}, 1, pal.speaker)
						})
					}
					ui.Text(c, name).FontSize(13).FontWeight(600).TextColor(pal.text).Grow(1).MinWidth(0).SingleLine().Ellipsis("…")
					ui.Text(c, historyRelativeTime(snapshot.At, now)).FontSize(11).TextColor(pal.speaker).SingleLine().Tooltip(historyFullTime(snapshot.At))
				})
				ui.Text(c, historyListChange(summary)).FontSize(11).TextColor(pal.speaker).SingleLine().Ellipsis("…")
			})
		})
		menuKey := key + "-menu"
		ref := s.focusControl(menuKey)
		button := ui.ButtonBase(c).Key(menuKey).Absolute().Right(4).Top(10).Size(25, 25).Radius(6).
			Label(tr("historyOptions")).HasPopup(ui.PopupMenu).Bind(ref).HandleInput(a.handleApplicationOverlayKey)
		if !hover && !button.Focused() && !(a.menu.open && a.menu.id == menuKey) {
			button.Opacity(0)
		} else if button.Hovered() {
			button.Background(pal.text.Alpha(.08))
		}
		button.Children(func() {
			ui.Text(c, "…").TextColor(pal.speaker).FontSize(15).TextAlign(ui.Center).Fill()
		}).OnClick(func() {
			a.openHistorySnapshotMenu(snapshot, menuKey, button.Bounds(), ref)
		})
	})
}

func (a *lab) openHistorySnapshotMenu(snapshot history.Snapshot, key string, bounds ui.Rect, ref *ui.Handle) {
	path := a.doc.Path
	pin := "historyPin"
	if snapshot.Pinned {
		pin = "historyUnpin"
	}
	a.openDropdown(key, bounds, []menuItem{
		{label: tr("historyRename"), action: func() {
			a.openHistoryNameDialog(tr("historyRename"), snapshot.Name, func(name string) {
				a.editHistorySnapshot(path, snapshot, name, snapshot.Pinned)
			})
		}},
		{label: tr(pin), action: func() {
			a.editHistorySnapshot(path, snapshot, snapshot.Name, !snapshot.Pinned)
		}},
		{label: tr("historyDelete"), disabled: a.settingsPage.history.edits[historyEditKey{path, snapshot.File}] != nil, action: func() { a.confirmDeleteHistorySnapshot(path, snapshot.File) }},
	})
	if a.menu.open {
		a.menu.settings = true
		a.settingsPage.menuFocus = ref
	}
}

func (a *lab) editHistorySnapshot(path string, snapshot history.Snapshot, name string, pinned bool) {
	s := &a.settingsPage.history
	key := historyEditKey{path, snapshot.File}
	if path != a.doc.Path {
		return
	}
	root, err := a.settingsDirectory()
	if err != nil {
		a.historyListUpdated(err, "historyUpdateError")
		return
	}
	after := snapshot
	after.Name, after.Pinned = strings.TrimSpace(name), pinned
	if after == snapshot {
		return
	}
	if s.edits == nil {
		s.edits = make(map[historyEditKey]*historyEdit)
	}
	previous := s.edits[key]
	edit := &historyEdit{after: after, done: make(chan struct{})}
	s.edits[key] = edit
	services := a.ui
	go func() {
		// Preserve the order of quick edits to the same snapshot.
		edit.saved = snapshot
		if previous != nil {
			<-previous.done
			edit.saved = previous.saved
		}
		edit.err = history.Edit(root, path, edit.saved, after.Name, after.Pinned)
		if edit.err == nil {
			edit.saved = after
		}
		close(edit.done)
		services.Invalidate()
	}()
	a.ui.Invalidate()
}

// The visible row uses the proposed metadata while the index is being written.
// Complete on the UI thread, including when the inspector has been dismissed.
func (a *lab) finishHistoryEdits(wait bool) {
	s := &a.settingsPage.history
	for key, edit := range s.edits {
		if wait {
			<-edit.done
		} else {
			select {
			case <-edit.done:
			default:
				continue
			}
		}
		delete(s.edits, key)
		settled := edit.saved
		if edit.err != nil {
			a.showFileToast(filepath.Base(key.path) + " · " + tr("historyUpdateError"))
			a.files.toast.aboveSettings = a.settingsPage.open
		}
		if s.detail.path == key.path && s.detail.snapshot.File == key.file {
			s.detail.snapshot = settled
		}
		if s.path == key.path {
			for i := range s.list.snapshots {
				if s.list.snapshots[i].File == key.file {
					s.list.snapshots[i] = settled
					break
				}
			}
			// Discard any scan that began before this write. The next scan
			// also reflects pruning and changes made by another window.
			s.refreshList()
		}
	}
}

func (a *lab) confirmDeleteHistorySnapshot(path, file string) {
	if a.files.confirm != nil || a.doc.Path != path {
		return
	}
	a.files.confirm = &fileConfirmation{Title: tr("historyDeleteQuestion"), Primary: tr("historyDelete"), run: func() {
		if a.doc.Path != path {
			return
		}
		root, err := a.settingsDirectory()
		if err == nil {
			err = history.Delete(root, path, file)
		}
		a.historyListUpdated(err, "historyDeleteError")
	}}
	a.ui.Invalidate()
}

func (a *lab) historyListUpdated(err error, errorKey string) {
	if err != nil {
		a.showFileToast(tr(errorKey))
		a.files.toast.aboveSettings = a.settingsPage.open
		return
	}
	a.settingsPage.history.refreshList()
	a.ui.Invalidate()
}

func (a *lab) openManualSnapshot() {
	a.openSettingsPage("history", "")
	if a.doc.Path == "" {
		return
	}
	a.openHistoryNameDialog(tr("commandFileSnapshot"), "", func(name string) {
		doc := a.doc
		doc.Editor.FinishWritingInput()
		root, err := a.settingsDirectory()
		if err == nil {
			var created bool
			created, err = history.Create(root, doc.Path, doc.Editor.Text, name, history.Manual, a.fileNow())
			if err == nil && !created {
				a.showFileToast(tr("historyUnchanged"))
				a.files.toast.aboveSettings = true
				return
			}
		}
		a.historyListUpdated(err, "historyWriteError")
	})
}

func (a *lab) openHistoryNameDialog(title, initial string, choose func(string)) {
	a.settingsPage.history.dialog = historyNameDialog{
		open: true, focus: true, title: title, value: initial, choose: choose, doc: a.doc, path: a.doc.Path,
	}
	a.ui.Invalidate()
}

func (a *lab) renderHistoryNameDialog(c *ui.Context, pal palette) {
	s := a.settingsPage
	dialog := &s.history.dialog
	if !s.open || s.category != "history" || s.child != 0 || dialog.doc != a.doc || dialog.path != a.doc.Path {
		dialog.open = false
	}
	if !dialog.open && dialog.motion.fade.Value == 0 {
		*dialog = historyNameDialog{}
		return
	}
	choose := func() {
		if dialog.open && dialog.preedit == "" {
			dialog.open = false
			dialog.choose(strings.TrimSpace(dialog.value))
			a.ui.Invalidate()
		}
	}
	a.scriptSettingsDialogLook(c, pal, &dialog.open, &dialog.motion, "history-name-dialog", dialog.title, 360, func(width float32) {
		label := tr("historyName")
		input := ui.TextInputBase(c, &dialog.value).Label(label).Placeholder(label).Size(width, 30).Radius(6).PaddingX(8).
			FontSize(13).Background(popupFill(pal)).Border(1, pal.text.Alpha(.40)).FocusRing(false).
			TextColor(pal.text).CaretColor(pal.text).ObserveInput(func(ev ui.InputEvent) { trackSearchPreedit(ev, &dialog.preedit) }).
			HandleInput(func(ev ui.InputEvent) bool {
				if ev.Kind == ui.InputKeyDown && ev.Mods == 0 && ev.Key == ui.KeyEnter && dialog.preedit == "" {
					choose()
					return true
				}
				return false
			})
		if dialog.focus {
			input.Focus()
			dialog.focus = false
		}
		ui.Row(c).Height(30).Gap(6).Justify(ui.End).Children(func() {
			barButton(c, tr("settingsCancel"), pal, false, func() { dialog.open = false })
			barButton(c, tr("commandFileSave"), pal, true, choose)
		})
	})
}
