package ktory

import (
	"context"
	"encoding/csv"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"ktorium/locales"
)

func TestTranslationTableRoundTripAndProjection(t *testing.T) {
	for _, sample := range []struct {
		name      string
		languages []string
	}{
		{"lab", []string{"zh", "ja", "en"}},
		{"scarborough", []string{"ja", "zh", "en"}},
	} {
		t.Run(sample.name, func(t *testing.T) {
			sourcePath := filepath.Join("samples", sample.name+".ktr")
			raw, err := os.ReadFile(sourcePath)
			if err != nil {
				t.Fatal(err)
			}
			path := filepath.Join(t.TempDir(), sample.name+".ktr")
			if err := os.WriteFile(path, raw, 0600); err != nil {
				t.Fatal(err)
			}
			doc, err := OpenDocument(path)
			if err != nil {
				t.Fatal(err)
			}
			editor := doc.Editor
			caret := editor.Cursor
			table, count := editor.ExportTranslationTable()
			if !strings.HasPrefix(table, "\ufeff") || !strings.HasSuffix(table, "\r\n") || doc.Dirty() {
				t.Fatalf("export did not preserve the document or emit a BOM and CRLF")
			}
			records := readExportAsSpreadsheet(t, table)
			if want := append([]string{"id", "type", "section", "speaker"}, sample.languages...); !slices.Equal(records[0], want) {
				t.Fatalf("header = %q, want %q", records[0], want)
			}
			view := translationEditor(editor.Text, "", "")
			var blocks []Block
			bySection := make(map[string]int)
			for _, block := range view.Blocks {
				var id, kind, section, speaker string
				switch {
				case block.Kind == SpeakerDeclaration:
					id, kind = "speaker:"+block.SpeakerName, "speaker"
				case block.Line.IsBeat(), block.Kind == Option:
					section, kind, speaker = block.Line.Section, "line", block.Line.Speaker
					if block.Kind == Option {
						kind, speaker = "option", ""
					}
					bySection[section]++
					name := section
					if name == "" {
						name = "root"
					}
					id = name + "/" + strconv.Itoa(bySection[section])
				default:
					continue
				}
				index := 1 + len(blocks)
				if index >= len(records) || !slices.Equal(records[index][:4], []string{id, kind, section, speaker}) {
					t.Fatalf("metadata of item %d doesn't match its translation row: %s %s %s %s", index, id, kind, section, speaker)
				}
				blocks = append(blocks, block)
			}
			if count != len(blocks) || len(records) != count+1 {
				t.Fatalf("exported %d items with %d data records, projection has %d", count, len(records)-1, len(blocks))
			}
			for i, locale := range sample.languages {
				view.SetTranslationLanguages("", locale)
				for j, base := range blocks {
					block, _ := view.block(base.ID)
					var want string
					switch {
					case block.Kind == SpeakerDeclaration && strings.EqualFold(locale, view.Script.Language), block.TargetIsOriginal:
						want = block.Original
					default:
						cell, _ := block.Cell(TranslationField)
						want = cell.Text
					}
					if got := records[j+1][i+4]; got != want {
						t.Errorf("%s %s = %q, projection has %q", records[j+1][0], locale, got, want)
					}
				}
			}
			result, err := editor.ImportTranslationTable(table)
			if err != nil || !importResultMatches(result, TranslationImportResult{}) ||
				result.Message() != "译文表与剧本内容一致，无需导入" || doc.Dirty() || editor.Cursor != caret || editor.Undo() {
				t.Fatalf("reimport modified editor or history: %+v, %v", result, err)
			}
			if err := doc.Save(); err != nil {
				t.Fatal(err)
			}
			saved, err := os.ReadFile(path)
			if err != nil || string(saved) != string(raw) {
				t.Fatalf("saved bytes differ after round trip: %v", err)
			}
		})
	}
}

func readExportAsSpreadsheet(t *testing.T, data string) [][]string {
	t.Helper()
	records, err := csv.NewReader(strings.NewReader(strings.TrimPrefix(data, "\ufeff"))).ReadAll()
	if err != nil {
		t.Fatal(err)
	}
	return records
}

func TestTranslationTableExportKeepsFencesAndQuotes(t *testing.T) {
	const source = "@defaultLang: zh\n: '''\n  a,\"b\"\n  ''' .voice(raw) // keep\n  @ja: 本文\n: 下一拍\n  @ja: '''\n  x,\"y\"\n  '''\n"
	editor := NewEditor(source)
	data, count := editor.ExportTranslationTable()
	rows := readExportAsSpreadsheet(t, data)
	want := [][]string{
		{"id", "type", "section", "speaker", "zh", "ja"},
		{"root/1", "line", "", "", "'''\n  a,\"b\"\n  '''", "本文"},
		{"root/2", "line", "", "", "下一拍", "'''\n  x,\"y\"\n  '''"},
	}
	if count != 2 || !reflect.DeepEqual(rows, want) {
		t.Fatalf("export = %q, want %q", rows, want)
	}
	result, err := editor.ImportTranslationTable(data)
	if err != nil || !importResultMatches(result, TranslationImportResult{}) || editor.Text != source {
		t.Fatalf("unchanged fenced rows were reported as skipped: %+v, %v", result, err)
	}
}

