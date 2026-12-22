package ktory

import (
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
			if err != nil || result != (TranslationImportResult{}) ||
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
	if err != nil || result != (TranslationImportResult{}) || editor.Text != source {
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
			if err != nil || result != (TranslationImportResult{Changed: 3}) {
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
			if err != nil || result != (TranslationImportResult{Changed: 2, Skipped: 1, OriginalChanged: 1}) ||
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
		"root/1,line,\"'''\n  protected\n  '''\",blocked\n" +
		"root/2,line,一,,'''blocked'''\n" +
		"root/3,line,同じ,ambiguous\n" +
		"root/99,line,missing,missing\n"
	result, err := editor.ImportTranslationTable(data)
	want := TranslationImportResult{Added: 1, Skipped: 5, OriginalChanged: 1, Missing: 1, Multiline: 2, Invalid: 1}
	if err != nil || result != want {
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
	if err != nil || result != (TranslationImportResult{Added: 1}) || editor.Cursor != before || editor.Mode != ScriptMode {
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
	if result, err := e.ImportTranslationTable(data); err != nil || result != (TranslationImportResult{}) || e.CanUndo() {
		t.Fatalf("unchanged import = %+v, %v", result, err)
	}
	rows[1][5] = "wrong name"
	rows[2][7] = "幽霊"
	rows[3][6] = "早安"
	rows[4][7] = "行く"
	rows[5][4], rows[5][7] = "wrong source", "ignored"
	rows[6][5] = "Morning"
	result, err := e.ImportTranslationTable(writeTranslationCSV(rows))
	if err != nil || result != (TranslationImportResult{Added: 3, Changed: 1, Skipped: 2, OriginalChanged: 2}) {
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
	if result, err := e.ImportTranslationTable(data); err != nil || result != (TranslationImportResult{}) || e.CanUndo() {
		t.Fatalf("unedited source-only CSV = %+v, %v", result, err)
	}
	result, err := e.ImportTranslationTable("id,source,zh_tw\nroot/1,Go,走\nroot/2,Next,接著")
	if err != nil || result != (TranslationImportResult{Added: 2}) {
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
	if err != nil || result != (TranslationImportResult{Added: 2}) || e.Script.Language != "en" || e.Script.HasDefaultLanguage {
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
