package main

import (
	"encoding/csv"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo/ui"
	ktory "ktorium"
)

type tableEdit struct{ id, locale, value string }

func TestTranslationTableImportMatchesHandEditing(t *testing.T) {
	for _, sample := range []string{"lab", "scarborough"} {
		t.Run(sample, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join("..", "..", "samples", sample+".ktr"))
			if err != nil {
				t.Fatal(err)
			}
			source := string(raw)
			var edits []tableEdit
			var speakerBeat, branchBeat string
			switch sample {
			case "lab":
				source = strings.Replace(source, "* [@zh: \"请他上来\"]\n    [@ja: \"上がってきてもらう\"]\n    [@en: \"Ask him to come up\"]", "* [请他上来]", 1)
				source = strings.Replace(source, " | en=Tsukishima", "", 1)
				edits = []tableEdit{
					{"root/1", "ja", "窓から風が吹いた。"},
					{"root/4", "en", "How do you know?\r\nThe sea is dark."},
					{"root/8", "en", "Ask him to say \"yes\", please]"},
					{"speaker:yue", "en", "Yue, the keeper"},
					{"root/1", "ko", "바람이 불었다."},
					{"root/4", "ko", "어떻게 알아요?"},
				}
				speakerBeat, branchBeat = "root/2", "root/9"
			case "scarborough":
				source = strings.Replace(source, " | en=Chtholly", "", 1)
				source = strings.Replace(source, "  @en: We vowed to be together forever.\r\n", "", 1)
				source += "\r\n=== TableChoice ===\r\n  #choice\r\n    * [Choose]\r\n      ktr: 次の話\r\n    * [Stay]\r\n      : 待ちます\r\n"
				edits = []tableEdit{
					{"ScarboroughLyrics/3", "ja", "あの方によろしく。"},
					{"root/1", "en", "We promised, \"always.\""},
					{"TableChoice/1", "en", "Choose this path"},
					{"speaker:ktr", "en", "Chtholly, first speaker"},
					{"root/1", "ko", "우리는 맹세했다."},
					{"root/2", "ko", "행복했다."},
				}
				speakerBeat, branchBeat = "root/1", "TableChoice/2"
			}

			editor := ktory.NewEditor(source)
			data, _ := editor.ExportTranslationTable()
			records, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(data, "\ufeff"))).ReadAll()
			if err != nil {
				t.Fatal(err)
			}
			records[0] = append(records[0], "ko")
			for i := 1; i < len(records); i++ {
				records[i] = append(records[i], "")
			}

			manual := ktory.NewEditor(source)
			manual.SetMode(ktory.TranslationMode)
			var ids []int
			for _, block := range manual.Blocks {
				if block.Kind == ktory.SpeakerDeclaration || block.Kind == ktory.Option || block.Line.IsBeat() {
					ids = append(ids, block.ID)
				}
			}
			if len(ids)+1 != len(records) {
				t.Fatal("translation projection and export enumerate different rows")
			}
			byID := map[string]int{}
			for i, row := range records[1:] {
				byID[row[0]] = ids[i]
				for _, edit := range edits {
					if row[0] == edit.id {
						row[slices.Index(records[0], edit.locale)] = edit.value
					}
				}
			}
			var table strings.Builder
			writer := csv.NewWriter(&table)
			if err := writer.WriteAll(records); err != nil {
				t.Fatal(err)
			}
			for _, edit := range edits {
				manual.SetTranslationLanguages("", edit.locale)
				selectTableTestCell(t, manual, byID[edit.id])
				manual.Paste(edit.value)
			}
			before := editor.Cursor
			result, err := editor.ImportTranslationTable(table.String())
			if err != nil || result.Changed != 1 || result.Added != 5 || result.Skipped != 0 ||
				editor.Cursor != before || editor.Text != manual.Text {
				t.Fatalf("import = %+v, %v, caret = %v (was %v)\nimported:\n%s\nmanual:\n%s",
					result, err, editor.Cursor, before, editor.Text, manual.Text)
			}

			imported := editor.Text
			if !editor.Undo() || editor.Text != source || editor.Cursor != before || editor.Undo() {
				t.Fatal("one undo did not recover the input bytes and caret")
			}
			if !editor.Redo() || editor.Text != imported {
				t.Fatal("one redo did not recover the imported bytes")
			}

			t.Run("Core", func(t *testing.T) {
				client := realCoreClient(t)
				editor.SetMode(ktory.TranslationMode)
				checkAt := func(id, locale string) coreReply {
					t.Helper()
					editor.SetTranslationLanguages("", locale)
					selectTableTestCell(t, editor, byID[id])
					req := coreRequestAt(editor)
					req.Locale = &locale
					if req.EntryBlock != nil && *req.EntryBlock == "ScarboroughLyrics" {
						req.SecondaryLocale = &locale
					}
					return checkedLoopReply(t, client, req)
				}
				for _, edit := range edits {
					want := strings.ReplaceAll(edit.value, "\r\n", " ")
					switch {
					case strings.HasPrefix(edit.id, "speaker:"):
						reply := checkAt(speakerBeat, edit.locale)
						item := reply.Items[reply.CurrentIndex]
						if item.SpeakerName == nil || *item.SpeakerName != want {
							t.Errorf("Core returned the wrong speaker name: %+v", item)
						}
					case edit.id == edits[2].id:
						reply := checkAt(branchBeat, edit.locale)
						found := false
						for _, item := range reply.Items {
							for _, option := range item.Options {
								found = found || option.Text == want && option.Chosen
							}
						}
						if !found {
							t.Errorf("Core did not read the edited option %q: %+v", want, reply)
						}
					default:
						reply := checkAt(edit.id, edit.locale)
						item := reply.Items[reply.CurrentIndex]
						if item.Text != want && (item.SecondaryText == nil || *item.SecondaryText != want) {
							t.Errorf("Core did not read %q at %s: %+v", want, edit.id, item)
						}
					}
				}
			})
		})
	}
}