func TestTranslationTableRelocatesAndReportsChangedOriginal(t *testing.T) {
	for _, sample := range []struct {
		name, section, before, replacement string
		ordinals                           [3]int
	}{
		{"lab", "UpperLadder", "……那是船吗？", "这个原文已经改了。", [3]int{1, 2, 3}},
		{"scarborough", "ScarboroughLyrics", "He once was a true love of mine.", "This original changed.", [3]int{3, 4, 5}},
	} {
		t.Run(sample.name, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join("samples", sample.name+".ktr"))
			if err != nil {
				t.Fatal(err)
			}
			source := string(raw)
			data, _ := NewEditor(source).ExportTranslationTable()
			records, err := readTranslationCSV(data)
			if err != nil {
				t.Fatal(err)
			}
			ja := slices.Index(records[0], "ja")
			updates := [][]string{records[0]}
			for _, ordinal := range sample.ordinals {
				updates = append(updates, tableRecord(t, records, sample.section+"/"+strconv.Itoa(ordinal)))
			}
			records = updates
			records[1][ja], records[2][ja], records[3][ja] = "移動した訳一", "移動した訳二", "移動した訳三"
			var first string
			for _, line := range NewEditor(source).Script.Lines {
				if line.Section == sample.section && line.IsBeat() {
					first = source[line.Start:line.End]
					break
				}
			}
			if first == "" {
				t.Fatal("sample section has no beats")
			}
			eol := "\n"
			if strings.Contains(source, "\r\n") {
				eol = "\r\n"
			}
			inserted := strings.Replace(source, first, "  : Inserted original."+eol+first, 1)
			editor := NewEditor(inserted)
			result, err := editor.ImportTranslationTable(writeTranslationCSV(records))
			if err != nil || !importResultMatches(result, TranslationImportResult{Changed: 3}) {
				t.Fatalf("moved rows import = %+v, %v", result, err)
			}

			moved, _ := editor.ExportTranslationTable()
			movedRows := readExportAsSpreadsheet(t, moved)
			for i, ordinal := range sample.ordinals {
				row := tableRecord(t, movedRows, sample.section+"/"+strconv.Itoa(ordinal+1))
				if got := row[ja]; got != records[i+1][ja] {
					t.Errorf("translation went to the wrong row: %q", row)
				}
			}

			changed := strings.Replace(inserted, sample.before, sample.replacement, 1)
			editor = NewEditor(changed)
			result, err = editor.ImportTranslationTable(writeTranslationCSV(records))
			msgs := locales.Interface()
			reason := msgs.TranslationCSVSkipReason(msgs.TranslationCSVOriginalChanged(), "1")
			message := msgs.TranslationCSVSkipped(msgs.TranslationCSVImported("2", "0"), 1, reason)
			if err != nil || !importResultMatches(result, TranslationImportResult{Changed: 2, Skipped: 1, OriginalChanged: 1}) ||
				result.Message() != message {
				t.Fatalf("changed original import = %+v, %v, message %q", result, err, result.Message())
			}
			if strings.Contains(editor.Text, records[2][ja]) {
				t.Fatal("the translation of the changed original was written")
			}
		})
	}
}

func tableRecord(t *testing.T, records [][]string, id string) []string {
	t.Helper()
	for _, row := range records[1:] {
		if row[0] == id {
			return row
		}
	}
	t.Fatalf("export has no item %q", id)
	return nil
}

func TestTranslationTableImportSkipsUnsafeOrUnmatchedCells(t *testing.T) {
	const source = "@defaultLang: zh\n@speaker a: zh=甲 | ja=名前\n: '''\n  protected\n  '''\n: 一\n  @ja: 保持\n: 二\n: 同じ\n: 同じ\n"
	editor := NewEditor(source)
	const data = "id,type,zh,ja,ko,notes,EN\n" +
		"speaker:a,speaker,甲,bad|name,새 이름,ignore,ignore\n" +
		"root/1,line,\"'''\n  protected\n  '''\",\"'''\n  unclosed\"\n" +
		"root/2,line,一,,\"'''\n  also unclosed\"\n" +
		"root/3,line,同じ,ambiguous\n" +
		"root/99,line,missing,missing\n"
	result, err := editor.ImportTranslationTable(data)
	want := TranslationImportResult{Added: 1, Skipped: 5, OriginalChanged: 1, Missing: 1, Multiline: 2, Invalid: 1}
	if err != nil || !importResultMatches(result, want) || len(result.Skips) != 5 {
		t.Fatalf("import = %+v, %v, want %+v", result, err, want)
	}
	wantText(t, editor, strings.Replace(source, "ja=名前", "ja=名前 | ko=새 이름", 1))
	msgs := locales.Interface()
	reasons := []string{
		msgs.TranslationCSVSkipReason(msgs.TranslationCSVOriginalChanged(), "1"),
		msgs.TranslationCSVSkipReason(msgs.TranslationCSVLocationMissing(), "1"),
		msgs.TranslationCSVSkipReason(msgs.TranslationCSVMultiline(), "2"),
		msgs.TranslationCSVSkipReason(msgs.TranslationCSVInvalidRow(), "1"),
	}
	message := msgs.TranslationCSVSkipped(msgs.TranslationCSVImported("0", "1"), 5, strings.Join(reasons, msgs.TranslationCSVReasonSeparator()))
	if result.Message() != message {
		t.Fatalf("message = %q", result.Message())
	}
	if result.Skips[0].CSVRow != 2 || result.Skips[0].ID != "speaker:a" || result.Skips[0].Locale != "ja" ||
		result.Skips[1].CSVRow != 3 || result.Skips[1].ID != "root/1" || result.Skips[1].Reason != msgs.TranslationCSVUnbalancedFence() ||
		result.Skips[4].CSVRow != 6 || result.Skips[4].ID != "root/99" || result.Skips[4].Reason != msgs.TranslationCSVLocationMissing() {
		t.Fatalf("unexpected skip diagnostics: %+v", result.Skips)
	}

	for _, invalid := range []string{"", "\ufeffid,type,section,speaker\r\n", "type,zh\n", "id,EN,no_language\n"} {
		if _, err := editor.ImportTranslationTable(invalid); !errors.Is(err, ErrTranslationTableHeader) {
			t.Errorf("malformed header %q returned %v", invalid, err)
		}
	}
}

func TestTranslationTablePreservesUndeclaredOriginalAndCurrentView(t *testing.T) {
	const source = "\ufeff// keep\r\n: Original\r\n: The next line"
	editor := NewEditor(source)
	editor.SetMode(ScriptMode)
	id := editor.SourceLineID(2)
	editor.SetCursor(Position{Block: id, Field: RawField, Offset: 4}, false)
	before := editor.Cursor
	result, err := editor.ImportTranslationTable("id,source,zh-Hant\nroot/1, Original ,\"第一行\r\n第二行\"")
	if err != nil || !importResultMatches(result, TranslationImportResult{Added: 1}) || editor.Cursor != before || editor.Mode != ScriptMode {
		t.Fatalf("import = %+v, %v, caret = %v, mode = %v", result, err, editor.Cursor, editor.Mode)
	}
	want := "\ufeff// keep\r\n: Original\r\n  @zh-Hant: 第一行 第二行\r\n: The next line"
	wantText(t, editor, want)
	if !editor.Undo() || editor.Cursor != before || editor.Undo() {
		t.Fatal("import was not one undo step with a stable caret")
	}
	wantText(t, editor, source)
	if !editor.Redo() {
		t.Fatal("could not redo import")
	}
	wantText(t, editor, want)
}

