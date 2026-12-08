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
)

const recoveryTestSource = ": 原稿\r\n  @en: First line\r\n"

func TestCrashRecoveryRestoresLastKeystroke(t *testing.T) {
	for _, mode := range []string{
		"editor input", "file dialog", "update check", "preview WASM transport",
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

			r := &draftRecovery{dir: filepath.Join(root, "recovery")}
			logs, err := filepath.Glob(filepath.Join(r.dir, "crashes", "*.log"))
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
			pending := r.abandonedDraft()
			if pending == nil || pending.Text != want {
				t.Fatal("recovered text was not checkpointed before consuming the previous draft")
			}
			if err := pending.release(true); err != nil {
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
	a.recovery = &draftRecovery{dir: filepath.Join(root, "recovery")}
	a.recovery.watch(doc)
	doc.Editor.SetCursor(positionAt(t, a, 0, ktory.BodyField, -1), false)
	a.client.ReplaceText(nil, "海")
	if err := a.recovery.checkpoint(); err != nil {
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
	case "preview WASM transport":
		transport, err := a.recovery.openCoreWASM(t.Context())
		if err != nil {
			t.Fatal(err)
		}
		wasm := transport.(*wasmCoreTransport)
		// The request send synchronizes the nil injection with the worker.
		wasm.alloc = nil
		if err := wasm.send(coreRequest{Text: a.doc.Editor.Text}); err != nil {
			t.Fatal(err)
		}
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
			stage.audio.sync(time.Now(), stageMusic{Track: "media"}, file, true, true, 1)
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
	before := a.doc.Editor.Text
	a.doc.Editor.SetTextObserver(func(text string) {
		if text != before {
			a.recovery.capture(a.doc)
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
	r := &draftRecovery{dir: t.TempDir()}
	a.recovery = r
	r.watch(a.doc)
	ticks := make(chan time.Time)
	stop, done := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(done)
		r.run(stop, ticks)
	}()
	t.Cleanup(func() {
		close(stop)
		<-done
	})
	checkpoint := func() {
		// The second tick cannot be received before the first flush returns.
		ticks <- time.Time{}
		ticks <- time.Time{}
	}
	place(t, a, tt, 0, ktory.BodyField, -1)
	tt.Type("風")
	if r.session != "" {
		t.Fatal("draft was checkpointed before the timer fired")
	}
	checkpoint()
	path := filepath.Join(r.session, recoveryDraftName)
	raw, err := os.ReadFile(path)
	var draft recoveryDraft
	if err != nil || json.Unmarshal(raw, &draft) != nil || draft.Text != ": 海風" || !draft.Dirty {
		t.Fatalf("draft = %q, err = %v", raw, err)
	}
	other := &draftRecovery{dir: r.dir}
	if got := other.abandonedDraft(); got != nil {
		got.release(false)
		t.Fatal("another instance offered a live session's draft")
	}
	a.saveFile()
	requireRecoveryDraftRemoved(t, path)
	tt.Advance(time.Second)
	tt.Type("聲")
	checkpoint()
	path = filepath.Join(r.session, recoveryDraftName)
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
	if got := other.abandonedDraft(); got != nil {
		got.release(false)
		t.Fatal("recovery remained after a normal close")
	}
}

func TestAbandonedDraftDiscardAndChangedOriginal(t *testing.T) {
	a, tt := openTestLab(t, ": 原稿", 840)
	r := &draftRecovery{dir: t.TempDir()}
	r.watch(a.doc)
	path := a.doc.Path
	tt.Type("新")
	draft := *r.latest.Load()
	r.finish(true)
	if err := os.WriteFile(path, []byte(": 从别的程序编辑"), 0o600); err != nil {
		t.Fatal(err)
	}
	doc := restoredDocument(draft)
	if doc.Path != "" || !doc.Dirty() || doc.Editor.Text != draft.Text {
		t.Fatalf("recovery over changed original returned path %q and text %q", doc.Path, doc.Editor.Text)
	}
	draft.Text = ""
	doc = restoredDocument(draft)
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
	if a.files.confirm != nil || r.abandonedDraft() != nil {
		t.Fatal("discard did not remove the abandoned draft")
	}
}

func requireRecoveryDraftRemoved(t *testing.T, path string) {
	t.Helper()
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expected the recovery draft to be removed, got %v", err)
	}
}
