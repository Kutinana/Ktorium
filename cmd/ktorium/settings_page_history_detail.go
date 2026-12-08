package main

import (
	"sort"
	"strconv"

	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/editor"
	ktory "ktorium"
	"ktorium/internal/history"
)

type historyComparison struct {
	current, snapshot string
	buffer            *editor.Buffer
	diff              history.Diff
	layout            historyDiffLayout
	err               error
}

type historyDetail struct {
	doc      *ktory.Document
	path     string
	snapshot history.Snapshot
	result   *historyComparison
	task     <-chan historyComparison
	fullView *editor.State
	full     bool
	hunk     int
	expanded map[int]bool
	layout   historyDiffLayout
}

func (a *lab) openHistoryDetail(index int, snapshot history.Snapshot) {
	if a.doc.Path == "" {
		return
	}
	a.doc.Editor.FinishWritingInput()
	a.navigateSettings(settingsTarget{category: "history", child: index + 1}, 1, historyRowKey(snapshot))
	a.settingsPage.history.detail = historyDetail{doc: a.doc, path: a.doc.Path, snapshot: snapshot}
}

func (a *lab) syncHistoryComparison(c *ui.Context) {
	detail := &a.settingsPage.history.detail
	current := a.doc.Editor.Text
	if detail.task != nil {
		select {
		case result := <-detail.task:
			detail.result, detail.task = &result, nil
			detail.hunk, detail.expanded = 0, nil
			detail.layout = result.layout
		default:
			return
		}
	}
	if detail.result != nil && (detail.result.err != nil || detail.result.current == current) {
		return
	}
	root, err := a.settingsDirectory()
	if err != nil {
		detail.result = &historyComparison{err: err}
		return
	}
	request := make(chan historyComparison, 1)
	detail.task = request
	path, file, previous := detail.path, detail.snapshot.File, detail.result
	recovery, services := a.recovery, c.Services()
	go func() {
		defer recovery.recoverPanic("history detail")
		result := historyComparison{current: current}
		if previous == nil {
			result.snapshot, result.err = history.Read(root, path, file)
			if result.err == nil {
				result.buffer = editor.NewBuffer(result.snapshot)
			}
		} else {
			result.snapshot, result.buffer = previous.snapshot, previous.buffer
		}
		if result.err == nil && result.current != result.snapshot {
			result.diff = history.Compare(result.snapshot, current)
			result.layout = newHistoryDiffLayout(result.diff, nil)
		}
		request <- result
		services.Invalidate()
	}()
}

func (d *historyDetail) comparison(current string) *historyComparison {
	if d.result == nil || d.result.err == nil && d.result.current != current {
		return nil
	}
	return d.result
}

func historySectionName(name string) string {
	if name == "" {
		return tr("historyOpening")
	}
	return name
}

func (a *lab) historyRestoreButton(c *ui.Context, pal palette) {
	detail := &a.settingsPage.history.detail
	result := detail.comparison(a.doc.Editor.Text)
	disabled := result == nil || result.err != nil || result.current == result.snapshot
	a.settingActionButton(c, pal, "history-restore", settingAction{name: tr("historyRestoreAll"), run: a.confirmRestoreHistory},
		26, 8, 12, disabled).Shrink(0)
}

func (a *lab) historyDetailSettings(c *ui.Context, pal palette, left, top, width, height float32, content *settingsContent) float32 {
	detail := &a.settingsPage.history.detail
	result := detail.comparison(a.doc.Editor.Text)
	a.renderHistoryDiffToolbar(c, pal, detail, result, left, top, width)
	const barHeight = 37
	switch {
	case result == nil:
		a.historyNotice(c, pal, content, "historyComparing")
	case result.err != nil:
		a.historyNotice(c, pal, content, "historyReadError")
	case detail.full:
		if result.current == result.snapshot {
			a.historyNotice(c, pal, content, "historyIdentical")
		}
		rawHeight := max(0, height-top-barHeight-12-content.height)
		content.add("history-full-source", rawHeight, func() {
			a.renderHistoryFullSource(c, pal, detail, result, width, rawHeight)
		})
	case result.current == result.snapshot:
		a.historyNotice(c, pal, content, "historyIdentical")
	default:
		a.historyDiffContent(c, pal, detail, result, width, content)
	}
	return barHeight
}