func TestTranslationTableUntypedSourceAndTaggedVariants(t *testing.T) {
	const source = "@speaker saki: en=Sakiko | zh=丰川 祥子\n@speaker ghost: und=ghost\n" +
		"saki: Good morning.\n  @zh: 早上好。\n#choice\n  * [@en: Go]\n  * [Stay]\n    [@zh: 留下]\n" +
		"=== Lyrics ===\n  @defaultLang: ja\n  : 朝"
	e := NewEditor(source)
	data, count := e.ExportTranslationTable()
	rows := readExportAsSpreadsheet(t, data)
	want := [][]string{
		{"id", "type", "section", "speaker", "source", "en", "zh", "ja"},
		{"speaker:saki", "speaker", "", "", "", "Sakiko", "丰川 祥子", ""},
		{"speaker:ghost", "speaker", "", "", "ghost", "", "", ""},
		{"root/1", "line", "", "saki", "Good morning.", "", "早上好。", ""},
		{"root/2", "option", "", "", "", "Go", "", ""},
		{"root/3", "option", "", "", "Stay", "", "留下", ""},
		{"Lyrics/1", "line", "Lyrics", "", "", "", "", "朝"},
	}
	if count != 6 || !reflect.DeepEqual(rows, want) {
		t.Fatalf("export = %q, want %q", rows, want)
	}
	if result, err := e.ImportTranslationTable(data); err != nil || !importResultMatches(result, TranslationImportResult{}) || e.CanUndo() {
		t.Fatalf("unchanged import = %+v, %v", result, err)
	}
	rows[1][5] = "wrong name"
	rows[2][7] = "幽霊"
	rows[3][6] = "早安"
	rows[4][7] = "行く"
	rows[5][4], rows[5][7] = "wrong source", "ignored"
	rows[6][5] = "Morning"
	result, err := e.ImportTranslationTable(writeTranslationCSV(rows))
	if err != nil || !importResultMatches(result, TranslationImportResult{Added: 3, Changed: 1, Skipped: 2, OriginalChanged: 2}) {
		t.Fatalf("changed import = %+v, %v", result, err)
	}
	wantText(t, e, strings.NewReplacer("und=ghost", "ja=幽霊", "早上好。", "早安", "[@en: Go]", "[@en: Go]\n    [@ja: \"行く\"]",
		": 朝", ": 朝\n    @en: Morning").Replace(source))
	if !e.Undo() || e.CanUndo() {
		t.Fatal("multi-column table did not restore in one step")
	}
	wantText(t, e, source)
}

func TestTranslationTableSourceOnlyAndInheritedOriginal(t *testing.T) {
	const source = "#choice\n  * [Go]\n    : Next"
	e := NewEditor(source)
	data, _ := e.ExportTranslationTable()
	rows := readExportAsSpreadsheet(t, data)
	if !slices.Equal(rows[0], []string{"id", "type", "section", "speaker", "source"}) ||
		rows[1][4] != "Go" || rows[2][4] != "Next" {
		t.Fatalf("untagged script gained a locale: %q", rows)
	}
	if result, err := e.ImportTranslationTable(data); err != nil || !importResultMatches(result, TranslationImportResult{}) || e.CanUndo() {
		t.Fatalf("unedited source-only CSV = %+v, %v", result, err)
	}
	result, err := e.ImportTranslationTable("id,source,zh_tw\nroot/1,Go,走\nroot/2,Next,接著")
	if err != nil || !importResultMatches(result, TranslationImportResult{Added: 2}) {
		t.Fatalf("source-only import = %+v, %v", result, err)
	}
	wantText(t, e, "#choice\n  * [Go]\n    [@zh-TW: \"走\"]\n    : Next\n      @zh-TW: 接著")
	if !e.Undo() {
		t.Fatal("could not undo source-only import")
	}

	e.SetProjectDefaults("en", nil)
	data, _ = e.ExportTranslationTable()
	rows = readExportAsSpreadsheet(t, data)
	if !slices.Equal(rows[0], []string{"id", "type", "section", "speaker", "en"}) {
		t.Fatalf("inherited original not in the language column: %q", rows)
	}
	result, err = e.ImportTranslationTable("id,en,ja,zh\nroot/2,Next,次,接着")
	if err != nil || !importResultMatches(result, TranslationImportResult{Added: 2}) || e.Script.Language != "en" || e.Script.HasDefaultLanguage {
		t.Fatalf("import overrode the inherited default: %+v, %v, %q", result, err, e.Script.Language)
	}
	wantText(t, e, source+"\n      @ja: 次\n      @zh: 接着")
}

func TestTranslationTableImportKeepsTheWritingDraft(t *testing.T) {
	const source = "@defaultLang: zh\n: 第一拍\n: 下一拍"
	editor := NewEditor(source)
	draft := editor.makeDraft(2, "", 0, -1, SpeakerField)
	editor.SetCursor(Position{Block: draft.id, Field: BodyField}, false)
	before := editor.Cursor
	result, err := editor.ImportTranslationTable("id,zh,en\nroot/1,第一拍,First")
	if err != nil || result.Added != 1 || editor.Cursor != before || editor.draft.atLine != 3 {
		t.Fatalf("import displaced the draft: %+v, %v, caret %v, draft %+v", result, err, editor.Cursor, editor.draft)
	}
	editor.Type("新一拍", time.Time{})
	if !strings.HasSuffix(editor.Text, "  @en: First\n: 新一拍\n: 下一拍") {
		t.Fatalf("draft wrote at the wrong location: %q", editor.Text)
	}
}

func importResultMatches(got, want TranslationImportResult) bool {
	return got.Changed == want.Changed &&
		got.Added == want.Added &&
		got.Skipped == want.Skipped &&
		got.OriginalChanged == want.OriginalChanged &&
		got.Missing == want.Missing &&
		got.Multiline == want.Multiline &&
		got.Invalid == want.Invalid
}

func TestTranslationTableMultilineFencedRoundTrip(t *testing.T) {
	const source = "@defaultLang: zh\n: '''\n  第一行\n  第二行\n  ''' .voice(raw) // keep\n  @ja: '''\n  古い一行目\n  古い二行目\n  ''' // ja-note\n: 单行原文\n"
	editor := NewEditor(source)
	data, count := editor.ExportTranslationTable()
	if count != 2 {
		t.Fatalf("exported %d rows, want 2", count)
	}
	rows := readExportAsSpreadsheet(t, data)
	rows[0] = append(rows[0], "en")
	rows[1] = append(rows[1], "'''\n  Line one\n  Line two\n  '''")
	rows[1][5] = "'''\n  新しい一行目\n  新しい二行目\n  '''"
	rows[2] = append(rows[2], "'''\n  Fenced on single beat\n  '''")

	result, err := editor.ImportTranslationTable(writeTranslationCSV(rows))
	if err != nil || !importResultMatches(result, TranslationImportResult{Changed: 1, Added: 2}) || len(result.Skips) != 0 {
		t.Fatalf("multiline import = %+v, %v", result, err)
	}
	if !strings.Contains(editor.Text, "// ja-note") || !strings.Contains(editor.Text, ".voice(raw) // keep") {
		t.Fatalf("multiline replacement lost trailing tags or comments:\n%s", editor.Text)
	}

	reexported, _ := editor.ExportTranslationTable()
	gotRows := readExportAsSpreadsheet(t, reexported)
	jaCol := slices.Index(gotRows[0], "ja")
	enCol := slices.Index(gotRows[0], "en")
	if gotRows[1][jaCol] != "'''\n  新しい一行目\n  新しい二行目\n  '''" ||
		gotRows[1][enCol] != "'''\n  Line one\n  Line two\n  '''" ||
		gotRows[2][enCol] != "'''\n  Fenced on single beat\n  '''" {
		t.Fatalf("re-exported multiline rows did not match localizedText: %q", gotRows)
	}
	// Re-importing the re-exported CSV must be a no-op.
	noop, err := editor.ImportTranslationTable(reexported)
	if err != nil || !importResultMatches(noop, TranslationImportResult{}) {
		t.Fatalf("re-import of multiline CSV was not a no-op: %+v, %v", noop, err)
	}
}