func selectTableTestCell(t *testing.T, editor *ktory.Editor, id int) {
	t.Helper()
	for _, block := range editor.Blocks {
		if block.ID != id {
			continue
		}
		cell, ok := block.Cell(ktory.TranslationField)
		if !ok {
			break
		}
		start := ktory.Position{Block: id, Field: ktory.TranslationField}
		editor.SetCursor(start, false)
		start.Offset = len(cell.Text)
		editor.SetCursor(start, true)
		return
	}
	t.Fatalf("no editable translation for block %d", id)
}

func TestTranslationTableFileMenuAndDialogs(t *testing.T) {
	a, tt := openTestLab(t, "@defaultLang: zh\n: 海", 1000)
	path := a.doc.Path
	dir := filepath.Dir(path)
	dialogs := &testFileDialogs{savePath: filepath.Join(dir, "table")}
	a.files.dialogs = dialogs
	menu := a.fileMenu()
	find := func(group, id string) menuItem {
		t.Helper()
		for _, parent := range menu {
			if parent.id == group {
				for _, child := range parent.children {
					if child.id == id {
						return child
					}
				}
			}
		}
		t.Fatalf("missing %s under %s", id, group)
		return menuItem{}
	}
	export, importTable := find("file.export", "file.exportTranslations"), find("file.import", "file.importTranslations")
	if export.label != "导出译文表…" || importTable.label != "导入译文表…" ||
		export.shortcut != "" || importTable.shortcut != "" {
		t.Fatal("translation table actions changed their labels or shortcuts")
	}
	export.action()
	if len(dialogs.saveCalls) != 1 || dialogs.saveCalls[0].DefaultPath != filepath.Join(dir, strings.TrimSuffix(filepath.Base(path), ".ktr")+".translations.csv") ||
		len(dialogs.saveCalls[0].Filters) != 1 || dialogs.saveCalls[0].Filters[0].Name != translationTableFilter().Name {
		t.Fatalf("CSV save dialog = %+v", dialogs.saveCalls)
	}
	dialogs.openPath = dialogs.savePath + ".csv"
	if data, err := os.ReadFile(dialogs.openPath); err != nil || !strings.HasPrefix(string(data), "\ufeffid,") ||
		a.files.toast.Text != "已导出译文表：共 1 行" || a.doc.Path != path || a.doc.Dirty() {
		t.Fatalf("export changed the document or did not write CSV: %q, %v", data, err)
	}
	importTable.action()
	if len(dialogs.openCalls) != 1 || dialogs.openCalls[0].DefaultPath != dir || len(dialogs.openCalls[0].Filters) != 2 ||
		dialogs.openCalls[0].Filters[0].Name != translationTableFilter().Name || a.doc.Dirty() ||
		a.files.toast.Text != "译文表与剧本内容一致，无需导入" {
		t.Fatalf("CSV open dialog or unchanged import = %+v, %+v", dialogs.openCalls, a.files.toast)
	}

	writeTestScript(t, dialogs.openPath, "id,type,section,speaker\n")
	importTable.action()
	if a.doc.Dirty() || a.files.toast.Text != "未能导入：无效的 Ktorium 译文表（缺少 id 列或语言列），请使用由 Ktorium 导出的译文表重试。" {
		t.Fatalf("invalid header changed the document or displayed the wrong error: %+v", a.files.toast)
	}
	dialogs.openPath = filepath.Join(dir, "不存在.csv")
	importTable.action()
	if a.doc.Dirty() || a.files.toast.Text != "未能打开：未找到该文件。" {
		t.Fatalf("missing CSV changed the document or displayed the wrong error: %+v", a.files.toast)
	}
	writeTestScript(t, dialogs.openPath, "id,zh,en\nroot/1,海,Sea\nroot/2,不在此处,Missing")
	before := a.doc.Editor.Cursor
	importTable.action()
	tt.Frame()
	skipReason := messages().TranslationCSVSkipReason(messages().TranslationCSVLocationMissing(), "1")
	want := messages().TranslationCSVSkipped(messages().TranslationCSVImported("0", "1"), 1, skipReason)
	if !a.doc.Dirty() || a.doc.Path != path || a.doc.Editor.Cursor != before ||
		a.files.toast.Hold != 6*time.Second || a.files.toast.Text != want || !a.files.translationReport.open {
		t.Fatalf("wrong import result: %v, %+v, report open %v", a.doc.Dirty(), a.files.toast, a.files.translationReport.open)
	}
	if a.previewSession.base.Text != a.doc.Editor.Text {
		t.Fatal("preview was not invalidated after import")
	}
}