func (a *lab) renderHistoryDiffToolbar(c *ui.Context, pal palette, d *historyDetail, result *historyComparison, left, top, width float32) {
	total := 0
	if result != nil {
		total = len(result.diff.Hunks)
	}
	ui.Row(c).Absolute().Left(left).Top(top).Size(width, 28).AlignItems(ui.Center).Gap(5).Children(func() {
		ui.Row(c).Height(26).AlignItems(ui.Center).Radius(7).Background(pal.text.Alpha(.06)).Children(func() {
			for _, mode := range []struct {
				key  string
				full bool
			}{{"historyChanges", false}, {"historyFull", true}} {
				label := tr(mode.key)
				button := ui.ButtonBase(c).Key(mode.key).Label(label).FontSize(12).Radius(6).
					Height(26).Width(settingLabelWidth(c, label, 12) + 16).
					Bind(a.settingsPage.focusControl(mode.key)).HandleInput(a.handleApplicationOverlayKey).
					Selected(d.full == mode.full).OnClick(func() {
					if d.full != mode.full {
						d.full = mode.full
						a.settingsPage.scroll.reset()
						a.ui.Invalidate()
					}
				})
				if d.full == mode.full {
					button.Background(pal.text.Alpha(.11))
				} else if button.Hovered() {
					button.Background(pal.text.Alpha(.06))
				}
				button.Children(func() { ui.Text(c, label).FontSize(12).TextColor(pal.text) })
			}
		})
		a.settingsArrow(c, pal, "history-prev", tr("historyPrevious"), ui.KeyUp, d.full || d.hunk <= 0, func() { a.jumpHistoryHunk(-1) })
		a.settingsArrow(c, pal, "history-next", tr("historyNext"), ui.KeyDown, d.full || d.hunk+1 >= total, func() { a.jumpHistoryHunk(1) })
		ui.Box(c).Grow(1)
		if total != 0 {
			ui.Text(c, scriptLanguageMessage("historyLocation", map[string]any{"current": d.hunk + 1, "total": total})).
				FontSize(11).TextColor(pal.speaker).SingleLine()
		}
	})
}

func (a *lab) jumpHistoryHunk(delta int) {
	detail := &a.settingsPage.history.detail
	result := detail.comparison(a.doc.Editor.Text)
	if detail.full || result == nil || result.err != nil || len(result.diff.Hunks) == 0 {
		return
	}
	detail.hunk = min(len(result.diff.Hunks)-1, max(0, detail.hunk+delta))
	a.settingsPage.reveal = historyHunkKey(detail.hunk)
	a.ui.Invalidate()
}

func (a *lab) renderHistoryFullSource(c *ui.Context, pal palette, detail *historyDetail, result *historyComparison, width, height float32) {
	if detail.fullView == nil || detail.fullView.Buffer != result.buffer {
		font := sourceFont()
		font.Size = 12
		detail.fullView = &editor.State{
			Buffer: result.buffer, ReadOnly: true, Font: font, LineHeight: 1.6, SoftWrap: true,
			NoFolding: true, NoActiveLine: true, NoScrollPastEnd: true, NoIndentGuides: true,
			Label: tr("historyFull"), OnInput: a.handleApplicationOverlayKey,
		}
	}
	detail.fullView.Theme = &editor.Theme{Background: popupFill(pal), Text: pal.text, LineNumber: pal.speaker}
	c.Key("history-source-editor")
	editor.View(c, detail.fullView).Size(width, height).
		Bind(a.settingsPage.focusControl("history-source-editor"))
}

func historyHunkKey(index int) string { return "history-hunk-" + strconv.Itoa(index) }

const (
	historyLineHeight float32 = 21
	historyFoldHeight float32 = 28
	historyHunkHeight float32 = 31
)

type historyDiffSlot struct {
	row       int
	y, height float32
	header    bool
}

type historyDiffLayout struct {
	slots  []historyDiffSlot
	hunks  map[string]settingsContentItem
	height float32
}