func TestProjectTranslationTableExportAndImport(t *testing.T) {
	e1 := NewEditor("@defaultLang: zh\n: 你好\n  @ja: こんにちは\n")
	e2 := NewEditor("@defaultLang: zh\n=== Act2 ===\n  : 再见\n    @en: Goodbye\n")

	csvData, count := ExportProjectTranslationTable([]ProjectTranslationScript{
		{Relative: "a.ktr", Editor: e1},
		{Relative: "chapters/b.ktr", Editor: e2},
	})
	if count != 2 || !strings.HasPrefix(csvData, "\ufeff") {
		t.Fatalf("export count = %d, bom = %v", count, strings.HasPrefix(csvData, "\ufeff"))
	}
	rows := readExportAsSpreadsheet(t, csvData)
	wantHeader := []string{"file", "id", "type", "section", "speaker", "en", "ja", "zh"}
	if !slices.Equal(rows[0], wantHeader) {
		t.Fatalf("header = %q, want %q", rows[0], wantHeader)
	}
	if rows[1][0] != "a.ktr" || rows[1][1] != "root/1" || rows[2][0] != "chapters/b.ktr" || rows[2][1] != "Act2/1" {
		t.Fatalf("unexpected rows: %q", rows)
	}

	// Modify translations for both scripts and add a missing file row.
	rows[1][5] = "Hello"
	rows[2][6] = "さようなら"
	rows = append(rows, []string{"missing.ktr", "root/1", "line", "", "", "Missing", "", "缺"})

	saved := map[string]string{}
	result, err := ImportProjectTranslationTable(writeTranslationCSV(rows), ProjectTranslationImportOptions{
		ActiveRelative: "a.ktr",
		ActiveEditor:   e1,
		Resolve: func(rel string) (string, string, error) {
			switch rel {
			case "a.ktr", "chapters/b.ktr":
				return "/proj/" + rel, rel, nil
			default:
				return "", "", os.ErrNotExist
			}
		},
		Load: func(path, rel string) (*Editor, error) {
			if rel == "chapters/b.ktr" {
				return e2, nil
			}
			return nil, os.ErrNotExist
		},
		Save: func(path, text string) error {
			saved[path] = text
			return nil
		},
	})
	if err != nil || !result.Project || !importResultMatches(result, TranslationImportResult{Added: 2, Skipped: 1, Missing: 1}) ||
		result.FilesUpdated != 2 || len(result.Skips) != 1 || result.Skips[0].File != "missing.ktr" || result.Skips[0].CSVRow != 4 {
		t.Fatalf("project import = %+v, %v", result, err)
	}
	if !strings.Contains(e1.Text, "@en: Hello") || !e1.CanUndo() {
		t.Fatalf("active editor not updated with undo history:\n%s", e1.Text)
	}
	if !strings.Contains(saved["/proj/chapters/b.ktr"], "@ja: さようなら") {
		t.Fatalf("non-active script not saved:\n%v", saved)
	}
}

func TestProjectTranslationImportRollbackOnSecondFileFailure(t *testing.T) {
	origA := "@defaultLang: zh\n: 主角台词\n"
	origB := "@defaultLang: zh\n: 第一文件\n"
	origC := "@defaultLang: zh\n: 第二文件\n"

	csvText := "file,id,zh,en\n" +
		"a.ktr,root/1,主角台词,Hero line\n" +
		"b.ktr,root/1,第一文件,First file\n" +
		"c.ktr,root/1,第二文件,Second file\n" +
		"missing.ktr,root/1,缺失,Missing\n"

	t.Run("RestoresFirstFileWhenSecondSaveFails", func(t *testing.T) {
		active := NewEditor(origA)
		disk := map[string]string{
			"/proj/b.ktr": origB,
			"/proj/c.ktr": origC,
		}
		injected := errors.New("disk full on second file")
		saveCalls := 0
		result, err := ImportProjectTranslationTable(csvText, ProjectTranslationImportOptions{
			ActiveRelative: "a.ktr",
			ActiveEditor:   active,
			Resolve: func(rel string) (string, string, error) {
				switch rel {
				case "a.ktr", "b.ktr", "c.ktr":
					return "/proj/" + rel, rel, nil
				default:
					return "", "", os.ErrNotExist
				}
			},
			Load: func(path, rel string) (*Editor, error) {
				text, ok := disk[path]
				if !ok {
					return nil, os.ErrNotExist
				}
				return NewEditor(text), nil
			},
			Read: func(path string) (string, error) {
				text, ok := disk[path]
				if !ok {
					return "", os.ErrNotExist
				}
				return text, nil
			},
			Save: func(path, text string) error {
				saveCalls++
				if path == "/proj/c.ktr" {
					return injected
				}
				disk[path] = text
				return nil
			},
		})
		if !errors.Is(err, injected) {
			t.Fatalf("err = %v, want %v", err, injected)
		}
		if saveCalls != 3 { // write b, fail c, restore b
			t.Fatalf("saveCalls = %d, want 3 (write b, fail c, restore b)", saveCalls)
		}
		if disk["/proj/b.ktr"] != origB {
			t.Fatalf("first file was not rolled back:\ngot:\n%s\nwant:\n%s", disk["/proj/b.ktr"], origB)
		}
		if disk["/proj/c.ktr"] != origC {
			t.Fatalf("second file was modified:\n%s", disk["/proj/c.ktr"])
		}
		if active.Text != origA || active.CanUndo() {
			t.Fatalf("active editor was modified on failed import:\n%s", active.Text)
		}
		if !slices.Equal(result.RestoredFiles, []string{"b.ktr"}) || len(result.ChangedFiles) != 0 ||
			len(result.RecoveryNeeded) != 0 || result.FilesUpdated != 0 || result.Error == "" || len(result.Skips) != 1 {
			t.Fatalf("unexpected rollback result: %+v", result)
		}
		report := result.FormatReport()
		if !strings.Contains(report, "b.ktr") || !strings.Contains(report, "c.ktr") || !strings.Contains(report, "missing.ktr") {
			t.Fatalf("report missing failure/restored/skip details:\n%s", report)
		}
	})

	t.Run("ReportsRecoveryNeededWhenRollbackFails", func(t *testing.T) {
		active := NewEditor(origA)
		disk := map[string]string{
			"/proj/b.ktr": origB,
			"/proj/c.ktr": origC,
		}
		saveErr := errors.New("write c failed")
		restoreErr := errors.New("restore b failed")
		result, err := ImportProjectTranslationTable(csvText, ProjectTranslationImportOptions{
			ActiveRelative: "a.ktr",
			ActiveEditor:   active,
			Resolve: func(rel string) (string, string, error) {
				switch rel {
				case "a.ktr", "b.ktr", "c.ktr":
					return "/proj/" + rel, rel, nil
				default:
					return "", "", os.ErrNotExist
				}
			},
			Load: func(path, rel string) (*Editor, error) {
				return NewEditor(disk[path]), nil
			},
			Read: func(path string) (string, error) {
				return disk[path], nil
			},
			Save: func(path, text string) error {
				if path == "/proj/c.ktr" {
					return saveErr
				}
				disk[path] = text
				return nil
			},
			Restore: func(path, text string) error {
				return restoreErr
			},
		})
		if !errors.Is(err, saveErr) {
			t.Fatalf("err = %v, want %v", err, saveErr)
		}
		if len(result.RestoredFiles) != 0 || !slices.Equal(result.ChangedFiles, []string{"b.ktr"}) ||
			len(result.RecoveryNeeded) != 1 || result.RecoveryNeeded[0].File != "b.ktr" ||
			!strings.Contains(result.RecoveryNeeded[0].Reason, restoreErr.Error()) {
			t.Fatalf("unexpected recovery-needed result: %+v", result)
		}
	})
}

