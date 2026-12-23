package main

import (
	"context"
	"encoding/json"
	"errors"
	"image"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/audio"
	"github.com/egoist/mygo/ui"
	ktory "ktorium"
	"ktorium/internal/recovery"
)

const recoveryTestSource = ": 原稿\r\n  @en: First line\r\n"

func TestCrashRecoveryRestoresLastKeystroke(t *testing.T) {
	for _, mode := range []string{
		"editor input", "file dialog", "update check", "preview core client",
		"stage asset decode", "stage audio decode", "stage audio stream read", "stage audio stream seek",
	} {
		t.Run(mode, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, "script.ktr")
			if err := os.WriteFile(path, []byte(recoveryTestSource), 0o600); err != nil {
				t.Fatal(err)
			}
			ctx, cancel := context.WithTimeout(t.Context(), 20*time.Second)
			defer cancel()
			cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestRecoveryCrashFixture$")
			cmd.Env = append(os.Environ(), "KTORIUM_TEST_RECOVERY_ROOT="+root, "KTORIUM_TEST_RECOVERY_MODE="+mode)
			if out, err := cmd.CombinedOutput(); err == nil {
				t.Fatal("panic did not terminate the subprocess")
			} else if exit, ok := errors.AsType[*exec.ExitError](err); !ok || exit.ExitCode() != 1 {
				t.Fatalf("subprocess exit: %v\n%s", err, out)
			}

			r := &draftRecovery{store: recovery.Store{Dir: filepath.Join(root, "recovery")}}
			logs, err := filepath.Glob(filepath.Join(r.store.Dir, "crashes", "*.log"))
			if err != nil || len(logs) != 1 {
				t.Fatalf("crash logs = %v, err = %v", logs, err)
			}
			stack, err := os.ReadFile(logs[0])
			if err != nil || !strings.Contains(string(stack), mode+":") || !strings.Contains(string(stack), "goroutine ") {
				t.Fatalf("crash log = %q, err = %v", stack, err)
			}
			const want = ": 原稿海風\r\n  @en: First line\r\n"
			a := newLab(ktory.NewDocument())
			a.recovery = r
			a.promptRecovery()
			if a.files.confirm == nil || a.files.confirm.Primary != messages().RecoveryRestore() {
				t.Fatal("startup did not offer to recover the crashed session")
			}
			tt := ui.NewTesterWith(a.view, 840, 640, ui.TesterOptions{Now: time.Unix(1, 0)})
			tt.Key(0, ui.KeyEnter)
			if a.files.confirm != nil || a.doc.Editor.Text != want || !a.doc.Dirty() || a.doc.Path != path {
				t.Fatalf("recovered path %q, source %q, dirty %v", a.doc.Path, a.doc.Editor.Text, a.doc.Dirty())
			}
			if disk, err := os.ReadFile(path); err != nil || string(disk) != recoveryTestSource {
				t.Fatalf("recovery changed script on disk: %q, err = %v", disk, err)
			}
			a.finishRecovery(true)
			pending := r.store.ClaimAbandoned()
			if pending == nil || pending.Text != want {
				t.Fatal("recovered text was not checkpointed before consuming the previous draft")
			}
			if err := pending.Release(true); err != nil {
				t.Fatal(err)
			}
		})
	}
}