func newHistoryDiffLayout(diff history.Diff, expanded map[int]bool) historyDiffLayout {
	layout := historyDiffLayout{hunks: make(map[string]settingsContentItem, len(diff.Hunks))}
	add := func(index int, height float32, header bool) {
		layout.slots = append(layout.slots, historyDiffSlot{index, layout.height, height, header})
		layout.height += height
	}
	previousHunk := -1
	for index, row := range diff.Rows {
		if row.Hunk >= 0 && row.Hunk != previousHunk {
			key := historyHunkKey(row.Hunk)
			layout.hunks[key] = settingsContentItem{id: key, y: layout.height, height: historyHunkHeight}
			add(index, historyHunkHeight, true)
		}
		previousHunk = row.Hunk
		switch {
		case row.Kind != history.Folded:
			add(index, historyLineHeight, false)
		case expanded[index]:
			add(index, historyLineHeight*float32(len(row.Hidden)), false)
		default:
			add(index, historyFoldHeight, false)
		}
	}
	return layout
}

func (l historyDiffLayout) slotAt(y float32) int {
	return sort.Search(len(l.slots), func(i int) bool { return l.slots[i].y+l.slots[i].height > y })
}

func (a *lab) historyDiffContent(c *ui.Context, pal palette, detail *historyDetail, result *historyComparison, width float32, content *settingsContent) {
	layout := detail.layout
	content.height = layout.height
	content.revealRow = func(key string) (settingsContentItem, bool) {
		item, found := layout.hunks[key]
		return item, found
	}
	content.visibleRows = func(offset, height, pointerY float32) []settingsContentItem {
		hoverHunk := -1
		if pointerY >= 0 {
			if i := layout.slotAt(pointerY); i < len(layout.slots) {
				hoverHunk = result.diff.Rows[layout.slots[i].row].Hunk
			}
		}
		var visible settingsContent
		for _, slot := range layout.slots[layout.slotAt(offset):] {
			if slot.y >= offset+height {
				break
			}
			visible.height = slot.y
			index := slot.row
			row := result.diff.Rows[index]
			switch {
			case slot.header:
				a.historyHunkHeader(c, pal, width, result, row.Hunk, hoverHunk == row.Hunk, &visible)
			case row.Kind != history.Folded:
				addHistoryDiffRow(c, pal, &visible, width, rowIndexKey(index), row)
			case !detail.expanded[index]:
				visible.add("history-fold-"+strconv.Itoa(index), historyFoldHeight, func() {
					a.settingTextButton(c, pal, "history-expand-"+strconv.Itoa(index), counted("historyOmitted", row.Omitted), func() {
						if detail.expanded == nil {
							detail.expanded = make(map[int]bool)
						}
						detail.expanded[index] = true
						detail.layout = newHistoryDiffLayout(result.diff, detail.expanded)
						a.ui.Invalidate()
					})
				})
			default:
				first := max(0, int((offset-slot.y)/historyLineHeight))
				visible.height += historyLineHeight * float32(first)
				for i := first; i < len(row.Hidden) && visible.height < offset+height; i++ {
					addHistoryDiffRow(c, pal, &visible, width, rowIndexKey(index)+"-"+strconv.Itoa(i), row.Hidden[i])
				}
			}
		}
		return visible.items
	}
}

func rowIndexKey(index int) string { return "history-line-" + strconv.Itoa(index) }

func (a *lab) historyHunkHeader(c *ui.Context, pal palette, width float32, result *historyComparison, index int, hovered bool, content *settingsContent) {
	key := historyHunkKey(index)
	content.add(key, historyHunkHeight, func() {
		row := ui.Row(c).Size(width, historyHunkHeight-2).Radius(5).PaddingX(6).AlignItems(ui.Center)
		row.Children(func() {
			section := historySectionName(result.diff.Hunks[index].Section)
			ui.Text(c, section).Grow(1).MinWidth(0).FontSize(11).TextColor(pal.speaker).SingleLine().Ellipsis("…")
			button := a.settingActionButton(c, pal, key+"-restore",
				settingAction{name: tr("historyRestorePart"), run: func() { a.restoreHistoryPart(result, index) }}, 22, 6, 11)
			if !hovered && !button.Focused() {
				button.Opacity(0)
			}
		})
	})
}