func TestProjectTranslationImportCancellationBeforeAndDuringWrites(t *testing.T) {
	origA := "@defaultLang: zh\n: 活动\n"
	origB := "@defaultLang: zh\n: 第一\n"
	origC := "@defaultLang: zh\n: 第二\n"
	csvText := "file,id,zh,en\n" +
		"a.ktr,root/1,活动,Active\n" +
		"b.ktr,root/1,第一,One\n" +
		"c.ktr,root/1,第二,Two\n" +
		"missing.ktr,root/1,缺,Missing\n"

	prepare := func(t *testing.T, active *Editor, disk map[string]string) ProjectTranslationImportPlan {
		t.Helper()
		plan, err := PrepareProjectTranslationImport(csvText, ProjectTranslationImportOptions{
			ActiveRelative: "a.ktr",
			ActiveEditor:   active,
			Resolve: func(rel string) (string, string, error) {
				switch rel {
				case "a.ktr", "b.ktr", "c.ktr":
					return "/proj/" + rel, rel, nil
				default:
					return "", "", os.ErrNotExist
				}
			},
			Load: func(path, rel string) (*Editor, error) {
				return NewEditor(disk[path]), nil
			},
		})
		if err != nil {
			t.Fatal(err)
		}
		if len(plan.Files) != 3 || len(plan.Result.Changes) != 3 || len(plan.Result.Skips) != 1 {
			t.Fatalf("unexpected plan: files=%d changes=%d skips=%d", len(plan.Files), len(plan.Result.Changes), len(plan.Result.Skips))
		}
		// Prepare must never mutate active editor or disk.
		if active.Text != origA || disk["/proj/b.ktr"] != origB || disk["/proj/c.ktr"] != origC {
			t.Fatal("prepare modified active editor or disk")
		}
		return plan
	}

	t.Run("BeforeWrites", func(t *testing.T) {
		active := NewEditor(origA)
		disk := map[string]string{"/proj/b.ktr": origB, "/proj/c.ktr": origC}
		plan := prepare(t, active, disk)
		ctx, cancel := context.WithCancel(context.Background())
		cancel()
		saves := 0
		res, written, err := ApplyProjectTranslationImport(plan, ProjectTranslationApplyOptions{
			CheckCancel:  ctx.Err,
			ActiveEditor: active,
			Read:         func(path string) (string, error) { return disk[path], nil },
			Save: func(path, text string) error {
				saves++
				disk[path] = text
				return nil
			},
		})
		if !errors.Is(err, context.Canceled) || !res.Canceled || saves != 0 || len(written) != 0 ||
			len(res.ChangedFiles) != 0 || len(res.RestoredFiles) != 0 || len(res.Skips) != 1 {
			t.Fatalf("cancel before writes = %+v, saves=%d, err=%v", res, saves, err)
		}
		if active.Text != origA || disk["/proj/b.ktr"] != origB || disk["/proj/c.ktr"] != origC {
			t.Fatal("cancel before writes modified editor or disk")
		}
	})

	t.Run("DuringWrites", func(t *testing.T) {
		active := NewEditor(origA)
		disk := map[string]string{"/proj/b.ktr": origB, "/proj/c.ktr": origC}
		plan := prepare(t, active, disk)
		ctx, cancel := context.WithCancel(context.Background())
		res, written, err := ApplyProjectTranslationImport(plan, ProjectTranslationApplyOptions{
			CheckCancel:  ctx.Err,
			ActiveEditor: active,
			Read:         func(path string) (string, error) { return disk[path], nil },
			Save: func(path, text string) error {
				disk[path] = text
				if path == "/proj/b.ktr" {
					// Cancel immediately after first file is written.
					cancel()
				}
				return nil
			},
			Restore: func(path, text string) error {
				disk[path] = text
				return nil
			},
		})
		if !errors.Is(err, context.Canceled) || !res.Canceled || len(written) != 0 ||
			!slices.Equal(res.RestoredFiles, []string{"b.ktr"}) || len(res.ChangedFiles) != 0 || len(res.Skips) != 1 {
			t.Fatalf("cancel during writes = %+v, err=%v", res, err)
		}
		if active.Text != origA || disk["/proj/b.ktr"] != origB || disk["/proj/c.ktr"] != origC {
			t.Fatalf("cancel during writes did not restore original contents: a=%q b=%q c=%q", active.Text, disk["/proj/b.ktr"], disk["/proj/c.ktr"])
		}
	})
}