func TestRecoveryCrashFixture(t *testing.T) {
	root := os.Getenv("KTORIUM_TEST_RECOVERY_ROOT")
	if root == "" {
		t.Skip("crash test subprocess")
	}
	doc, err := ktory.OpenDocument(filepath.Join(root, "script.ktr"))
	if err != nil {
		t.Fatal(err)
	}
	a := newLab(doc)
	a.recovery = &draftRecovery{store: recovery.Store{Dir: filepath.Join(root, "recovery")}}
	a.recovery.watch(doc)
	doc.Editor.SetCursor(positionAt(t, a, 0, ktory.BodyField, -1), false)
	a.client.ReplaceText(nil, "海")
	if err := a.recovery.store.Checkpoint(); err != nil {
		t.Fatal(err)
	}
	mode := os.Getenv("KTORIUM_TEST_RECOVERY_MODE")
	if mode == "editor input" {
		injectEditorPanic(a)
	}
	a.client.ReplaceText(nil, "風")
	switch mode {
	case "file dialog":
		a.window = &mygo.Window{}
		a.files.dialogs = recoveryPanicDialog{}
		a.pickFile("Choose script", "", nil, func(string, error) {})
	case "update check":
		releaseVersion = "0.1.0"
		client := &http.Client{Transport: recoveryPanicHTTP{}}
		a.startUpdateCheck(false, time.Now(), client, func(fn func()) { fn() })
	case "preview core client":
		client := startCoreClient(func(context.Context) (coreTransport, error) {
			panic("injected preview core failure")
		}, nil, a.recovery)
		client.submit(coreRequest{Text: a.doc.Editor.Text})
	case "stage asset decode", "stage audio decode", "stage audio stream read", "stage audio stream seek":
		const magic = "KTORIUM_PANIC"
		media := filepath.Join(root, "media")
		if err := os.WriteFile(media, []byte(magic), 0o600); err != nil {
			t.Fatal(err)
		}
		file := existingStageFile(media)
		a.stageMode, a.splitShown = true, true
		a.syncStageVisibility()
		stage := a.preview.stage
		if mode == "stage asset decode" {
			image.RegisterFormat("panic-fixture", magic, func(io.Reader) (image.Image, error) {
				panic("image decoder panic")
			}, nil)
			stage.assets.get(stageAssetKey{file: file, kind: "background", width: 64, height: 64})
		} else {
			audio.RegisterFormat("panic-fixture", magic, func(io.ReadSeeker) (audio.Decoder, error) {
				if mode == "stage audio decode" {
					panic("audio decoder open panic")
				}
				return recoveryPanicAudio{panicRead: mode == "stage audio stream read"}, nil
			})
			stage.resetPlayback()
			stage.audio.sync(time.Now(), stageMusic{Track: "media"}, stageMusic{}, file, stageFile{}, true, true, 1)
			if mode == "stage audio stream seek" {
				stream := <-stage.audio.open.ready
				if stream.err != nil {
					t.Fatal(stream.err)
				}
				stream.player.Seek(time.Second)
			}
		}
	default:
		t.Fatalf("unknown crash fixture mode %q", mode)
	}
	<-t.Context().Done()
}

func injectEditorPanic(a *lab) {
	before := a.doc.Editor.TextPatch()
	a.doc.Editor.SetTextPatchObserver(func(patch ktory.TextPatch) {
		text := ""
		if !patch.HasPatch {
			text = patch.Base
		}
		a.recovery.store.Record(recovery.Draft{
			Path:  a.doc.Path,
			Text:  text,
			Base:  a.doc.SavedTextDigest(),
			Dirty: a.doc.Dirty(),
			Patch: patch,
		})
		if patch != before && patch.HasPatch {
			panic("injected immediately after a committed edit")
		}
	})
	a.client.ReplaceText(nil, "風")
}

type recoveryPanicDialog struct{}

func (recoveryPanicDialog) Save(mygo.SaveDialogOptions) (string, error)   { panic("dialog panic") }
func (recoveryPanicDialog) Open(mygo.OpenDialogOptions) ([]string, error) { panic("dialog panic") }

type recoveryPanicHTTP struct{}

func (recoveryPanicHTTP) RoundTrip(*http.Request) (*http.Response, error) { panic("HTTP panic") }

type recoveryPanicAudio struct{ panicRead bool }

func (recoveryPanicAudio) Channels() int           { return 2 }
func (recoveryPanicAudio) SampleRate() int         { return 48000 }
func (recoveryPanicAudio) Len() int64              { return 96000 }
func (recoveryPanicAudio) SetPosition(int64) error { panic("audio decoder seek panic") }
func (d recoveryPanicAudio) Read([]float32) (int, error) {
	if d.panicRead {
		panic("audio decoder read panic")
	}
	return 0, io.EOF
}

