package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	ktory "ktory-lab"
)

const misplacedParagraphLanguage = "@defaultLang: zh\n=== Lyrics ===\n  : 歌词\n  @primaryLang: en"

func TestCoreRequestUsesSampleChoicePathAndSection(t *testing.T) {
	editor := sampleCoreEditor(t)
	moveCoreCursor(t, editor, 51, ktory.BodyField)
	req := coreRequestAt(editor)
	if req.TargetLine != 51 || req.EntryBlock != nil || !slices.Equal(req.ChoicePath, []int{48}) {
		t.Fatalf("说不用了 branch: %+v", req)
	}

	moveCoreCursor(t, editor, 48, ktory.OptionField)
	req = coreRequestAt(editor)
	if req.TargetLine != 48 || !slices.Equal(req.ChoicePath, []int{48}) {
		t.Fatalf("option text: %+v", req)
	}
	moveCoreCursor(t, editor, 59, ktory.BodyField)
	req = coreRequestAt(editor)
	if req.TargetLine != 59 || req.EntryBlock == nil || *req.EntryBlock != "Watch" || len(req.ChoicePath) != 0 {
		t.Fatalf("Watch: %+v", req)
	}

	editor.SetMode(ktory.Performance)
	moveCoreCursor(t, editor, 52, ktory.RawField)
	req = coreRequestAt(editor)
	if req.TargetLine != 51 || req.EntryBlock != nil || !slices.Equal(req.ChoicePath, []int{48}) {
		t.Fatalf("branch translation: %+v", req)
	}
	moveCoreCursor(t, editor, 50, ktory.RawField)
	req = coreRequestAt(editor)
	if req.TargetLine != 48 || !slices.Equal(req.ChoicePath, []int{48}) {
		t.Fatalf("option translation: %+v", req)
	}
	moveCoreCursor(t, editor, 4, ktory.RawField)
	if req := coreRequestAt(editor); req.TargetLine != 3 {
		t.Fatalf("speaker attachment: %+v", req)
	}
}

func TestCoreRequestExcludesDraftAndUsesRootAfterExitingSection(t *testing.T) {
	editor := sampleCoreEditor(t)
	moveCoreCursor(t, editor, 65, ktory.StopField)
	source := editor.Text
	editor.Handle(ktory.KeyInput{Key: ktory.Enter})
	req := coreRequestAt(editor)
	if req.Text != source || req.TargetLine != 62 || req.EntryBlock == nil || *req.EntryBlock != "Watch" {
		t.Fatalf("section draft: %+v", req)
	}
	editor.Handle(ktory.KeyInput{Key: ktory.Enter})
	req = coreRequestAt(editor)
	if req.Text != source || req.TargetLine != 62 || req.EntryBlock != nil {
		t.Fatalf("root draft: %+v", req)
	}
	editor.Handle(ktory.KeyInput{Key: ktory.Tab})
	editor.Type("根层级", time.Now())
	req = coreRequestAt(editor)
	if req.EntryBlock != nil || req.TargetLine != 66 || !strings.Contains(req.Text, "\n: 根层级") {
		t.Fatalf("persisted root beat: %+v", req)
	}
}

func TestCoreRequestUsesNestedChoicesInSourceOrder(t *testing.T) {
	editor := ktory.NewEditor("#choice\n  * [@zh: \"外层\"]\n    #choice\n      * [@zh: \"内层\"]\n        : 台词\n: 根")
	moveCoreCursor(t, editor, 5, ktory.BodyField)
	req := coreRequestAt(editor)
	if req.TargetLine != 5 || !slices.Equal(req.ChoicePath, []int{2, 4}) {
		t.Fatalf("nested branch: %+v", req)
	}
	editor.Handle(ktory.KeyInput{Key: ktory.End})
	editor.Handle(ktory.KeyInput{Key: ktory.Enter})
	req = coreRequestAt(editor)
	if req.TargetLine != 5 || !slices.Equal(req.ChoicePath, []int{2, 4}) {
		t.Fatalf("nested branch draft: %+v", req)
	}
	editor.Handle(ktory.KeyInput{Key: ktory.Enter})
	req = coreRequestAt(editor)
	if req.TargetLine != 5 || !slices.Equal(req.ChoicePath, []int{2}) {
		t.Fatalf("outer branch draft: %+v", req)
	}
}