func TestProjectTranslationImportDetectsChangedSourceAfterPreview(t *testing.T) {
	origA := "@defaultLang: zh\n: 活动\n"
	origB := "@defaultLang: zh\n: 第一\n"
	origC := "@defaultLang: zh\n: 第二\n"
	csvText := "file,id,zh,en\n" +
		"a.ktr,root/1,活动,Active\n" +
		"b.ktr,root/1,第一,One\n" +
		"c.ktr,root/1,第二,Two\n"

	active := NewEditor(origA)
	disk := map[string]string{"/proj/b.ktr": origB, "/proj/c.ktr": origC}
	plan, err := PrepareProjectTranslationImport(csvText, ProjectTranslationImportOptions{
		ActiveRelative: "a.ktr",
		ActiveEditor:   active,
		Resolve: func(rel string) (string, string, error) {
			return "/proj/" + rel, rel, nil
		},
		Load: func(path, rel string) (*Editor, error) {
			return NewEditor(disk[path]), nil
		},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Simulate an external edit to c.ktr after preview.
	editedC := "@defaultLang: zh\n: 第二（已被修改）\n"
	disk["/proj/c.ktr"] = editedC
	saves := 0
	res, _, err := ApplyProjectTranslationImport(plan, ProjectTranslationApplyOptions{
		ActiveEditor: active,
		Read:         func(path string) (string, error) { return disk[path], nil },
		Save: func(path, text string) error {
			saves++
			disk[path] = text
			return nil
		},
	})
	if !errors.Is(err, ErrTranslationSourceChanged) || saves != 0 || !strings.Contains(res.Error, "c.ktr") {
		t.Fatalf("changed disk source = %+v, saves=%d, err=%v", res, saves, err)
	}
	if disk["/proj/b.ktr"] != origB || disk["/proj/c.ktr"] != editedC || active.Text != origA {
		t.Fatal("changed source check did not leave files untouched")
	}

	// Restore c.ktr and instead edit the active editor after preview.
	disk["/proj/c.ktr"] = origC
	active.setText("@defaultLang: zh\n: 活动（已编辑）\n")
	res, _, err = ApplyProjectTranslationImport(plan, ProjectTranslationApplyOptions{
		ActiveEditor: active,
		Read:         func(path string) (string, error) { return disk[path], nil },
		Save: func(path, text string) error {
			saves++
			disk[path] = text
			return nil
		},
	})
	if !errors.Is(err, ErrTranslationSourceChanged) || saves != 0 || !strings.Contains(res.Error, "a.ktr") {
		t.Fatalf("changed active source = %+v, saves=%d, err=%v", res, saves, err)
	}
	if disk["/proj/b.ktr"] != origB || disk["/proj/c.ktr"] != origC {
		t.Fatal("changed active source wrote disk files")
	}
}

func TestProjectTranslationImportDirtyActiveDocumentAndBackupRollback(t *testing.T) {
	dirtyA := "@defaultLang: zh\n: 未保存修改\n"
	origB := "@defaultLang: zh\n: 磁盘剧本\n"
	csvText := "file,id,zh,en\n" +
		"a.ktr,root/1,未保存修改,Unsaved edit\n" +
		"b.ktr,root/1,磁盘剧本,Disk script\n"

	active := NewEditor(dirtyA)
	disk := map[string]string{"/proj/b.ktr": origB}
	plan, err := PrepareProjectTranslationImport(csvText, ProjectTranslationImportOptions{
		ActiveRelative: "a.ktr",
		ActiveEditor:   active,
		Resolve:        func(rel string) (string, string, error) { return "/proj/" + rel, rel, nil },
		Load:           func(path, rel string) (*Editor, error) { return NewEditor(disk[path]), nil },
	})
	if err != nil {
		t.Fatal(err)
	}

	res, written, err := ApplyProjectTranslationImport(plan, ProjectTranslationApplyOptions{
		ActiveEditor: active,
		Read:         func(path string) (string, error) { return disk[path], nil },
		Save:         func(path, text string) error { disk[path] = text; return nil },
	})
	if err != nil || res.FilesUpdated != 2 || len(written) != 1 || written[0].Relative != "b.ktr" {
		t.Fatalf("apply = %+v, written=%d, err=%v", res, len(written), err)
	}
	if !strings.Contains(active.Text, "未保存修改") || !strings.Contains(active.Text, "@en: Unsaved edit") {
		t.Fatalf("dirty active text not preserved with translation:\n%s", active.Text)
	}
	if !active.Undo() || active.Text != dirtyA {
		t.Fatalf("single undo did not restore dirty active text:\n%s", active.Text)
	}
	if !strings.Contains(disk["/proj/b.ktr"], "@en: Disk script") {
		t.Fatalf("disk script not updated:\n%s", disk["/proj/b.ktr"])
	}
	restored, unrecovered, remaining := RollbackProjectTranslationFiles(written,
		func(path string) (string, error) { return disk[path], nil },
		func(path, text string) error {
			disk[path] = text
			return nil
		},
	)
	if !slices.Equal(restored, []string{"b.ktr"}) || len(unrecovered) != 0 || len(remaining) != 0 || disk["/proj/b.ktr"] != origB {
		t.Fatalf("backup rollback failed: restored=%v unrecovered=%v remaining=%d disk=%q", restored, unrecovered, len(remaining), disk["/proj/b.ktr"])
	}
}

func TestProjectTranslationRollbackPreservesNewerEdits(t *testing.T) {
	origB := "@defaultLang: zh\n: 剧本乙\n"
	origC := "@defaultLang: zh\n: 剧本丙\n"
	csvText := "file,id,zh,en\n" +
		"b.ktr,root/1,剧本乙,Script B\n" +
		"c.ktr,root/1,剧本丙,Script C\n"

	disk := map[string]string{
		"/proj/b.ktr": origB,
		"/proj/c.ktr": origC,
	}
	plan, err := PrepareProjectTranslationImport(csvText, ProjectTranslationImportOptions{
		Resolve: func(rel string) (string, string, error) { return "/proj/" + rel, rel, nil },
		Load:    func(path, rel string) (*Editor, error) { return NewEditor(disk[path]), nil },
	})
	if err != nil {
		t.Fatal(err)
	}

	// 1. Manual rollback after external edit to b.ktr.
	_, written, err := ApplyProjectTranslationImport(plan, ProjectTranslationApplyOptions{
		Read: func(path string) (string, error) { return disk[path], nil },
		Save: func(path, text string) error { disk[path] = text; return nil },
	})
	if err != nil || len(written) != 2 {
		t.Fatalf("apply failed: written=%d err=%v", len(written), err)
	}
	newerB := "@defaultLang: zh\n: 剧本乙（外部新编辑）\n@en: Script B\n"
	disk["/proj/b.ktr"] = newerB

	restored, unrecovered, remaining := RollbackProjectTranslationFiles(written,
		func(path string) (string, error) { return disk[path], nil },
		func(path, text string) error { disk[path] = text; return nil },
	)
	if !slices.Equal(restored, []string{"c.ktr"}) {
		t.Fatalf("expected c.ktr restored, got %v", restored)
	}
	if len(unrecovered) != 1 || unrecovered[0].File != "b.ktr" || !unrecovered[0].Conflict || unrecovered[0].Reason == "" {
		t.Fatalf("expected conflict for b.ktr, got %+v", unrecovered)
	}
	if len(remaining) != 1 || remaining[0].Relative != "b.ktr" || remaining[0].OriginalText != origB {
		t.Fatalf("expected original snapshot of b.ktr retained, got %+v", remaining)
	}
	if disk["/proj/b.ktr"] != newerB {
		t.Fatalf("newer edits in b.ktr were overwritten: got %q, want %q", disk["/proj/b.ktr"], newerB)
	}
	if disk["/proj/c.ktr"] != origC {
		t.Fatalf("c.ktr was not restored: got %q, want %q", disk["/proj/c.ktr"], origC)
	}

	// 2. Automatic rollback when c.ktr fails after b.ktr was externally edited mid-batch.
	disk["/proj/b.ktr"] = origB
	disk["/proj/c.ktr"] = origC
	res, autoRemaining, err := ApplyProjectTranslationImport(plan, ProjectTranslationApplyOptions{
		Read: func(path string) (string, error) { return disk[path], nil },
		Save: func(path, text string) error {
			if path == "/proj/c.ktr" {
				// Simulate an external edit to b.ktr before automatic rollback runs.
				disk["/proj/b.ktr"] = newerB
				return errors.New("disk full on c.ktr")
			}
			disk[path] = text
			return nil
		},
	})
	if err == nil {
		t.Fatal("expected save failure on c.ktr")
	}
	if disk["/proj/b.ktr"] != newerB {
		t.Fatalf("automatic rollback overwrote newer edits in b.ktr: got %q", disk["/proj/b.ktr"])
	}
	if len(res.RecoveryNeeded) != 1 || res.RecoveryNeeded[0].File != "b.ktr" || !res.RecoveryNeeded[0].Conflict {
		t.Fatalf("expected automatic rollback conflict for b.ktr, got %+v", res.RecoveryNeeded)
	}
	if len(autoRemaining) != 1 || autoRemaining[0].Relative != "b.ktr" || autoRemaining[0].OriginalText != origB {
		t.Fatalf("expected automatic rollback to retain snapshot for b.ktr, got %+v", autoRemaining)
	}
}

func TestProjectTranslationImportCancelDuringFinalDiskSave(t *testing.T) {
	dirty1 := "@defaultLang: zh\n: 初次编辑\n"
	dirty2 := "@defaultLang: zh\n: 再次编辑\n"
	origB := "@defaultLang: zh\n: 剧本乙\n"
	origC := "@defaultLang: zh\n: 剧本丙\n"

	active := NewEditor(dirty1)
	(&Document{Editor: active}).RestoreSnapshot(dirty2)
	disk := map[string]string{
		"/proj/b.ktr": origB,
		"/proj/c.ktr": origC,
	}
	csvText := "file,id,zh,en\n" +
		"b.ktr,root/1,剧本乙,Script B\n" +
		"c.ktr,root/1,剧本丙,Script C\n" +
		"a.ktr,root/1,再次编辑,Edited twice\n"

	plan, err := PrepareProjectTranslationImport(csvText, ProjectTranslationImportOptions{
		ActiveRelative: "a.ktr",
		ActiveEditor:   active,
		Resolve:        func(rel string) (string, string, error) { return "/proj/" + rel, rel, nil },
		Load:           func(path, rel string) (*Editor, error) { return NewEditor(disk[path]), nil },
	})
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	deferredCalled := false
	res, remaining, err := ApplyProjectTranslationImport(plan, ProjectTranslationApplyOptions{
		CheckCancel: ctx.Err,
		Read:        func(path string) (string, error) { return disk[path], nil },
		Save: func(path, text string) error {
			disk[path] = text
			if path == "/proj/c.ktr" {
				// Cancel during the final disk save before it returns.
				cancel()
			}
			return nil
		},
		Restore: func(path, text string) error {
			disk[path] = text
			return nil
		},
		DeferActive: func(_ ProjectTranslationFilePlan, _ func(*Editor) (TranslationImportResult, bool)) {
			deferredCalled = true
		},
	})
	if !errors.Is(err, context.Canceled) || !res.Canceled {
		t.Fatalf("expected cancellation after final disk save, got res=%+v err=%v", res, err)
	}
	if deferredCalled {
		t.Fatal("DeferActive must not be called when canceled during final disk save")
	}
	if !slices.Equal(res.RestoredFiles, []string{"c.ktr", "b.ktr"}) || len(res.ChangedFiles) != 0 || len(remaining) != 0 {
		t.Fatalf("unexpected rollback state: res=%+v remaining=%d", res, len(remaining))
	}
	if disk["/proj/b.ktr"] != origB || disk["/proj/c.ktr"] != origC {
		t.Fatalf("disk files were not restored: b=%q c=%q", disk["/proj/b.ktr"], disk["/proj/c.ktr"])
	}
	if active.Text != dirty2 || !active.Undo() || active.Text != dirty1 {
		t.Fatalf("active editor or undo history was not preserved: text=%q", active.Text)
	}
}

func TestProjectTranslationImportRetainsUnresolvedBackupsOnRecoveryFailure(t *testing.T) {
	origB := "@defaultLang: zh\n: 剧本乙\n"
	origC := "@defaultLang: zh\n: 剧本丙\n"
	disk := map[string]string{
		"/proj/b.ktr": origB,
		"/proj/c.ktr": origC,
	}
	csvText := "file,id,zh,en\n" +
		"b.ktr,root/1,剧本乙,Script B\n" +
		"c.ktr,root/1,剧本丙,Script C\n"

	plan, err := PrepareProjectTranslationImport(csvText, ProjectTranslationImportOptions{
		Resolve: func(rel string) (string, string, error) { return "/proj/" + rel, rel, nil },
		Load:    func(path, rel string) (*Editor, error) { return NewEditor(disk[path]), nil },
	})
	if err != nil {
		t.Fatal(err)
	}

	res, remaining, err := ApplyProjectTranslationImport(plan, ProjectTranslationApplyOptions{
		Read: func(path string) (string, error) { return disk[path], nil },
		Save: func(path, text string) error {
			if path == "/proj/c.ktr" {
				return errors.New("write error on c.ktr")
			}
			disk[path] = text
			return nil
		},
		Restore: func(path, text string) error {
			return errors.New("restore error on b.ktr")
		},
	})
	if err == nil {
		t.Fatal("expected error when second save fails")
	}
	if len(res.RecoveryNeeded) != 1 || res.RecoveryNeeded[0].File != "b.ktr" {
		t.Fatalf("expected b.ktr in RecoveryNeeded, got %+v", res.RecoveryNeeded)
	}
	if len(remaining) != 1 || remaining[0].Relative != "b.ktr" || remaining[0].OriginalText != origB {
		t.Fatalf("expected unresolved snapshot for b.ktr returned, got %+v", remaining)
	}

	// Safe retry once restore succeeds.
	restored, unrecovered, afterRetry := RollbackProjectTranslationFiles(remaining,
		func(path string) (string, error) { return disk[path], nil },
		func(path, text string) error { disk[path] = text; return nil },
	)
	if !slices.Equal(restored, []string{"b.ktr"}) || len(unrecovered) != 0 || len(afterRetry) != 0 {
		t.Fatalf("retry rollback failed: restored=%v unrecovered=%v afterRetry=%d", restored, unrecovered, len(afterRetry))
	}
	if disk["/proj/b.ktr"] != origB {
		t.Fatalf("b.ktr not restored after retry: got %q, want %q", disk["/proj/b.ktr"], origB)
	}
}

func TestProjectTranslationRollbackRefusesUnverifiedRestoreWithoutReader(t *testing.T) {
	origB := "@defaultLang: zh\n: 剧本乙\n"
	origC := "@defaultLang: zh\n: 剧本丙\n"
	newerB := "@defaultLang: zh\n: 剧本乙（外部已编辑）\n@en: Script B\n"
	csvText := "file,id,zh,en\n" +
		"b.ktr,root/1,剧本乙,Script B\n" +
		"c.ktr,root/1,剧本丙,Script C\n"

	prepare := func(t *testing.T, disk map[string]string) ProjectTranslationImportPlan {
		t.Helper()
		plan, err := PrepareProjectTranslationImport(csvText, ProjectTranslationImportOptions{
			Resolve: func(rel string) (string, string, error) { return "/proj/" + rel, rel, nil },
			Load:    func(path, rel string) (*Editor, error) { return NewEditor(disk[path]), nil },
		})
		if err != nil {
			t.Fatal(err)
		}
		return plan
	}

	t.Run("DirectCallWithoutReader", func(t *testing.T) {
		disk := map[string]string{
			"/proj/b.ktr": origB,
			"/proj/c.ktr": origC,
		}
		plan := prepare(t, disk)
		_, written, err := ApplyProjectTranslationImport(plan, ProjectTranslationApplyOptions{
			Read: func(path string) (string, error) { return disk[path], nil },
			Save: func(path, text string) error { disk[path] = text; return nil },
		})
		if err != nil || len(written) != 2 {
			t.Fatalf("apply failed: written=%d err=%v", len(written), err)
		}

		// Edit b.ktr externally, then attempt direct rollback with nil reader.
		disk["/proj/b.ktr"] = newerB
		restoreCalls := 0
		restored, unrecovered, remaining := RollbackProjectTranslationFiles(written, nil, func(path, text string) error {
			restoreCalls++
			disk[path] = text
			return nil
		})
		if restoreCalls != 0 {
			t.Fatalf("restore must not be called when reader is nil, got %d calls", restoreCalls)
		}
		if len(restored) != 0 {
			t.Fatalf("expected no restored files without reader, got %v", restored)
		}
		if disk["/proj/b.ktr"] != newerB {
			t.Fatalf("newer external edits in b.ktr were overwritten: got %q, want %q", disk["/proj/b.ktr"], newerB)
		}
		if len(unrecovered) != 2 || unrecovered[0].File != "c.ktr" || unrecovered[1].File != "b.ktr" || unrecovered[0].Reason == "" || unrecovered[1].Reason == "" {
			t.Fatalf("expected both files reported unresolved without reader, got %+v", unrecovered)
		}
		if len(remaining) != 2 || remaining[0].Relative != "b.ktr" || remaining[0].OriginalText != origB || remaining[1].Relative != "c.ktr" || remaining[1].OriginalText != origC {
			t.Fatalf("expected all original snapshots retained, got %+v", remaining)
		}
	})

	t.Run("AutomaticRollbackWithoutReader", func(t *testing.T) {
		disk := map[string]string{
			"/proj/b.ktr": origB,
			"/proj/c.ktr": origC,
		}
		plan := prepare(t, disk)
		restoreCalls := 0
		res, remaining, err := ApplyProjectTranslationImport(plan, ProjectTranslationApplyOptions{
			Read: nil,
			Save: func(path, text string) error {
				if path == "/proj/c.ktr" {
					// First save succeeded; external edit happened before second save fails.
					disk["/proj/b.ktr"] = newerB
					return errors.New("simulated second save failure")
				}
				disk[path] = text
				return nil
			},
			Restore: func(path, text string) error {
				restoreCalls++
				disk[path] = text
				return nil
			},
		})
		if err == nil {
			t.Fatal("expected error when second save fails")
		}
		if restoreCalls != 0 {
			t.Fatalf("automatic rollback must not call restore when Read is nil, got %d calls", restoreCalls)
		}
		if disk["/proj/b.ktr"] != newerB {
			t.Fatalf("automatic rollback without Read overwrote newer edits in b.ktr: got %q, want %q", disk["/proj/b.ktr"], newerB)
		}
		if disk["/proj/c.ktr"] != origC {
			t.Fatalf("c.ktr should remain untouched: got %q", disk["/proj/c.ktr"])
		}
		if len(res.RestoredFiles) != 0 {
			t.Fatalf("expected no RestoredFiles when Read is nil, got %v", res.RestoredFiles)
		}
		if !slices.Equal(res.ChangedFiles, []string{"b.ktr"}) || res.FilesUpdated != 1 {
			t.Fatalf("expected b.ktr still recorded in ChangedFiles, got %+v", res)
		}
		if len(res.RecoveryNeeded) != 1 || res.RecoveryNeeded[0].File != "b.ktr" || res.RecoveryNeeded[0].Reason == "" {
			t.Fatalf("expected unresolved recovery issue for b.ktr, got %+v", res.RecoveryNeeded)
		}
		if len(remaining) != 1 || remaining[0].Relative != "b.ktr" || remaining[0].OriginalText != origB {
			t.Fatalf("expected original snapshot of b.ktr retained, got %+v", remaining)
		}
	})
}