func TestTranslationTableExportRetry(t *testing.T) {
	a, _ := openTestLab(t, ": Original", 1000)
	path := a.doc.Path
	dir := filepath.Join(t.TempDir(), "output")
	dialogs := &testFileDialogs{savePath: filepath.Join(dir, "table.csv")}
	a.files.dialogs = dialogs
	a.exportTranslationTable()
	notice := a.files.notice
	if notice == nil || !notice.Error || len(notice.Actions) != 2 || !notice.exportError {
		t.Fatalf("failed export did not show a save notice with retry: %+v", notice)
	}
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	notice.Actions[0].Run()
	if data, err := os.ReadFile(dialogs.savePath); err != nil || !strings.HasPrefix(string(data), "\ufeffid,") ||
		a.files.notice != nil || a.doc.Path != path || a.doc.Dirty() {
		t.Fatalf("export retry did not save its CSV independently of the script: %q, %v, notice %+v", data, err, a.files.notice)
	}
}

func TestProjectTranslationTableExportImportAndReportModal(t *testing.T) {
	dir := t.TempDir()
	writeOverviewFile(t, dir, "_project.ktr", "@defaultLang: zh\n@speaker hero: zh=主角\n")
	act1Path := writeOverviewFile(t, dir, "act1.ktr", "hero: '''\n  第一行\n  第二行\n  '''\n: 初始台词\n")
	act2Path := writeOverviewFile(t, dir, "chapters/act2.ktr", "=== Harbor ===\n  : 港口\n    @ja: 港\n")
	writeOverviewFile(t, dir, "notes.txt", "not a script\n")
	outsidePath := filepath.Join(t.TempDir(), "outside.ktr")
	writeTestScript(t, outsidePath, "@defaultLang: zh\n: 外部\n")
	linkPath := filepath.Join(dir, "link.ktr")
	symlinkOK := os.Symlink(act1Path, linkPath) == nil

	// Without a project, project CSV export must be disabled.
	standalone, _ := openTestLab(t, "@defaultLang: zh\n: 单独", 1020)
	t.Cleanup(standalone.closePreview)
	for _, parent := range standalone.fileMenu() {
		if parent.id == "file.export" {
			for _, child := range parent.children {
				if child.id == "file.exportProjectTranslations" && !child.disabled {
					t.Fatal("project CSV export should be disabled without an open project")
				}
			}
		}
	}
	// Importing a CSV with a file column without an open project shows a clear message.
	standaloneCSV := filepath.Join(t.TempDir(), "proj.csv")
	writeTestScript(t, standaloneCSV, "file,id,zh,en\nact1.ktr,root/1,单独,Alone\n")
	standalone.files.dialogs = &testFileDialogs{openPath: standaloneCSV}
	standalone.importTranslationTable()
	if standalone.files.toast.Text != tr("translationCSVNeedsProject") {
		t.Fatalf("expected project-required toast, got %q", standalone.files.toast.Text)
	}

	// Open the multi-file project.
	a, tt := openTestLab(t, ": placeholder", 1080)
	t.Cleanup(a.closePreview)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.requestProjectPath(dir)
	a.requestProjectFile(act1Path)
	tt.Frame()

	// Make an unsaved edit in the active editor so export captures live edits.
	originalAct1 := a.doc.Editor.Text
	updatedAct1 := strings.Replace(originalAct1, "初始台词", "未保存台词", 1)
	a.doc.RestoreSnapshot(updatedAct1)
	tt.Frame()

	exportPath := filepath.Join(t.TempDir(), "project.translations.csv")
	dialogs := &testFileDialogs{savePath: exportPath}
	a.files.dialogs = dialogs
	a.exportProjectTranslationTable()
	waitTransfer(t, a, tt)

	rawCSV, err := os.ReadFile(exportPath)
	if err != nil {
		t.Fatalf("project CSV was not written: %v", err)
	}
	if !strings.HasPrefix(string(rawCSV), "\ufeff") {
		t.Fatal("project CSV missing UTF-8 BOM")
	}
	records, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(string(rawCSV), "\ufeff"))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	wantHeader := []string{"file", "id", "type", "section", "speaker", "ja", "zh"}
	if !slices.Equal(records[0], wantHeader) {
		t.Fatalf("project CSV header = %q, want %q", records[0], wantHeader)
	}
	// Verify unsaved live text from act1.ktr was exported.
	foundUnsaved := false
	for _, row := range records[1:] {
		if row[0] == "act1.ktr" && row[6] == "未保存台词" {
			foundUnsaved = true
		}
	}
	if !foundUnsaved {
		t.Fatalf("exported project CSV did not include unsaved active editor edits: %q", records)
	}

	// Add an English column with balanced multiline translation on act1,
	// normal translation on act2, plus bad rows (unclosed fence, missing ID, traversal, non-.ktr, symlink).
	records[0] = append(records[0], "en")
	for i := 1; i < len(records); i++ {
		enVal := ""
		switch {
		case records[i][0] == "act1.ktr" && records[i][1] == "root/1":
			enVal = "'''\n  First line\n  Second line\n  '''"
		case records[i][0] == "chapters/act2.ktr" && records[i][1] == "Harbor/1":
			enVal = "Harbor"
		}
		records[i] = append(records[i], enVal)
	}
	records = append(records,
		[]string{"chapters/act2.ktr", "Harbor/99", "line", "Harbor", "", "", "不存在", "Missing"},
		[]string{"act1.ktr", "root/2", "line", "", "", "", "未保存台词", "'''\n  unclosed fence"},
		[]string{"../outside.ktr", "root/1", "line", "", "", "", "外部", "Outside"},
		[]string{"notes.txt", "root/1", "line", "", "", "", "not a script", "Bad"},
	)
	if symlinkOK {
		records = append(records, []string{"link.ktr", "root/2", "line", "", "", "", "未保存台词", "Symlink"})
	}

	var modifiedCSV strings.Builder
	if err := csv.NewWriter(&modifiedCSV).WriteAll(records); err != nil {
		t.Fatal(err)
	}
	importPath := filepath.Join(t.TempDir(), "returned.csv")
	writeTestScript(t, importPath, modifiedCSV.String())

	// Save active doc before import so we can verify click-to-open navigation cleanly after undo test.
	if err := a.doc.Save(); err != nil {
		t.Fatal(err)
	}
	beforeImportText := a.doc.Editor.Text

	dialogs.openPath = importPath
	a.importTranslationTable()
	waitTransfer(t, a, tt)

	// Active editor must be updated in memory with undo intact (not overwritten on disk).
	if !strings.Contains(a.doc.Editor.Text, "@en: '''\n  First line\n  Second line\n  '''") {
		t.Fatalf("active editor did not receive balanced multiline translation:\n%s", a.doc.Editor.Text)
	}
	if !a.doc.Dirty() {
		t.Fatal("active document should be dirty (edited via commitSourceProjection, not overwritten on disk)")
	}
	// Non-active script must be written to disk and refreshed in project symbols.
	act2Disk, err := os.ReadFile(act2Path)
	if err != nil || !strings.Contains(string(act2Disk), "@en: Harbor") {
		t.Fatalf("non-active script was not updated on disk: %q, %v", act2Disk, err)
	}
	resolvedAct2Path, err := filepath.EvalSymlinks(act2Path)
	if err != nil {
		t.Fatal(err)
	}
	if sym, ok := a.project.diskSymbols[resolvedAct2Path]; !ok || !strings.Contains(sym.Source, "@en: Harbor") {
		t.Fatalf("project symbols were not refreshed after project CSV import: %+v", sym)
	}
	// Outside file must never be touched.
	outsideDisk, _ := os.ReadFile(outsidePath)
	if strings.Contains(string(outsideDisk), "Outside") {
		t.Fatal("path traversal wrote outside workspace root")
	}

	// Verify import summary modal opened with structured skips.
	if !a.files.translationReport.open {
		t.Fatal("import summary modal did not open after project CSV import")
	}
	wantSkips := 4
	if symlinkOK {
		wantSkips = 5
	}
	if len(a.files.translationReport.result.Skips) != wantSkips {
		t.Fatalf("got %d skips (%+v), want %d", len(a.files.translationReport.result.Skips), a.files.translationReport.result.Skips, wantSkips)
	}
	tt.Frame()
	if !tt.HasText(tr("translationCSVReportTitle")) || !tt.HasText(tr("translationCSVReportCopy")) {
		t.Fatalf("import summary modal missing expected UI elements: %v", tt.Texts())
	}

	// Undo must restore the active editor to pre-import text in one step.
	if !a.doc.Editor.Undo() || a.doc.Editor.Text != beforeImportText {
		t.Fatalf("undo did not restore active editor:\n%s", a.doc.Editor.Text)
	}

	// Clicking a skipped row for chapters/act2.ktr opens it via requestProjectFile.
	var targetHeadline string
	for _, skip := range a.files.translationReport.result.Skips {
		if skip.File == "chapters/act2.ktr" {
			targetHeadline = skip.File + " · " + messages().TranslationCSVReportRow(skip.CSVRow) + " · " + skip.ID
			break
		}
	}
	if targetHeadline == "" {
		t.Fatal("missing skip entry for chapters/act2.ktr")
	}
	clickOverview(t, tt, targetHeadline)
	tt.Frame()
	if a.files.translationReport.open {
		t.Fatal("clicking skipped row did not dismiss import summary modal")
	}
	if !sameFilePath(a.doc.Path, resolvedAct2Path) {
		t.Fatalf("clicking skipped row opened %q, want %q", a.doc.Path, resolvedAct2Path)
	}
}
