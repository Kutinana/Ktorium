package main

import (
	"encoding/csv"
	"errors"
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

	// Preview modal must open first, leaving active editor and disk untouched until confirmed.
	if !a.files.translationPreview.open {
		t.Fatal("project CSV import did not open preview confirmation modal before writing")
	}
	if a.doc.Editor.Text != beforeImportText {
		t.Fatal("active editor changed before preview confirmation")
	}
	act2BeforeConfirm, err := os.ReadFile(act2Path)
	if err != nil || strings.Contains(string(act2BeforeConfirm), "@en: Harbor") {
		t.Fatalf("non-active script changed on disk before preview confirmation: %q, %v", act2BeforeConfirm, err)
	}
	tt.Frame()
	if !tt.HasText(tr("translationCSVPreviewTitle")) || !tt.HasText(tr("translationCSVPreviewConfirm")) {
		t.Fatalf("preview modal missing expected title/confirm controls: %v", tt.Texts())
	}

	// Confirm import and wait for background writes.
	a.confirmProjectTranslationImport()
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

func TestProjectTranslationImportFailureOnSecondFileRollsBackAndReports(t *testing.T) {
	dir := t.TempDir()
	writeOverviewFile(t, dir, "_project.ktr", "@defaultLang: zh\n")
	act1Orig := ": 活动剧本\n"
	act2Orig := ": 第一剧本\n"
	act3Orig := ": 第二剧本\n"
	act1Path := writeOverviewFile(t, dir, "act1.ktr", act1Orig)
	act2Path := writeOverviewFile(t, dir, "act2.ktr", act2Orig)
	act3Path := writeOverviewFile(t, dir, "act3.ktr", act3Orig)

	a, tt := openTestLab(t, ": placeholder", 1080)
	t.Cleanup(a.closePreview)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.requestProjectPath(dir)
	a.requestProjectFile(act1Path)
	tt.Frame()

	csvPath := filepath.Join(t.TempDir(), "batch.csv")
	writeTestScript(t, csvPath, "file,id,zh,en\n"+
		"act2.ktr,root/1,第一剧本,First script\n"+
		"act3.ktr,root/1,第二剧本,Second script\n"+
		"act1.ktr,root/1,活动剧本,Active script\n"+
		"missing.ktr,root/1,不存在,Missing\n")

	resolvedAct3, err := filepath.EvalSymlinks(act3Path)
	if err != nil {
		t.Fatal(err)
	}
	injected := errors.New("simulated write failure on act3")
	a.files.saveProjectCSVFile = func(path, text string) error {
		if sameFilePath(path, resolvedAct3) {
			return injected
		}
		return ktory.WriteTextFile(path, text)
	}

	a.files.dialogs = &testFileDialogs{openPath: csvPath}
	a.importTranslationTable()
	waitTransfer(t, a, tt)
	if !a.files.translationPreview.open {
		t.Fatal("expected preview modal to open")
	}

	a.confirmProjectTranslationImport()
	waitTransfer(t, a, tt)

	// act2.ktr must be rolled back to exact original contents; act3 and act1 must be untouched.
	gotAct2, err := os.ReadFile(act2Path)
	if err != nil || string(gotAct2) != act2Orig {
		t.Fatalf("act2.ktr was not rolled back to original contents: got %q, want %q, err=%v", gotAct2, act2Orig, err)
	}
	gotAct3, err := os.ReadFile(act3Path)
	if err != nil || string(gotAct3) != act3Orig {
		t.Fatalf("act3.ktr changed despite failure: %q, err=%v", gotAct3, err)
	}
	if a.doc.Editor.Text != act1Orig || a.doc.Dirty() {
		t.Fatalf("active editor changed despite failure: %q", a.doc.Editor.Text)
	}

	// Report modal must remain open even on failure and report restored files + skipped rows.
	if !a.files.translationReport.open {
		t.Fatal("report modal did not open after second-file save failure")
	}
	res := a.files.translationReport.result
	if res.Error == "" || !slices.Equal(res.RestoredFiles, []string{"act2.ktr"}) ||
		len(res.ChangedFiles) != 0 || len(res.RecoveryNeeded) != 0 || len(res.Skips) != 1 {
		t.Fatalf("unexpected failure report result: %+v", res)
	}
	tt.Frame()
	if !tt.HasText(tr("translationCSVReportTitle")) || !tt.HasText(tr("translationCSVReportCopy")) {
		t.Fatalf("failure report modal missing title/copy controls: %v", tt.Texts())
	}
}

func TestProjectTranslationImportCancelBeforeAndDuringWrites(t *testing.T) {
	dir := t.TempDir()
	writeOverviewFile(t, dir, "_project.ktr", "@defaultLang: zh\n")
	act1Orig := ": 活动\n"
	act2Orig := ": 剧本二\n"
	act3Orig := ": 剧本三\n"
	act1Path := writeOverviewFile(t, dir, "act1.ktr", act1Orig)
	act2Path := writeOverviewFile(t, dir, "act2.ktr", act2Orig)
	act3Path := writeOverviewFile(t, dir, "act3.ktr", act3Orig)

	a, tt := openTestLab(t, ": placeholder", 1080)
	t.Cleanup(a.closePreview)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.requestProjectPath(dir)
	a.requestProjectFile(act1Path)
	tt.Frame()

	csvPath := filepath.Join(t.TempDir(), "cancel.csv")
	writeTestScript(t, csvPath, "file,id,zh,en\n"+
		"act2.ktr,root/1,剧本二,Script two\n"+
		"act3.ktr,root/1,剧本三,Script three\n"+
		"act1.ktr,root/1,活动,Active\n"+
		"missing.ktr,root/1,缺,Missing\n")
	a.files.dialogs = &testFileDialogs{openPath: csvPath}

	// 1. Cancel before writes (at preview confirmation).
	a.importTranslationTable()
	waitTransfer(t, a, tt)
	if !a.files.translationPreview.open {
		t.Fatal("expected preview modal to open")
	}
	a.dismissTranslationImportPreview()
	tt.Frame()
	if a.files.translationPreview.open {
		t.Fatal("preview modal did not close on cancel")
	}
	if b, _ := os.ReadFile(act2Path); string(b) != act2Orig {
		t.Fatalf("act2 changed after preview cancel: %q", b)
	}
	if b, _ := os.ReadFile(act3Path); string(b) != act3Orig {
		t.Fatalf("act3 changed after preview cancel: %q", b)
	}
	if a.doc.Editor.Text != act1Orig || a.doc.Dirty() {
		t.Fatalf("active editor changed after preview cancel: %q", a.doc.Editor.Text)
	}

	// 2. Cancel during writes (after act2 is written, before act3).
	a.importTranslationTable()
	waitTransfer(t, a, tt)
	if !a.files.translationPreview.open {
		t.Fatal("expected preview modal to re-open")
	}
	resolvedAct2, err := filepath.EvalSymlinks(act2Path)
	if err != nil {
		t.Fatal(err)
	}
	firstWritten := make(chan struct{})
	release := make(chan struct{})
	firstSave := true
	a.files.saveProjectCSVFile = func(path, text string) error {
		err := ktory.WriteTextFile(path, text)
		if err == nil && firstSave && sameFilePath(path, resolvedAct2) {
			firstSave = false
			close(firstWritten)
			<-release
		}
		return err
	}

	a.confirmProjectTranslationImport()
	<-firstWritten
	a.dismissTransfer() // cancels transfer context while worker is paused
	close(release)
	waitTransfer(t, a, tt)

	if b, _ := os.ReadFile(act2Path); string(b) != act2Orig {
		t.Fatalf("act2 was not restored after cancel during writes: got %q, want %q", b, act2Orig)
	}
	if b, _ := os.ReadFile(act3Path); string(b) != act3Orig {
		t.Fatalf("act3 was modified despite cancel: %q", b)
	}
	if a.doc.Editor.Text != act1Orig || a.doc.Dirty() {
		t.Fatalf("active editor changed despite cancel: %q", a.doc.Editor.Text)
	}
	if !a.files.translationReport.open {
		t.Fatal("report modal did not open after cancel during writes")
	}
	res := a.files.translationReport.result
	if !res.Canceled || !slices.Equal(res.RestoredFiles, []string{"act2.ktr"}) ||
		len(res.ChangedFiles) != 0 || len(res.Skips) != 1 {
		t.Fatalf("unexpected cancel report result: %+v", res)
	}
}

func TestProjectTranslationImportChangedSourceAfterPreview(t *testing.T) {
	dir := t.TempDir()
	writeOverviewFile(t, dir, "_project.ktr", "@defaultLang: zh\n")
	act1Orig := ": 活动\n"
	act2Orig := ": 剧本二\n"
	act3Orig := ": 剧本三\n"
	act1Path := writeOverviewFile(t, dir, "act1.ktr", act1Orig)
	act2Path := writeOverviewFile(t, dir, "act2.ktr", act2Orig)
	act3Path := writeOverviewFile(t, dir, "act3.ktr", act3Orig)

	a, tt := openTestLab(t, ": placeholder", 1080)
	t.Cleanup(a.closePreview)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.requestProjectPath(dir)
	a.requestProjectFile(act1Path)
	tt.Frame()

	csvPath := filepath.Join(t.TempDir(), "stale.csv")
	writeTestScript(t, csvPath, "file,id,zh,en\n"+
		"act2.ktr,root/1,剧本二,Script two\n"+
		"act3.ktr,root/1,剧本三,Script three\n"+
		"act1.ktr,root/1,活动,Active\n")
	a.files.dialogs = &testFileDialogs{openPath: csvPath}

	// Case 1: disk file modified after preview.
	a.importTranslationTable()
	waitTransfer(t, a, tt)
	editedAct3 := ": 剧本三（外部已修改）\n"
	writeTestScript(t, act3Path, editedAct3)

	a.confirmProjectTranslationImport()
	waitTransfer(t, a, tt)

	if b, _ := os.ReadFile(act2Path); string(b) != act2Orig {
		t.Fatalf("act2 was overwritten despite stale act3: %q", b)
	}
	if b, _ := os.ReadFile(act3Path); string(b) != editedAct3 {
		t.Fatalf("act3 external edit was overwritten: %q", b)
	}
	if a.doc.Editor.Text != act1Orig {
		t.Fatalf("active editor changed despite stale disk file: %q", a.doc.Editor.Text)
	}
	if !a.files.translationReport.open || !strings.Contains(a.files.translationReport.result.Error, "act3.ktr") {
		t.Fatalf("expected report with stale act3 error, got open=%v res=%+v", a.files.translationReport.open, a.files.translationReport.result)
	}
	a.dismissTranslationImportReport()
	tt.Frame()

	// Case 2: active editor modified after preview.
	writeTestScript(t, act3Path, act3Orig)
	a.importTranslationTable()
	waitTransfer(t, a, tt)
	editedAct1 := ": 活动（预览后编辑）\n"
	a.doc.RestoreSnapshot(editedAct1)

	a.confirmProjectTranslationImport()
	tt.Frame()
	if b, _ := os.ReadFile(act2Path); string(b) != act2Orig {
		t.Fatalf("act2 was overwritten despite edited active doc: %q", b)
	}
	if a.doc.Editor.Text != editedAct1 {
		t.Fatalf("active editor edit was overwritten: %q", a.doc.Editor.Text)
	}
	if !a.files.translationReport.open || !strings.Contains(a.files.translationReport.result.Error, "act1.ktr") {
		t.Fatalf("expected report with stale active doc error, got open=%v res=%+v", a.files.translationReport.open, a.files.translationReport.result)
	}
}

func TestProjectTranslationImportDirtyActiveDocumentAndBackupRollback(t *testing.T) {
	dir := t.TempDir()
	writeOverviewFile(t, dir, "_project.ktr", "@defaultLang: zh\n")
	act1Saved := ": 原始台词\n"
	act2Orig := ": 支线台词\n"
	act1Path := writeOverviewFile(t, dir, "act1.ktr", act1Saved)
	act2Path := writeOverviewFile(t, dir, "act2.ktr", act2Orig)

	a, tt := openTestLab(t, ": placeholder", 1080)
	t.Cleanup(a.closePreview)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.requestProjectPath(dir)
	a.requestProjectFile(act1Path)
	tt.Frame()

	// Leave active document dirty with unsaved edits.
	dirtyAct1 := ": 未保存台词\n"
	a.doc.RestoreSnapshot(dirtyAct1)
	if !a.doc.Dirty() {
		t.Fatal("expected active document to be dirty before import")
	}

	csvPath := filepath.Join(t.TempDir(), "dirty.csv")
	writeTestScript(t, csvPath, "file,id,zh,en\n"+
		"act1.ktr,root/1,未保存台词,Unsaved line\n"+
		"act2.ktr,root/1,支线台词,Side line\n")
	a.files.dialogs = &testFileDialogs{openPath: csvPath}

	a.importTranslationTable()
	waitTransfer(t, a, tt)
	if !a.files.translationPreview.open {
		t.Fatal("expected preview modal to open for dirty active document import")
	}
	a.confirmProjectTranslationImport()
	waitTransfer(t, a, tt)

	// Active editor must preserve unsaved text, add translation, stay dirty, and keep disk file untouched.
	if !strings.Contains(a.doc.Editor.Text, "未保存台词") || !strings.Contains(a.doc.Editor.Text, "@en: Unsaved line") || !a.doc.Dirty() {
		t.Fatalf("dirty active editor not properly updated: dirty=%v text=%q", a.doc.Dirty(), a.doc.Editor.Text)
	}
	if diskAct1, _ := os.ReadFile(act1Path); string(diskAct1) != act1Saved {
		t.Fatalf("active script on disk was overwritten: %q", diskAct1)
	}
	// Single-step undo must restore the exact dirty unsaved text.
	if !a.doc.Editor.Undo() || a.doc.Editor.Text != dirtyAct1 || !a.doc.Dirty() {
		t.Fatalf("single undo did not restore dirty active text: dirty=%v text=%q", a.doc.Dirty(), a.doc.Editor.Text)
	}

	// Non-active disk file must be updated and restorable from the report modal backup.
	if diskAct2, _ := os.ReadFile(act2Path); !strings.Contains(string(diskAct2), "@en: Side line") {
		t.Fatalf("act2.ktr was not updated on disk: %q", diskAct2)
	}
	if !a.files.translationReport.open || len(a.files.translationReport.backups) != 1 {
		t.Fatalf("report modal missing restorable disk backup: open=%v backups=%d", a.files.translationReport.open, len(a.files.translationReport.backups))
	}
	tt.Frame()
	if !tt.HasText(tr("translationCSVReportRollback")) {
		t.Fatalf("report modal missing rollback button: %v", tt.Texts())
	}

	a.rollbackProjectTranslationImport()
	tt.Frame()
	if diskAct2, _ := os.ReadFile(act2Path); string(diskAct2) != act2Orig {
		t.Fatalf("post-import backup rollback did not restore act2.ktr: got %q, want %q", diskAct2, act2Orig)
	}
	if !slices.Equal(a.files.translationReport.result.RestoredFiles, []string{"act2.ktr"}) {
		t.Fatalf("report did not record restored file after rollback: %+v", a.files.translationReport.result)
	}
}

func TestProjectTranslationRollbackProtectsExternalEditsAfterImport(t *testing.T) {
	dir := t.TempDir()
	writeOverviewFile(t, dir, "_project.ktr", "@defaultLang: zh\n")
	act1Orig := ": 活动台词\n"
	act2Orig := ": 支线台词\n"
	act1Path := writeOverviewFile(t, dir, "act1.ktr", act1Orig)
	act2Path := writeOverviewFile(t, dir, "act2.ktr", act2Orig)

	a, tt := openTestLab(t, ": placeholder", 1080)
	t.Cleanup(a.closePreview)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.requestProjectPath(dir)
	a.requestProjectFile(act1Path)
	tt.Frame()

	csvPath := filepath.Join(t.TempDir(), "post_edit.csv")
	writeTestScript(t, csvPath, "file,id,zh,en\n"+
		"act1.ktr,root/1,活动台词,Active line\n"+
		"act2.ktr,root/1,支线台词,Side line\n")
	dialogs := &testFileDialogs{openPath: csvPath}
	a.files.dialogs = dialogs

	a.importTranslationTable()
	waitTransfer(t, a, tt)
	a.confirmProjectTranslationImport()
	waitTransfer(t, a, tt)

	if b, _ := os.ReadFile(act2Path); !strings.Contains(string(b), "@en: Side line") {
		t.Fatalf("act2.ktr was not updated by import: %q", b)
	}

	// Simulate an external editor modifying act2.ktr after import.
	newerAct2 := ": 支线台词（外部编辑器修改）\n@en: Side line\n"
	writeTestScript(t, act2Path, newerAct2)

	// Clicking Roll Back must preserve the newer edits, flag a conflict, and keep the original snapshot.
	a.rollbackProjectTranslationImport()
	tt.Frame()

	if b, _ := os.ReadFile(act2Path); string(b) != newerAct2 {
		t.Fatalf("rollback overwrote newer external edits in act2.ktr: got %q, want %q", b, newerAct2)
	}
	res := a.files.translationReport.result
	if len(res.RestoredFiles) != 0 || len(res.RecoveryNeeded) != 1 || res.RecoveryNeeded[0].File != "act2.ktr" || !res.RecoveryNeeded[0].Conflict {
		t.Fatalf("expected conflict warning for act2.ktr, got %+v", res)
	}
	if len(a.files.translationReport.backups) != 1 || a.files.translationReport.backups[0].OriginalText != act2Orig {
		t.Fatalf("expected original snapshot retained for recovery, got %+v", a.files.translationReport.backups)
	}
	if !tt.HasText(tr("translationCSVReportRetryRollback")) || !tt.HasText(tr("translationCSVReportExportOriginal")) {
		t.Fatalf("report modal missing retry/export recovery controls: %v", tt.Texts())
	}

	// Exporting to the live script path must be rejected so newer edits stay protected.
	dialogs.savePath = act2Path
	a.exportProjectTranslationBackup("act2.ktr")
	if b, _ := os.ReadFile(act2Path); string(b) != newerAct2 {
		t.Fatalf("exporting backup to live path overwrote newer edits: %q", b)
	}

	// Exporting to a separate file writes the exact original text while keeping newer edits and recovery warning intact.
	exportPath := filepath.Join(t.TempDir(), "act2.original.ktr")
	dialogs.savePath = exportPath
	a.exportProjectTranslationBackup("act2.ktr")
	if b, err := os.ReadFile(exportPath); err != nil || string(b) != act2Orig {
		t.Fatalf("exported original snapshot mismatch: got %q, want %q, err=%v", b, act2Orig, err)
	}
	if b, _ := os.ReadFile(act2Path); string(b) != newerAct2 {
		t.Fatalf("live act2.ktr changed during backup export: %q", b)
	}
	if len(a.files.translationReport.result.RecoveryNeeded) != 1 {
		t.Fatalf("recovery warning should remain until actual recovery succeeds: %+v", a.files.translationReport.result.RecoveryNeeded)
	}
}

func TestProjectTranslationImportCancelDuringFinalDiskSave(t *testing.T) {
	dir := t.TempDir()
	writeOverviewFile(t, dir, "_project.ktr", "@defaultLang: zh\n")
	act1Saved := ": 原始台词\n"
	act2Orig := ": 剧本二\n"
	act3Orig := ": 剧本三\n"
	act1Path := writeOverviewFile(t, dir, "act1.ktr", act1Saved)
	act2Path := writeOverviewFile(t, dir, "act2.ktr", act2Orig)
	act3Path := writeOverviewFile(t, dir, "act3.ktr", act3Orig)

	a, tt := openTestLab(t, ": placeholder", 1080)
	t.Cleanup(a.closePreview)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.requestProjectPath(dir)
	a.requestProjectFile(act1Path)
	tt.Frame()

	// Make two edits in the active editor so it is dirty and has non-trivial undo history.
	dirtyStep1 := ": 未保存第一步\n"
	dirtyStep2 := ": 未保存第二步\n"
	a.doc.RestoreSnapshot(dirtyStep1)
	a.doc.RestoreSnapshot(dirtyStep2)
	if !a.doc.Dirty() || a.doc.Editor.Text != dirtyStep2 {
		t.Fatalf("failed to prepare dirty active editor: dirty=%v text=%q", a.doc.Dirty(), a.doc.Editor.Text)
	}

	csvPath := filepath.Join(t.TempDir(), "cancel_final.csv")
	writeTestScript(t, csvPath, "file,id,zh,en\n"+
		"act2.ktr,root/1,剧本二,Script two\n"+
		"act3.ktr,root/1,剧本三,Script three\n"+
		"act1.ktr,root/1,未保存第二步,Unsaved step two\n")
	a.files.dialogs = &testFileDialogs{openPath: csvPath}

	a.importTranslationTable()
	waitTransfer(t, a, tt)
	if !a.files.translationPreview.open {
		t.Fatal("expected preview modal to open")
	}

	resolvedAct3, err := filepath.EvalSymlinks(act3Path)
	if err != nil {
		t.Fatal(err)
	}
	finalSavePaused := make(chan struct{})
	releaseFinalSave := make(chan struct{})
	pausedOnce := false
	a.files.saveProjectCSVFile = func(path, text string) error {
		err := ktory.WriteTextFile(path, text)
		if err == nil && !pausedOnce && sameFilePath(path, resolvedAct3) {
			pausedOnce = true
			close(finalSavePaused)
			<-releaseFinalSave
		}
		return err
	}

	a.confirmProjectTranslationImport()
	<-finalSavePaused
	// Cancel from the UI while the final non-active save is paused before returning.
	a.dismissTransfer()
	close(releaseFinalSave)
	waitTransfer(t, a, tt)

	// Both non-active disk files must be rolled back to exact original contents.
	if b, _ := os.ReadFile(act2Path); string(b) != act2Orig {
		t.Fatalf("act2.ktr was not rolled back after cancel during final save: got %q, want %q", b, act2Orig)
	}
	if b, _ := os.ReadFile(act3Path); string(b) != act3Orig {
		t.Fatalf("act3.ktr was not rolled back after cancel during final save: got %q, want %q", b, act3Orig)
	}
	// Active dirty editor and its undo history must be preserved untouched.
	if a.doc.Editor.Text != dirtyStep2 || !a.doc.Dirty() {
		t.Fatalf("active dirty editor was modified despite cancel: dirty=%v text=%q", a.doc.Dirty(), a.doc.Editor.Text)
	}
	if !a.doc.Editor.Undo() || a.doc.Editor.Text != dirtyStep1 {
		t.Fatalf("active editor undo history was corrupted: text=%q", a.doc.Editor.Text)
	}
	// Report modal must accurately reflect cancellation and full rollback.
	if !a.files.translationReport.open {
		t.Fatal("report modal did not open after cancel during final save")
	}
	res := a.files.translationReport.result
	if !res.Canceled || !slices.Equal(res.RestoredFiles, []string{"act3.ktr", "act2.ktr"}) ||
		len(res.ChangedFiles) != 0 || len(res.RecoveryNeeded) != 0 || res.FilesUpdated != 0 {
		t.Fatalf("unexpected cancellation report result: %+v", res)
	}
}

func TestProjectTranslationImportRecoveryFailureRetainsBackupRetryAndExport(t *testing.T) {
	dir := t.TempDir()
	writeOverviewFile(t, dir, "_project.ktr", "@defaultLang: zh\n")
	act1Orig := ": 活动\n"
	act2Orig := ": 剧本二\n"
	act3Orig := ": 剧本三\n"
	act1Path := writeOverviewFile(t, dir, "act1.ktr", act1Orig)
	act2Path := writeOverviewFile(t, dir, "act2.ktr", act2Orig)
	act3Path := writeOverviewFile(t, dir, "act3.ktr", act3Orig)

	a, tt := openTestLab(t, ": placeholder", 1080)
	t.Cleanup(a.closePreview)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.requestProjectPath(dir)
	a.requestProjectFile(act1Path)
	tt.Frame()

	csvPath := filepath.Join(t.TempDir(), "recovery_fail.csv")
	writeTestScript(t, csvPath, "file,id,zh,en\n"+
		"act2.ktr,root/1,剧本二,Script two\n"+
		"act3.ktr,root/1,剧本三,Script three\n"+
		"act1.ktr,root/1,活动,Active\n")

	resolvedAct2, err := filepath.EvalSymlinks(act2Path)
	if err != nil {
		t.Fatal(err)
	}
	resolvedAct3, err := filepath.EvalSymlinks(act3Path)
	if err != nil {
		t.Fatal(err)
	}

	failRestore := true
	act2Writes := 0
	a.files.saveProjectCSVFile = func(path, text string) error {
		if sameFilePath(path, resolvedAct3) {
			return errors.New("simulated second save failure")
		}
		if sameFilePath(path, resolvedAct2) {
			act2Writes++
			if act2Writes >= 2 && failRestore {
				return errors.New("simulated restore failure on act2")
			}
		}
		return ktory.WriteTextFile(path, text)
	}

	dialogs := &testFileDialogs{openPath: csvPath}
	a.files.dialogs = dialogs
	a.importTranslationTable()
	waitTransfer(t, a, tt)
	a.confirmProjectTranslationImport()
	waitTransfer(t, a, tt)

	// Report must list act2.ktr as needing recovery AND retain its usable backup snapshot.
	if !a.files.translationReport.open {
		t.Fatal("report modal did not open on recovery failure")
	}
	res := a.files.translationReport.result
	if res.Error == "" || len(res.RecoveryNeeded) != 1 || res.RecoveryNeeded[0].File != "act2.ktr" {
		t.Fatalf("expected act2.ktr needing recovery, got %+v", res)
	}
	if len(a.files.translationReport.backups) != 1 || a.files.translationReport.backups[0].Relative != "act2.ktr" || a.files.translationReport.backups[0].OriginalText != act2Orig {
		t.Fatalf("report missing usable backup snapshot after recovery failure: %+v", a.files.translationReport.backups)
	}
	if b, _ := os.ReadFile(act2Path); !strings.Contains(string(b), "@en: Script two") {
		t.Fatalf("expected act2.ktr to still have imported text before retry, got %q", b)
	}
	if b, _ := os.ReadFile(act3Path); string(b) != act3Orig {
		t.Fatalf("act3.ktr should be untouched: %q", b)
	}
	if a.doc.Editor.Text != act1Orig || a.doc.Dirty() {
		t.Fatalf("active editor should be untouched: %q", a.doc.Editor.Text)
	}

	// Verify recovery controls render in the report modal.
	tt.Frame()
	if !tt.HasText(tr("translationCSVReportRetryRollback")) || !tt.HasText(tr("translationCSVReportExportOriginal")) {
		t.Fatalf("report modal missing retry/export recovery controls: %v", tt.Texts())
	}

	// Export original text to a separate file; recovery warning must stay until actual recovery succeeds.
	exportPath := filepath.Join(t.TempDir(), "act2.backup.ktr")
	dialogs.savePath = exportPath
	a.exportProjectTranslationBackup("act2.ktr")
	if b, err := os.ReadFile(exportPath); err != nil || string(b) != act2Orig {
		t.Fatalf("exported original snapshot mismatch: got %q, want %q, err=%v", b, act2Orig, err)
	}
	if len(a.files.translationReport.result.RecoveryNeeded) != 1 {
		t.Fatalf("recovery warning cleared prematurely by export: %+v", a.files.translationReport.result.RecoveryNeeded)
	}

	// Retry while restore still fails: warning must remain (not duplicated) and backup must remain.
	a.rollbackProjectTranslationImport()
	tt.Frame()
	if len(a.files.translationReport.result.RecoveryNeeded) != 1 || len(a.files.translationReport.backups) != 1 {
		t.Fatalf("failed retry should keep single warning and backup: recovery=%+v backups=%d", a.files.translationReport.result.RecoveryNeeded, len(a.files.translationReport.backups))
	}

	// Allow restore to succeed and retry recovery: file restored, warning cleared, backup consumed.
	failRestore = false
	a.rollbackProjectTranslationImport()
	tt.Frame()
	if b, _ := os.ReadFile(act2Path); string(b) != act2Orig {
		t.Fatalf("act2.ktr was not restored on retry: got %q, want %q", b, act2Orig)
	}
	res = a.files.translationReport.result
	if len(res.RecoveryNeeded) != 0 || len(res.ChangedFiles) != 0 || !slices.Equal(res.RestoredFiles, []string{"act2.ktr"}) || len(a.files.translationReport.backups) != 0 {
		t.Fatalf("expected recovery warning cleared and file restored after retry: res=%+v backups=%d", res, len(a.files.translationReport.backups))
	}
	if a.hasTranslationImportRecovery() {
		t.Fatalf("expected persistent recovery state cleared after successful retry: %+v", a.files.translationRecovery)
	}
}

func TestProjectTranslationRecoveryPersistsAcrossNavigationAndDismissal(t *testing.T) {
	dir := t.TempDir()
	writeOverviewFile(t, dir, "_project.ktr", "@defaultLang: zh\n")
	act1Orig := ": 活动\n"
	act2Orig := ": 剧本二\n"
	act3Orig := ": 剧本三\n"
	act1Path := writeOverviewFile(t, dir, "act1.ktr", act1Orig)
	act2Path := writeOverviewFile(t, dir, "act2.ktr", act2Orig)
	act3Path := writeOverviewFile(t, dir, "act3.ktr", act3Orig)

	a, tt := openTestLab(t, ": placeholder", 1080)
	t.Cleanup(a.closePreview)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.requestProjectPath(dir)
	a.requestProjectFile(act1Path)
	tt.Frame()

	csvPath := filepath.Join(t.TempDir(), "persist_recovery.csv")
	writeTestScript(t, csvPath, "file,id,zh,en\n"+
		"act2.ktr,root/1,剧本二,Script two\n"+
		"act3.ktr,root/1,剧本三,Script three\n"+
		"act1.ktr,root/1,活动,Active\n")

	resolvedAct2, err := filepath.EvalSymlinks(act2Path)
	if err != nil {
		t.Fatal(err)
	}
	resolvedAct3, err := filepath.EvalSymlinks(act3Path)
	if err != nil {
		t.Fatal(err)
	}

	failRestore := true
	act2Writes := 0
	a.files.saveProjectCSVFile = func(path, text string) error {
		if sameFilePath(path, resolvedAct3) {
			return errors.New("simulated second save failure")
		}
		if sameFilePath(path, resolvedAct2) {
			act2Writes++
			if act2Writes >= 2 && failRestore {
				return errors.New("simulated restore failure on act2")
			}
		}
		return ktory.WriteTextFile(path, text)
	}

	dialogs := &testFileDialogs{openPath: csvPath}
	a.files.dialogs = dialogs
	a.importTranslationTable()
	waitTransfer(t, a, tt)
	a.confirmProjectTranslationImport()
	waitTransfer(t, a, tt)

	if !a.files.translationReport.open || len(a.files.translationReport.backups) != 1 || len(a.files.translationReport.result.RecoveryNeeded) != 1 {
		t.Fatalf("expected report modal with 1 backup and 1 recovery warning, got open=%v backups=%d recovery=%+v",
			a.files.translationReport.open, len(a.files.translationReport.backups), a.files.translationReport.result.RecoveryNeeded)
	}
	tt.Frame()

	// 1. Click the recovery row to navigate to act2.ktr.
	recoveryRowLabel := "act2.ktr — " + a.files.translationReport.result.RecoveryNeeded[0].Reason
	if err := tt.Click(recoveryRowLabel); err != nil {
		t.Fatalf("recovery row button %q click failed: %v", recoveryRowLabel, err)
	}
	tt.Frame()
	tt.Frame()

	if !sameFilePath(a.doc.Path, resolvedAct2) {
		t.Fatalf("clicking recovery row did not open act2.ktr: got %q, want %q", a.doc.Path, resolvedAct2)
	}
	if a.files.translationReport.open {
		t.Fatal("expected report modal to dismiss on row navigation")
	}
	// Pending snapshot and warning MUST remain outside the transient dialog.
	if !a.hasTranslationImportRecovery() || len(a.files.translationRecovery.backups) != 1 || len(a.files.translationRecovery.result.RecoveryNeeded) != 1 {
		t.Fatalf("row navigation cleared pending recovery state: backups=%d recovery=%+v",
			len(a.files.translationRecovery.backups), a.files.translationRecovery.result.RecoveryNeeded)
	}
	// Persistent recovery bar and File -> Import menu entry must offer reopening recovery.
	if !tt.HasText(tr("translationCSVRecoveryReopen")) || !tt.HasText(tr("translationCSVReportDiscard")) {
		t.Fatalf("expected persistent recovery bar after navigation, texts=%v", tt.Texts())
	}
	foundMenu := false
	for _, item := range a.fileMenuItems(false) {
		if item.id == "file.import" {
			for _, child := range item.children {
				if child.id == "file.translationRecovery" && !child.disabled {
					foundMenu = true
				}
			}
		}
	}
	if !foundMenu {
		t.Fatal("expected enabled file.translationRecovery entry in File -> Import menu")
	}

	// 2. Reopen recovery via the persistent status bar button.
	if err := tt.Click(tr("translationCSVRecoveryReopen")); err != nil {
		t.Fatalf("Open Recovery button click failed: %v", err)
	}
	tt.Frame()

	if !a.files.translationReport.open || len(a.files.translationReport.backups) != 1 || len(a.files.translationReport.result.RecoveryNeeded) != 1 {
		t.Fatalf("reopened report missing backup/warning: open=%v backups=%d recovery=%+v",
			a.files.translationReport.open, len(a.files.translationReport.backups), a.files.translationReport.result.RecoveryNeeded)
	}
	if !tt.HasText(tr("translationCSVReportRetryRollback")) || !tt.HasText(tr("translationCSVReportExportOriginal")) || !tt.HasText(tr("translationCSVReportDiscard")) {
		t.Fatalf("reopened report missing retry/export/discard controls: %v", tt.Texts())
	}

	// 3. Close the modal explicitly and reopen again; state must still persist.
	a.dismissTranslationImportReport()
	tt.Frame()
	tt.Frame()
	if !a.hasTranslationImportRecovery() || len(a.files.translationRecovery.backups) != 1 || len(a.files.translationRecovery.result.RecoveryNeeded) != 1 {
		t.Fatalf("closing report cleared pending recovery state: backups=%d recovery=%+v",
			len(a.files.translationRecovery.backups), a.files.translationRecovery.result.RecoveryNeeded)
	}
	a.reopenTranslationImportRecovery()
	tt.Frame()

	// 4. Export original snapshot to a separate file; live file, warning, and backup remain intact.
	exportPath := filepath.Join(t.TempDir(), "act2.recovered.ktr")
	dialogs.savePath = exportPath
	a.exportProjectTranslationBackup("act2.ktr")
	if b, err := os.ReadFile(exportPath); err != nil || string(b) != act2Orig {
		t.Fatalf("exported snapshot mismatch: got %q, want %q, err=%v", b, act2Orig, err)
	}
	if len(a.files.translationReport.backups) != 1 || len(a.files.translationReport.result.RecoveryNeeded) != 1 ||
		len(a.files.translationRecovery.backups) != 1 || len(a.files.translationRecovery.result.RecoveryNeeded) != 1 {
		t.Fatalf("exporting backup cleared pending recovery state")
	}

	// 5. Safe retry once restore succeeds clears both dialog and persistent state.
	failRestore = false
	a.rollbackProjectTranslationImport()
	tt.Frame()
	if b, _ := os.ReadFile(act2Path); string(b) != act2Orig {
		t.Fatalf("act2.ktr was not restored on retry: got %q, want %q", b, act2Orig)
	}
	if a.hasTranslationImportRecovery() || len(a.files.translationReport.backups) != 0 || len(a.files.translationReport.result.RecoveryNeeded) != 0 {
		t.Fatalf("expected recovery state cleared after successful retry: persistent=%+v dialogBackups=%d dialogRecovery=%+v",
			a.files.translationRecovery, len(a.files.translationReport.backups), a.files.translationReport.result.RecoveryNeeded)
	}

	// 6. Explicit user discard clears unresolved snapshots and warnings.
	a.dismissTranslationImportReport()
	tt.Frame()
	a.requestProjectFile(act1Path)
	tt.Frame()
	failRestore = true
	act2Writes = 0
	a.importTranslationTable()
	waitTransfer(t, a, tt)
	a.confirmProjectTranslationImport()
	waitTransfer(t, a, tt)
	a.dismissTranslationImportReport()
	tt.Frame()
	tt.Frame()
	if !a.hasTranslationImportRecovery() {
		t.Fatal("expected pending recovery before explicit discard")
	}
	if err := tt.Click(tr("translationCSVReportDiscard")); err != nil {
		t.Fatalf("Discard Recovery button click failed: %v", err)
	}
	tt.Frame()
	if a.hasTranslationImportRecovery() || len(a.files.translationRecovery.backups) != 0 || len(a.files.translationRecovery.result.RecoveryNeeded) != 0 {
		t.Fatalf("explicit discard did not clear pending recovery state: %+v", a.files.translationRecovery)
	}
	if tt.HasText(tr("translationCSVRecoveryReopen")) {
		t.Fatal("persistent recovery bar still visible after explicit discard")
	}
}

func TestProjectTranslationImportBlockedWhileRecoveryPending(t *testing.T) {
	dir := t.TempDir()
	writeOverviewFile(t, dir, "_project.ktr", "@defaultLang: zh\n")
	act1Orig := ": 活动\n"
	act2Orig := ": 剧本二\n"
	act3Orig := ": 剧本三\n"
	act1Path := writeOverviewFile(t, dir, "act1.ktr", act1Orig)
	act2Path := writeOverviewFile(t, dir, "act2.ktr", act2Orig)
	act3Path := writeOverviewFile(t, dir, "act3.ktr", act3Orig)

	a, tt := openTestLab(t, ": placeholder", 1080)
	t.Cleanup(a.closePreview)
	tt.SetPreferences(ui.Preferences{ReduceMotion: true})
	a.requestProjectPath(dir)
	a.requestProjectFile(act1Path)
	tt.Frame()

	resolvedAct2, err := filepath.EvalSymlinks(act2Path)
	if err != nil {
		t.Fatal(err)
	}
	resolvedAct3, err := filepath.EvalSymlinks(act3Path)
	if err != nil {
		t.Fatal(err)
	}

	batchACSV := filepath.Join(t.TempDir(), "batch_a.csv")
	writeTestScript(t, batchACSV, "file,id,zh,en\n"+
		"act2.ktr,root/1,剧本二,Batch A act2\n"+
		"act3.ktr,root/1,剧本三,Batch A act3\n"+
		"act1.ktr,root/1,活动,Batch A act1\n")

	// Disjoint second batch: targets act3.ktr alone.
	batchBCSV := filepath.Join(t.TempDir(), "batch_b.csv")
	writeTestScript(t, batchBCSV, "file,id,zh,en\n"+
		"act3.ktr,root/1,剧本三,Batch B act3\n")

	// Overlapping second batch: targets act2.ktr (already modified by A) and act3.ktr.
	batchCCSV := filepath.Join(t.TempDir(), "batch_c.csv")
	writeTestScript(t, batchCCSV, "file,id,zh,en\n"+
		"act2.ktr,root/1,剧本二,Batch C act2\n"+
		"act3.ktr,root/1,剧本三,Batch C act3\n")

	failAct3Save := true
	failAct2Restore := true
	act2Writes := 0
	saveCalls := 0
	a.files.saveProjectCSVFile = func(path, text string) error {
		saveCalls++
		if failAct3Save && sameFilePath(path, resolvedAct3) {
			return errors.New("simulated save failure on act3")
		}
		if sameFilePath(path, resolvedAct2) {
			act2Writes++
			if act2Writes >= 2 && failAct2Restore {
				return errors.New("simulated restore failure on act2")
			}
		}
		return ktory.WriteTextFile(path, text)
	}

	dialogs := &testFileDialogs{openPath: batchACSV}
	a.files.dialogs = dialogs

	runBatchAWithPendingRecovery := func() string {
		failAct3Save = true
		failAct2Restore = true
		act2Writes = 0
		dialogs.openPath = batchACSV
		a.importTranslationTable()
		waitTransfer(t, a, tt)
		if !a.files.translationPreview.open {
			t.Fatal("expected preview modal for batch A")
		}
		a.confirmProjectTranslationImport()
		waitTransfer(t, a, tt)
		if !a.files.translationReport.open {
			t.Fatal("expected report modal after batch A failure")
		}
		if len(a.files.translationRecovery.result.RecoveryNeeded) != 1 ||
			a.files.translationRecovery.result.RecoveryNeeded[0].File != "act2.ktr" ||
			len(a.files.translationRecovery.backups) != 1 ||
			a.files.translationRecovery.backups[0].OriginalText != act2Orig {
			t.Fatalf("unexpected pending recovery after batch A: recovery=%+v backups=%+v",
				a.files.translationRecovery.result.RecoveryNeeded, a.files.translationRecovery.backups)
		}
		b, err := os.ReadFile(act2Path)
		if err != nil || !strings.Contains(string(b), "@en: Batch A act2") {
			t.Fatalf("expected act2.ktr to contain batch A text on disk, got %q (err=%v)", b, err)
		}
		// Close report without retrying or discarding recovery.
		a.dismissTranslationImportReport()
		tt.Frame()
		tt.Frame()
		return string(b)
	}

	assertRecoveryIntact := func(stage string, expectedAct2Disk string) {
		t.Helper()
		if a.files.translationPreview.open || a.files.transfer.open {
			t.Fatalf("%s: expected second import blocked before preview/transfer, preview=%v transfer=%v",
				stage, a.files.translationPreview.open, a.files.transfer.open)
		}
		if b, _ := os.ReadFile(act2Path); string(b) != expectedAct2Disk {
			t.Fatalf("%s: act2.ktr disk contents changed: got %q, want %q", stage, b, expectedAct2Disk)
		}
		if b, _ := os.ReadFile(act3Path); string(b) != act3Orig {
			t.Fatalf("%s: act3.ktr disk contents changed: got %q, want %q", stage, b, act3Orig)
		}
		if len(a.files.translationRecovery.result.RecoveryNeeded) != 1 ||
			a.files.translationRecovery.result.RecoveryNeeded[0].File != "act2.ktr" {
			t.Fatalf("%s: pending recovery warning lost: %+v", stage, a.files.translationRecovery.result.RecoveryNeeded)
		}
		if len(a.files.translationRecovery.backups) != 1 ||
			a.files.translationRecovery.backups[0].Relative != "act2.ktr" ||
			a.files.translationRecovery.backups[0].OriginalText != act2Orig {
			t.Fatalf("%s: original act2.ktr snapshot lost: %+v", stage, a.files.translationRecovery.backups)
		}
		if a.files.toast.Text != messages().TranslationCSVRecoveryBlocked(1) {
			t.Fatalf("%s: expected recovery-blocked toast %q, got %q", stage, messages().TranslationCSVRecoveryBlocked(1), a.files.toast.Text)
		}
		if len(a.files.toast.Actions) != 1 || a.files.toast.Actions[0].Label != tr("translationCSVRecoveryReopen") {
			t.Fatalf("%s: expected Open Recovery action on blocked toast, got %+v", stage, a.files.toast.Actions)
		}
	}

	// 1. Trigger batch A recovery failure and dismiss the report.
	act2FromA := runBatchAWithPendingRecovery()

	// Allow disk saves to succeed so any unblocked import would have written to disk.
	failAct3Save = false
	savesBeforeSecond := saveCalls

	// 2. Attempt disjoint batch B (act3.ktr alone): must be blocked before any writes.
	dialogs.openPath = batchBCSV
	a.importTranslationTable()
	tt.Frame()
	if saveCalls != savesBeforeSecond {
		t.Fatalf("disjoint batch B triggered %d unexpected save calls while recovery pending", saveCalls-savesBeforeSecond)
	}
	assertRecoveryIntact("disjoint batch B", act2FromA)

	// 3. Attempt overlapping batch C (act2.ktr + act3.ktr): must be blocked before any writes.
	dialogs.openPath = batchCCSV
	a.importTranslationTable()
	tt.Frame()
	if saveCalls != savesBeforeSecond {
		t.Fatalf("overlapping batch C triggered %d unexpected save calls while recovery pending", saveCalls-savesBeforeSecond)
	}
	assertRecoveryIntact("overlapping batch C", act2FromA)

	// 4. Reopen recovery via the blocked toast action and verify warning, snapshot, and recovery controls.
	a.files.toast.Actions[0].Run()
	tt.Frame()
	if !a.files.translationReport.open {
		t.Fatal("blocked toast Open Recovery action did not reopen recovery report")
	}
	if len(a.files.translationReport.result.RecoveryNeeded) != 1 ||
		a.files.translationReport.result.RecoveryNeeded[0].File != "act2.ktr" ||
		len(a.files.translationReport.backups) != 1 ||
		a.files.translationReport.backups[0].OriginalText != act2Orig {
		t.Fatalf("reopened recovery report mismatch: recovery=%+v backups=%+v",
			a.files.translationReport.result.RecoveryNeeded, a.files.translationReport.backups)
	}
	if !tt.HasText(tr("translationCSVReportRetryRollback")) ||
		!tt.HasText(tr("translationCSVReportExportOriginal")) ||
		!tt.HasText(tr("translationCSVReportDiscard")) {
		t.Fatalf("reopened recovery report missing controls: %v", tt.Texts())
	}

	// 5. Exporting a copy and closing the report must leave recovery available and imports still blocked.
	exportPath := filepath.Join(t.TempDir(), "act2.original.ktr")
	dialogs.savePath = exportPath
	a.exportProjectTranslationBackup("act2.ktr")
	if b, err := os.ReadFile(exportPath); err != nil || string(b) != act2Orig {
		t.Fatalf("exported original snapshot mismatch: got %q, want %q, err=%v", b, act2Orig, err)
	}
	a.dismissTranslationImportReport()
	tt.Frame()
	tt.Frame()
	dialogs.openPath = batchBCSV
	a.importTranslationTable()
	tt.Frame()
	assertRecoveryIntact("after export and close", act2FromA)

	// 6. After successful recovery retry, a new project import (batch B) can proceed.
	a.reopenTranslationImportRecovery()
	tt.Frame()
	failAct2Restore = false
	a.rollbackProjectTranslationImport()
	tt.Frame()
	if b, _ := os.ReadFile(act2Path); string(b) != act2Orig {
		t.Fatalf("act2.ktr not restored on retry: got %q, want %q", b, act2Orig)
	}
	if a.hasTranslationImportRecovery() {
		t.Fatalf("expected recovery cleared after successful retry: %+v", a.files.translationRecovery)
	}
	a.dismissTranslationImportReport()
	tt.Frame()

	dialogs.openPath = batchBCSV
	a.importTranslationTable()
	waitTransfer(t, a, tt)
	if !a.files.translationPreview.open {
		t.Fatal("expected batch B preview to open after successful recovery")
	}
	a.confirmProjectTranslationImport()
	waitTransfer(t, a, tt)
	if b, _ := os.ReadFile(act3Path); !strings.Contains(string(b), "@en: Batch B act3") {
		t.Fatalf("batch B did not update act3.ktr after recovery: got %q", b)
	}
	if b, _ := os.ReadFile(act2Path); string(b) != act2Orig {
		t.Fatalf("act2.ktr unexpectedly changed during batch B: got %q", b)
	}
	a.dismissTranslationImportReport()
	tt.Frame()

	// 7. After explicit discard of pending recovery, a new overlapping project import (batch C) can proceed.
	writeTestScript(t, act3Path, act3Orig)
	act2FromA = runBatchAWithPendingRecovery()
	failAct3Save = false
	dialogs.openPath = batchCCSV
	a.importTranslationTable()
	tt.Frame()
	assertRecoveryIntact("before explicit discard", act2FromA)

	a.discardTranslationImportRecovery()
	tt.Frame()
	if a.hasTranslationImportRecovery() {
		t.Fatalf("expected recovery cleared after explicit discard: %+v", a.files.translationRecovery)
	}

	failAct2Restore = false
	dialogs.openPath = batchCCSV
	a.importTranslationTable()
	waitTransfer(t, a, tt)
	if !a.files.translationPreview.open {
		t.Fatal("expected batch C preview to open after explicit discard")
	}
	a.confirmProjectTranslationImport()
	waitTransfer(t, a, tt)
	if b, _ := os.ReadFile(act2Path); !strings.Contains(string(b), "@en: Batch C act2") {
		t.Fatalf("batch C did not update act2.ktr after explicit discard: got %q", b)
	}
	if b, _ := os.ReadFile(act3Path); !strings.Contains(string(b), "@en: Batch C act3") {
		t.Fatalf("batch C did not update act3.ktr after explicit discard: got %q", b)
	}
}
