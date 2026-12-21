package main

import (
	"encoding/csv"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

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
			if err != nil || result != (ktory.TranslationImportResult{Changed: 1, Added: 5}) ||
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
		a.files.toast.Hold != 6*time.Second || a.files.toast.Text != want {
		t.Fatalf("wrong import result: %v, %+v", a.doc.Dirty(), a.files.toast)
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