func TestShorthandNarrationMatchesCore(t *testing.T) {
	client := realCoreClient(t)
	const source = "@defaultLang = zh\n// 注释\n#.wait(1)\n你好 .wait(seconds=1)\n  @ja: こんにちは\n" +
		"  .wait(seconds=1)\n他说：你好\n#choice\n  * [继续]\n    [@ja: \"続く\"]\n    脚步声近了。\n" +
		"-> X\n=== X ===\n  : 到了。\n  远处亮了。"
	editor := ktory.NewEditor(source)
	moveCoreCursor(t, editor, 15, ktory.BodyField)
	req := coreRequestAt(editor)
	if req.TargetLine != 15 || req.EntryBlock == nil || *req.EntryBlock != "X" {
		t.Fatalf("shorthand section request: %+v", req)
	}
	// With no entry filter the history covers the whole path, including the
	// option branch and the jump to X.
	req.EntryBlock, req.TargetLine = nil, len(editor.Script.Lines)+1
	req.ChoicePath = []int{9}
	req.SecondaryLocale = new("ja")
	client.submit(req)
	reply := waitCoreReply(t, client)
	if !reply.OK || !reply.Ended {
		t.Fatalf("Core did not read the full script: %+v", reply)
	}
	items := make(map[int]coreItem)
	for _, item := range reply.Items {
		if item.Kind == "line" {
			items[item.LineNumber] = item
		}
	}
	for i, line := range editor.Script.Lines {
		item, found := items[i+1]
		if line.IsBeat() != found || found && (line.Kind == ktory.Narration) != (item.SpeakerID == nil) {
			t.Errorf("line %d kind %v disagrees with Core: %+v", i+1, line.Kind, item)
			continue
		}
		if found && item.Text != source[line.BodyStart:line.BodyEnd] {
			t.Errorf("line %d body differs from Core: %q", i+1, item.Text)
		}
	}
	if got := items[4].SecondaryText; got == nil || *got != "こんにちは" {
		t.Fatalf("shorthand translation from Core = %v", got)
	}
}

func TestCoreReadsSavedShorthandInSection(t *testing.T) {
	client := realCoreClient(t)
	for _, existing := range []string{"", "\n\t\t另一盏灯亮了。"} {
		doc := ktory.NewDocument()
		editor := ktory.NewEditor("-> LowerLadder\n=== LowerLadder ===" + existing)
		doc.Editor = editor
		editor.SetMode(ktory.Performance)
		moveCoreCursor(t, editor, 2, ktory.RawField)
		editor.Handle(ktory.KeyInput{Key: ktory.End})
		editor.Handle(ktory.KeyInput{Key: ktory.Enter})
		editor.Handle(ktory.KeyInput{Key: ktory.Tab})
		editor.Type("脚步声近了。", time.Time{})
		path := filepath.Join(t.TempDir(), "section.ktr")
		if err := doc.SaveAs(path); err != nil {
			t.Fatal(err)
		}
		saved, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		req := coreRequest{Text: string(saved), EntryBlock: new("LowerLadder"), TargetLine: 3, ChoicePath: []int{}}
		client.submit(req)
		reply := waitCoreReply(t, client)
		if !reply.OK || reply.CurrentIndex < 0 || reply.CurrentIndex >= len(reply.Items) {
			t.Fatalf("Core did not reach the saved section beat: %+v", reply)
		}
		item := reply.Items[reply.CurrentIndex]
		if item.LineNumber != 3 || item.Text != "脚步声近了。" || item.SpeakerID != nil {
			t.Fatalf("Core returned the wrong section beat: %+v", item)
		}
	}
}