func TestRecoveryCheckpointLifecycle(t *testing.T) {
	a, tt := openTestLab(t, ": 海", 840)
	r := &draftRecovery{store: recovery.Store{Dir: t.TempDir()}}
	a.recovery = r
	r.watch(a.doc)
	checkpoint := func() {
		t.Helper()
		if err := r.store.Checkpoint(); err != nil {
			t.Fatal(err)
		}
	}
	place(t, a, tt, 0, ktory.BodyField, -1)
	tt.Type("風")
	matches, err := filepath.Glob(filepath.Join(r.store.Dir, "session-*", "draft.json"))
	if err != nil || len(matches) != 0 {
		t.Fatalf("draft was persisted before the worker checkpoint: %v, %v", matches, err)
	}
	checkpoint()
	matches, err = filepath.Glob(filepath.Join(r.store.Dir, "session-*", "draft.json"))
	if err != nil || len(matches) != 1 {
		t.Fatalf("expected a checkpoint: %v, %v", matches, err)
	}
	path := matches[0]
	raw, err := os.ReadFile(path)
	var draft recovery.Draft
	if err != nil || json.Unmarshal(raw, &draft) != nil || draft.Text != ": 海風" || !draft.Dirty {
		t.Fatalf("draft = %q, err = %v", raw, err)
	}
	other := &recovery.Store{Dir: r.store.Dir}
	if got := other.ClaimAbandoned(); got != nil {
		got.Release(false)
		t.Fatal("another instance offered a live session's draft")
	}
	a.saveFile()
	requireRecoveryDraftRemoved(t, path)
	tt.Advance(time.Second)
	tt.Type("聲")
	checkpoint()
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	if !a.doc.Editor.Undo() || a.doc.Dirty() {
		t.Fatal("expected undo to reach the saved version")
	}
	a.saveFile()
	requireRecoveryDraftRemoved(t, path)
	tt.Type("音")
	checkpoint()
	if _, err := os.Stat(path); err != nil {
		t.Fatal(err)
	}
	if a.requestFileClose() || a.files.confirm == nil {
		t.Fatal("close failed to ask about the unsaved draft")
	}
	a.answerFileConfirmation(fileDiscard)
	requireRecoveryDraftRemoved(t, path)
	if got := other.ClaimAbandoned(); got != nil {
		got.Release(false)
		t.Fatal("recovery remained after a normal close")
	}
}

func TestAbandonedDraftDiscardAndChangedOriginal(t *testing.T) {
	a, tt := openTestLab(t, ": 原稿", 840)
	r := &draftRecovery{store: recovery.Store{Dir: t.TempDir()}}
	r.watch(a.doc)
	path := a.doc.Path
	tt.Type("新")
	draft, observed := r.store.Latest()
	if !observed {
		t.Fatal("no observed draft")
	}
	r.store.Finish(true)
	if err := os.WriteFile(path, []byte(": 从别的程序编辑"), 0o600); err != nil {
		t.Fatal(err)
	}
	doc := draft.Restore()
	if doc.Path != "" || !doc.Dirty() || doc.Editor.Text != draft.Text {
		t.Fatalf("recovery over changed original returned path %q and text %q", doc.Path, doc.Editor.Text)
	}
	draft.Text = ""
	doc = draft.Restore()
	if doc.Path != "" || !doc.Dirty() || doc.Editor.Text != "" {
		t.Fatal("a recovered deletion must remain unsaved even if the original changed")
	}
	a.recovery = r
	a.promptRecovery()
	if a.files.confirm == nil {
		t.Fatal("no recovery prompt")
	}
	a.answerFileConfirmation(fileCancel)
	if a.files.confirm == nil {
		t.Fatal("escape discarded the recovery without an explicit choice")
	}
	a.answerFileConfirmation(fileDiscard)
	if a.files.confirm != nil || r.store.ClaimAbandoned() != nil {
		t.Fatal("discard did not remove the abandoned draft")
	}
}

func requireRecoveryDraftRemoved(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected the recovery draft to be removed, got %v", err)
	}
}
