package main

import (
	"slices"
	"strings"
	"testing"
	"time"

	ktory "ktory-lab"
)

// Keep the acceptance scene independent of the author's working copy.
const loopPreviewScene = "#choice.loop\n  * [第一个选项]\n    : 第一个选项的内容\n  + [第二个选项]\n    : 第二个选项的内容\n说罢，二人很快出现在了【塔底】"

func checkedLoopReply(t *testing.T, client *coreClient, req coreRequest) coreReply {
	t.Helper()
	if !client.submit(req) {
		t.Fatal("Core did not accept the request")
	}
	reply := waitCoreReply(t, client)
	if !reply.OK || reply.StepLimitHit || reply.CurrentIndex < 0 || reply.CurrentIndex >= len(reply.Items) {
		t.Fatalf("preview failed at line %d: %+v", req.TargetLine, reply)
	}
	return reply
}

func TestCoreLoopPreviewAtCursorAndContinue(t *testing.T) {
	client := realCoreClient(t)
	editor := ktory.NewEditor(loopPreviewScene)
	moveCoreCursor(t, editor, 5, ktory.BodyField)
	req := coreRequestAt(editor)
	if !slices.Equal(req.ChoicePath, []int{4}) {
		t.Fatalf("branch path = %v", req.ChoicePath)
	}
	var pane previewPane
	apply := func(req coreRequest) coreReply {
		t.Helper()
		reply := checkedLoopReply(t, client, req)
		pane.follow(req)
		pane.apply(reply)
		return reply
	}
	reply := apply(req)
	if current := reply.Items[reply.CurrentIndex]; current.Text != "第二个选项的内容" || pane.pending != nil || !pane.canAdvance() {
		t.Fatalf("preview did not pause on the branch beat: %+v", reply)
	}
	req.ExtraSteps = 1
	apply(req)
	if pane.pending == nil || !pane.pending.item.Loop || pane.pending.item.LoopLimit != nil || pane.rows[pane.current] != pane.pending {
		t.Fatal("Continue did not open the unbounded choice")
	}

	req.ChoicePath = append(req.ChoicePath, 4)
	req.ExtraSteps++
	reply = apply(req)
	count := 0
	for _, item := range reply.Items {
		if item.Text == "第二个选项的内容" {
			count++
		}
	}
	if count != 2 || pane.pending != nil || reply.Items[reply.CurrentIndex].Text != "第二个选项的内容" {
		t.Fatalf("repeated choice should replay the beat and pause on it: %+v", reply)
	}
	req.ExtraSteps++
	apply(req)
	if pane.pending == nil || pane.rows[pane.current] != pane.pending {
		t.Fatal("Continue after the replayed beat did not return to the pending group")
	}

	moveCoreCursor(t, editor, 6, ktory.BodyField)
	reply = apply(coreRequestAt(editor))
	if pane.pending == nil || pane.pending.item.Options[0].CanSelect || !pane.pending.item.Options[1].CanSelect ||
		pane.rows[pane.current] != pane.pending {
		t.Fatalf("preview after the loop should wait with the one-shot option disabled: %+v", reply)
	}
}

func TestCoreLoopPreviewExitPrioritiesAndLimit(t *testing.T) {
	client := realCoreClient(t)
	for _, exit := range []string{"  + [离开] -> break\n", "  + [离开]\n    -> break\n"} {
		t.Run(strings.TrimSpace(exit), func(t *testing.T) {
			source := strings.Replace(loopPreviewScene, "说罢", exit+"说罢", 1)
			editor := ktory.NewEditor(source)
			moveCoreCursor(t, editor, len(editor.Script.Lines), ktory.BodyField)
			reply := checkedLoopReply(t, client, coreRequestAt(editor))
			if first := reply.Items[0]; !first.Options[2].Chosen || !strings.Contains(reply.Items[reply.CurrentIndex].Text, "塔底") {
				t.Fatalf("preview did not prefer the direct exit: %+v", reply)
			}
		})
	}

	for _, tag := range []string{".loop(2)", ".loop(count=2)"} {
		source := "#choice" + tag + "\n  + [再来]\n    : 又一回\n: 到达"
		reply := checkedLoopReply(t, client, coreRequest{Text: source, TargetLine: 4, ChoicePath: []int{}})
		if len(reply.Items) != 5 || reply.Items[reply.CurrentIndex].Text != "到达" {
			t.Fatalf("expected two iterations and the target: %+v", reply)
		}
		for _, i := range []int{0, 2} {
			item := reply.Items[i]
			if !item.Loop || item.LoopLimit == nil || *item.LoopLimit != 2 || !item.Options[0].Chosen {
				t.Fatalf("incorrect loop protocol at iteration %d: %+v", i, item)
			}
		}
	}
	source := "#choice.loop\n  + [留在这里]\n    : 又一回\n  + [去塔底] -> Tower\n=== Tower ===\n  : 到达"
	editor := ktory.NewEditor(source)
	moveCoreCursor(t, editor, 6, ktory.BodyField)
	reply := checkedLoopReply(t, client, coreRequestAt(editor))
	if reply.Items[reply.CurrentIndex].Text != "到达" {
		t.Fatalf("did not jump to the cursor section: %+v", reply)
	}
	// A pending loop before the named section has recorded no history for
	// that section, so Core can preview the section directly.
	editor = ktory.NewEditor(strings.Replace(source, "  + [去塔底] -> Tower\n", "", 1))
	moveCoreCursor(t, editor, 5, ktory.BodyField)
	reply = checkedLoopReply(t, client, coreRequestAt(editor))
	if len(reply.Items) != 1 || reply.Items[0].Text != "到达" {
		t.Fatalf("did not fall back to the cursor section: %+v", reply)
	}
}

func TestCoreOrdinaryChoiceRunsAgainOnSecondCall(t *testing.T) {
	const source = "=> Parlor\n=> Parlor\n: 完\n=== Parlor ===\n  #choice\n    * [默认] -> return\n    + [指定] -> return"
	client := realCoreClient(t)
	reply := checkedLoopReply(t, client, coreRequest{Text: source, TargetLine: 3, ChoicePath: []int{7}})
	var chosen []int
	for _, item := range reply.Items {
		if item.Loop || item.LoopLimit != nil {
			t.Fatal("ordinary choice emitted loop metadata")
		}
		for _, option := range item.Options {
			if option.Chosen {
				chosen = append(chosen, option.LineNumber)
			}
		}
	}
	if !slices.Equal(chosen, []int{7, 7}) || reply.Items[reply.CurrentIndex].Text != "完" {
		t.Fatalf("ordinary choice did not reuse the explicit option: %+v", reply)
	}
}

func TestCoreParsesAuthorCreatedLoopAndExit(t *testing.T) {
	client := realCoreClient(t)
	e := ktory.NewEditor("")
	e.BeginFlow(ktory.FlowLoopChoice)
	e.ToggleRepeatOption()
	e.Type("再来", time.Time{})
	e.Handle(ktory.KeyInput{Key: ktory.Enter})
	e.BeginFlow(ktory.FlowBreak)
	e.Handle(ktory.KeyInput{Key: ktory.Tab, Shift: true})
	e.Handle(ktory.KeyInput{Key: ktory.Enter})
	e.Type("到达", time.Time{})
	reply := checkedLoopReply(t, client, coreRequestAt(e))
	if !reply.Items[0].Loop || reply.Items[reply.CurrentIndex].Text != "到达" {
		t.Fatalf("Core did not execute the generated loop and break in %q: %+v", e.Text, reply)
	}
}