func TestCoreReadsBeatsInSectionCreatedInWriting(t *testing.T) {
	client := realCoreClient(t)
	doc := ktory.NewDocument()
	editor := ktory.NewEditor("-> LowerLadder\n: 前一拍")
	doc.Editor = editor
	moveCoreCursor(t, editor, 2, ktory.BodyField)
	editor.Handle(ktory.KeyInput{Key: ktory.End})
	editor.Handle(ktory.KeyInput{Key: ktory.Enter})
	editor.Type("===", time.Time{})
	editor.Type("LowerLadder", time.Time{})
	editor.Handle(ktory.KeyInput{Key: ktory.Enter})
	want := []string{"第一句。", "第二句。"}
	for i, text := range want {
		if i > 0 {
			editor.Handle(ktory.KeyInput{Key: ktory.Enter})
		}
		editor.Handle(ktory.KeyInput{Key: ktory.Tab})
		editor.Type(text, time.Time{})
	}
	path := filepath.Join(t.TempDir(), "section.ktr")
	if err := doc.SaveAs(path); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	client.submit(coreRequest{
		Text: string(raw), TargetLine: 6, EntryBlock: new("LowerLadder"), ChoicePath: []int{},
	})
	reply := waitCoreReply(t, client)
	var narration []string
	for _, item := range reply.Items {
		if item.Kind == "line" && item.SpeakerID == nil {
			narration = append(narration, item.Text)
		}
	}
	if !reply.OK || !slices.Equal(narration, want) {
		t.Fatalf("Core read the wrong beats in LowerLadder: %+v", reply)
	}
}

func TestCoreReadsChoicesCreatedInWriting(t *testing.T) {
	editor := ktory.NewEditor("")
	enter := func() { editor.Handle(ktory.KeyInput{Key: ktory.Enter}) }
	typeText := func(text string) { editor.Type(text, time.Time{}) }
	options := []string{"请他上来", "说不用了"}
	branches := []string{"他走上甲板。", "他离开了。"}
	requests := make([]coreRequest, len(options))

	typeText("/")
	enter() // Accept 新建选项组.
	for i, option := range options {
		if i > 0 {
			enter()
			typeText("*")
		}
		typeText(option)
		enter() // Commit the option and start a draft in its branch.
		enter() // Use the empty draft for narration.
		typeText(branches[i])
		requests[i] = coreRequestAt(editor)
	}
	enter()
	enter()
	if block, ok := editor.CursorBlock(); !ok || !block.Draft || len(editor.ChoicePath(block)) != 0 {
		t.Fatalf("expected a draft outside the choice group, got %+v", block)
	}
	const source = "#choice\n  * [请他上来]\n    : 他走上甲板。\n  * [说不用了]\n    : 他离开了。"
	if editor.Text != source {
		t.Fatalf("source = %q; want %q", editor.Text, source)
	}
	for i := range requests {
		requests[i].Text = editor.Text
		if requests[i].TargetLine != 3+2*i || !slices.Equal(requests[i].ChoicePath, []int{2 + 2*i}) {
			t.Fatalf("wrong branch target for %q: %+v", options[i], requests[i])
		}
	}

	t.Run("Core", func(t *testing.T) {
		client := realCoreClient(t)
		for i, request := range requests {
			client.submit(request)
			reply := waitCoreReply(t, client)
			if !reply.OK || len(reply.Items) == 0 || reply.CurrentIndex < 0 || reply.CurrentIndex >= len(reply.Items) {
				t.Fatalf("Core did not reach branch %q: %+v", options[i], reply)
			}
			choice := reply.Items[0]
			if choice.Kind != "choice" || choice.Pending || len(choice.Options) != len(options) {
				t.Fatalf("Core did not read both options: %+v", choice)
			}
			for j, option := range choice.Options {
				if option.Text != options[j] || option.Chosen != (i == j) {
					t.Fatalf("Core read wrong text or selection for option %d: %+v", j, option)
				}
			}
			beat := reply.Items[reply.CurrentIndex]
			if beat.Text != branches[i] || beat.LineNumber != request.TargetLine {
				t.Fatalf("Core read the wrong branch beat: %+v", beat)
			}
		}
	})
}