func addHistoryDiffRow(c *ui.Context, pal palette, content *settingsContent, width float32, key string, row history.DiffRow) {
	content.add(key, historyLineHeight, func() {
		removed, added := row.Kind == history.Removed, row.Kind == history.Added
		var tint ui.Color
		switch {
		case removed:
			tint = errorInk(pal.dark)
		case added && pal.dark:
			tint = ui.Hex("#70C98B")
		case added:
			tint = ui.Hex("#258448")
		}
		body := ui.Row(c).Size(width, historyLineHeight).Clip().AlignItems(ui.Center).PaddingX(4)
		if row.Changes == nil && (removed || added) {
			body.Background(tint.Alpha(.14))
		}
		body.Children(func() {
			line := row.NewLine
			if removed {
				line = row.OldLine
			}
			number := strconv.Itoa(line)
			ui.Text(c, number).Width(45).Shrink(0).FontSize(11).TextColor(pal.speaker).TextAlign(ui.End).PaddingRight(8)
			font := sourceFont()
			font.Size = 12
			spans := historyLineSpans(row, tint, pal.text, removed)
			text := ui.RichText(c, spans...).Font(font.Family).FontSize(font.Size).NoWrap().Grow(1).MinWidth(0).Selectable()
			if row.Text != "" {
				text.Tooltip(row.Text)
			}
		})
	})
}

func historyLineSpans(row history.DiffRow, tint, foreground ui.Color, removed bool) []ui.Span {
	if row.Changes == nil {
		return []ui.Span{{Text: row.Text, Color: foreground, Strikethrough: removed}}
	}
	spans := make([]ui.Span, 0, 2*len(row.Changes)+1)
	at := 0
	for _, part := range row.Changes {
		if at < part.Start {
			spans = append(spans, ui.Span{Text: row.Text[at:part.Start], Color: foreground})
		}
		spans = append(spans, ui.Span{Text: row.Text[part.Start:part.End], Color: foreground, Background: tint.Alpha(.22), Strikethrough: removed})
		at = part.End
	}
	if at < len(row.Text) {
		spans = append(spans, ui.Span{Text: row.Text[at:], Color: foreground})
	}
	return spans
}

func (a *lab) confirmRestoreHistory() {
	if a.files.confirm != nil || !a.historyDetailOpen() {
		return
	}
	detail := &a.settingsPage.history.detail
	result := detail.comparison(a.doc.Editor.Text)
	if result == nil || result.err != nil || result.current == result.snapshot {
		return
	}
	snapshot := detail.snapshot
	a.files.confirm = &fileConfirmation{
		Title: tr("historyRestoreQuestion"), Detail: tr("historyRestoreDetail"), Primary: tr("historyRestore"),
		run: func() {
			if !a.canApplyHistoryComparison(result) || !a.recordBeforeHistoryRestore() {
				return
			}
			if a.doc.RestoreSnapshot(result.snapshot) {
				a.closeSettingsPage()
				a.historyRestoreToast(historyMessage("historyRestored", "time", historyRestoreTime(snapshot.At, a.fileNow())))
			}
		},
	}
	a.ui.Invalidate()
}

func (a *lab) canApplyHistoryComparison(result *historyComparison) bool {
	detail := &a.settingsPage.history.detail
	return a.historyDetailOpen() && detail.result == result && result != nil && result.err == nil &&
		a.doc.Editor.Text == result.current
}

func (a *lab) restoreHistoryPart(result *historyComparison, index int) {
	if !a.canApplyHistoryComparison(result) || index < 0 || index >= len(result.diff.Hunks) {
		return
	}
	hunk := result.diff.Hunks[index]
	if !a.recordBeforeHistoryRestore() {
		return
	}
	if a.doc.Editor.ApplyScriptSettingsEdits(hunk.Edits...) {
		a.historyRestoreToast(tr("historyPartRestored"))
	}
}

func (a *lab) recordBeforeHistoryRestore() bool {
	root, err := a.settingsDirectory()
	if err == nil {
		_, err = history.Create(root, a.doc.Path, a.doc.Editor.Text, "", history.BeforeRestore, a.fileNow())
	}
	a.historyListUpdated(err, "historyBeforeRestoreError")
	return err == nil
}

func (a *lab) historyRestoreToast(label string) {
	a.files.saveAfterBlur = false
	e := a.doc.Editor
	restored := e.Text
	valid := func() bool { return a.doc.Editor == e && e.Text == restored && e.CanUndo() }
	a.showFileToastFor(label, actionToastHold)
	a.files.toast.aboveSettings = a.settingsPage.open
	a.files.toast.Valid = valid
	a.files.toast.Actions = []fileNoticeAction{{tr("commandEditUndo"), func() {
		if valid() {
			a.command("undo", a.fileNow())
			a.ui.Invalidate()
		}
	}}}
}