func TestCorePreviewAtReturn(t *testing.T) {
	const source = "=> Watch\n: 回来了。\n=== Watch ===\n  : 是它\n  -> return"
	editor := ktory.NewEditor(source)
	moveCoreCursor(t, editor, 5, ktory.StopField)
	request := coreRequestAt(editor)
	if request.TargetLine != 5 || request.EntryBlock == nil || *request.EntryBlock != "Watch" {
		t.Fatalf("preview did not pass the return line and its section through to Core: %+v", request)
	}
	t.Run("Core", func(t *testing.T) {
		client := realCoreClient(t)
		client.submit(request)
		reply := waitCoreReply(t, client)
		if !reply.OK || reply.CurrentIndex < 0 || reply.CurrentIndex >= len(reply.Items) {
			t.Fatalf("Core did not preview the beat before return: %+v", reply)
		}
		beat := reply.Items[reply.CurrentIndex]
		if beat.Text != "是它" || beat.LineNumber != 4 {
			t.Fatalf("Core preview moved past the beat before return: %+v", beat)
		}
	})
}

func TestCoreParagraphLanguagesInSamples(t *testing.T) {
	client := realCoreClient(t)
	source, err := os.ReadFile(filepath.Join("..", "..", "testdata", "scarborough.ktr"))
	if err != nil {
		t.Fatal(err)
	}
	editor := ktory.NewEditor(string(source))
	moveCoreCursor(t, editor, 95, ktory.BodyField)
	req := coreRequestAt(editor)
	if req.EntryBlock == nil || *req.EntryBlock != "ScarboroughLyrics" || req.TargetLine != 95 {
		t.Fatalf("incorrect lyrics request: %+v", req)
	}
	for _, step := range []struct {
		locale    string
		secondary *string
	}{
		{"zh", new("你要去斯卡伯勒集市吗？")},
		{"en", nil},
	} {
		req.Locale = new(step.locale)
		client.submit(req)
		reply := waitCoreReply(t, client)
		if !reply.OK || reply.CurrentIndex < 0 || reply.CurrentIndex >= len(reply.Items) {
			t.Fatalf("Core did not reach the English lyrics with %q selected: %+v", step.locale, reply)
		}
		item := reply.Items[reply.CurrentIndex]
		if item.LineNumber != 95 || item.Text != "Are you going to Scarborough Fair?" ||
			item.ActualLocale != "en" || item.RequestedLocale != "en" || !sameOptionalString(item.SecondaryText, step.secondary) {
			t.Fatalf("wrong lyrics with %q selected: %+v", step.locale, item)
		}
	}

	editor = sampleCoreEditor(t)
	moveCoreCursor(t, editor, 24, ktory.BodyField)
	req = coreRequestAt(editor)
	req.Locale = new("en")
	client.submit(req)
	reply := waitCoreReply(t, client)
	if !reply.OK || reply.CurrentIndex < 0 || reply.CurrentIndex >= len(reply.Items) {
		t.Fatalf("Core did not reach the untranslated line in lab.ktr: %+v", reply)
	}
	item := reply.Items[reply.CurrentIndex]
	if item.LineNumber != 24 || item.Text != "你怎么知道？海上什么都看不见。" || item.ActualLocale != "zh" || item.RequestedLocale != "en" {
		t.Fatalf("unexpected lab.ktr fallback: %+v", item)
	}
}

func TestCoreReportsMisplacedParagraphLanguage(t *testing.T) {
	client := realCoreClient(t)
	client.submit(coreRequest{
		Text: misplacedParagraphLanguage, EntryBlock: new("Lyrics"), TargetLine: 3, ChoicePath: []int{},
	})
	reply := waitCoreReply(t, client)
	if reply.OK || reply.Error == nil || reply.Error.Line != 4 || reply.Error.Column <= 0 {
		t.Fatalf("Core did not return the misplaced declaration's source position: %+v", reply)
	}
}

func realCoreClient(t *testing.T) *coreClient {
	t.Helper()
	path := os.Getenv("KTORY_CORE_HOST")
	if path == "" {
		path = findCoreHost(filepath.Join("..", "..", "dist", "ktory-lab"))
	}
	if path == "" {
		t.Skip("set KTORY_CORE_HOST to the Core preview executable")
	}
	client := startCoreClient(coreProcess(path), nil)
	t.Cleanup(client.close)
	return client
}

func sampleCoreEditor(t *testing.T) *ktory.Editor {
	t.Helper()
	source, err := os.ReadFile(filepath.Join("..", "..", "testdata", "lab.ktr"))
	if err != nil {
		t.Fatal(err)
	}
	return ktory.NewEditor(string(source))
}

func moveCoreCursor(t *testing.T, editor *ktory.Editor, line int, field ktory.Field) {
	t.Helper()
	for _, block := range editor.Blocks {
		if block.LineIndex+1 == line {
			if _, ok := block.Cell(field); ok {
				editor.SetCursor(ktory.Position{Block: block.ID, Field: field}, false)
				return
			}
		}
	}
	t.Fatalf("no cursor stop at line %d field %d", line, field)
}

// A blank line between two beats of a section is a cursor stop in the
// performance view; it previews that section instead of the whole story.
func TestCoreRequestOnBlankLineInsideSectionUsesThatSection(t *testing.T) {
	const scene = "#choice\n  * [去看台]\n    => Watch\n: 回来之后\n\n=== Watch ===\n  : 看台\n\n  yue: 船\n\n  shiro: 是它\n\n  #.stopBgm(fade=3).next\n  -> return\n"
	editor := ktory.NewEditor(scene)
	editor.SetMode(ktory.Performance)
	moved := false
	for _, block := range editor.Blocks {
		if block.LineIndex+1 == 10 && len(block.Fields) > 0 {
			editor.SetCursor(ktory.Position{Block: block.ID, Field: block.Fields[0].Field}, false)
			moved = true
			break
		}
	}
	if !moved {
		t.Fatal("no cursor stop on the blank line")
	}
	req := coreRequestAt(editor)
	if req.EntryBlock == nil || *req.EntryBlock != "Watch" {
		t.Fatalf("entry block = %v, want Watch", req.EntryBlock)
	}
	client := realCoreClient(t)
	if !client.submit(req) {
		t.Fatal("Core did not accept the request")
	}
	reply := waitCoreReply(t, client)
	if !reply.OK || reply.Ended || reply.CurrentIndex < 0 {
		t.Fatalf("blank line preview ran past the section: %+v", reply)
	}
}

func TestDirectiveStepProtocol(t *testing.T) {
	req := coreRequest{TargetLine: 1, ExtraSteps: 1}
	stage := req
	stage.StepDirectives = true
	if sameCoreRequest(req, stage) || !sameCoreRequest(stage, stage) {
		t.Fatal("request comparison ignored stepDirectives")
	}
	for _, r := range []coreRequest{req, stage} {
		data, err := json.Marshal(r)
		var fields map[string]any
		if err != nil || json.Unmarshal(data, &fields) != nil || fields["stepDirectives"] != r.StepDirectives {
			t.Fatalf("request JSON = %s (%v)", data, err)
		}
	}
	for _, wire := range []string{`{"stopLine":2}`, `{"stopLine":null}`, `{}`} {
		var reply coreReply
		if err := json.Unmarshal([]byte(wire), &reply); err != nil {
			t.Fatal(err)
		}
		if strings.Contains(wire, ":2") {
			if reply.StopLine == nil || *reply.StopLine != 2 {
				t.Fatal(reply.StopLine)
			}
		} else if reply.StopLine != nil {
			t.Fatal(reply.StopLine)
		}
	}
}
