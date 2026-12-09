package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
	"testing"
	"time"
	"unsafe"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	ktory "ktorium"
)

// TestMain normally just runs the tests. The opt-in probe runs on MyGo's
// required main thread, in a separate process with no persisted user state.
func TestMain(m *testing.M) {
	if mode := os.Getenv("KTORIUM_RESIZE_PROBE"); mode != "" {
		if err := nativeResizeProbe(mode); err != nil {
			log.Print(err)
			os.Exit(1)
		}
		return
	}
	os.Exit(m.Run())
}

func nativeResizeProbe(mode string) error {
	log.SetFlags(log.Ltime | log.Lmicroseconds)
	var a *lab
	var view *ui.Content
	switch mode {
	case "minimal":
		view = ui.View(func(c *ui.Context) {
			ui.Column(c).Fill().Center().Children(func() { ui.Text(c, "Resize control") })
		})
	case "stage", "text":
		root, err := filepath.Abs(filepath.Join("..", "..", "samples", "phosphorescence"))
		if err != nil {
			return err
		}
		project, doc, err := loadProject(root, "")
		if err != nil {
			return err
		}
		a = newLab(doc)
		a.project = project
		a.stageMode, a.stageMuted = mode == "stage", true
		a.previewClosed = false
		a.files.state.Settings.AutoCheckUpdates = false
		a.files.state.Settings.Backup = false
		editorMode := ktory.ScriptMode
		switch os.Getenv("KTORIUM_RESIZE_EDITOR") {
		case "", "script":
		case "writing":
			editorMode = ktory.Writing
		case "performance":
			editorMode = ktory.Performance
		case "translation":
			editorMode = ktory.TranslationMode
		default:
			return fmt.Errorf("invalid KTORIUM_RESIZE_EDITOR")
		}
		a.setMode(editorMode)
		line := 15
		if value := os.Getenv("KTORIUM_RESIZE_LINE"); value != "" {
			line, err = strconv.Atoi(value)
			if err != nil || line < 1 {
				return fmt.Errorf("invalid KTORIUM_RESIZE_LINE %q", value)
			}
		}
		placeFileCursor(doc.Editor, line)
		view = ui.View(a.view)
		defer a.closePreview()
	default:
		return fmt.Errorf("unknown resize probe mode %q", mode)
	}
	var result error
	mygo.App.SetName("Ktorium resize probe")
	mygo.App.SetMenu(nil)
	mygo.App.OnReady(func() {
		w := mygo.NewWindow(mygo.WindowOptions{
			Title: "Resize probe " + mode, Width: 1534, Height: 960,
			MinWidth: 760, MinHeight: 520, UseContentSize: true,
			TitleBarStyle: mygo.TitleBarHidden, TitleBarHeight: 32,
			Content: view,
		})
		if a != nil {
			a.window = w
		}
		hwnd := w.NativeHandle()
		go func() {
			defer mygo.App.Quit()
			// Ensure the real core and background are ready; no headless stand-in.
			deadline := time.Now().Add(20 * time.Second)
			for {
				ready := a == nil
				mygo.RunOnMain(func() {
					if a != nil {
						ready = a.splitShown && a.preview.lastReply != nil && a.preview.lastReply.OK
						if mode == "stage" {
							ready = ready && a.preview.stage != nil && a.preview.stage.layers[0].target.bitmap != nil
						}
					}
				})
				if ready {
					break
				}
				if time.Now().After(deadline) {
					result = fmt.Errorf("preview did not become ready")
					return
				}
				time.Sleep(50 * time.Millisecond)
			}
			time.Sleep(1500 * time.Millisecond)
			mygo.RunOnMain(func() {
				if a != nil {
					log.Printf("PROBE preview rows=%d, mode=%v", len(a.preview.rows), a.doc.Editor.Mode)
				}
				if a != nil && a.preview.stage != nil {
					log.Printf("PROBE background %q cache=%d", a.preview.stage.layers[0].target.id, len(a.preview.stage.assets.cache))
				}
			})
			user32 := syscall.NewLazyDLL("user32.dll")
			getRect, setPos := user32.NewProc("GetWindowRect"), user32.NewProc("SetWindowPos")
			var r struct{ L, T, R, B int32 }
			if ok, _, err := getRect.Call(hwnd, uintptr(unsafe.Pointer(&r))); ok == 0 {
				result = err
				return
			}
			width, height := int(r.R-r.L), int(r.B-r.T)
			visible, _, _ := user32.NewProc("IsWindowVisible").Call(hwnd)
			log.Printf("PROBE HWND=%x visible=%t bounds=%+v", hwnd, visible != 0, r)
			log.Printf("PROBE begin %s %dx%d", mode, width, height)
			const period = time.Second / 60
			start := time.Now()
			for i := 1; i <= 60; i++ {
				if d := time.Until(start.Add(time.Duration(i-1) * period)); d > 0 {
					time.Sleep(d)
				}
				dx := min(i, 60-i) * 8
				before := time.Now()
				log.Printf("PROBE step %d width=%d", i, width-dx)
				if ok, _, err := setPos.Call(hwnd, 0, 0, 0, uintptr(width-dx), uintptr(height), 0x2|0x4|0x10); ok == 0 {
					result = err
					return
				}
				log.Printf("PROBE return %d %.3fms", i, float64(time.Since(before).Microseconds())/1000)
			}
			log.Print("PROBE settle")
			time.Sleep(2500 * time.Millisecond)
			mygo.RunOnMain(func() {
				if a != nil && a.preview.stage != nil {
					log.Printf("PROBE final background %q cache=%d", a.preview.stage.layers[0].target.id, len(a.preview.stage.assets.cache))
				}
			})
			log.Print("PROBE end")
		}()
	})
	if err := mygo.App.Run(); err != nil {
		return err
	}
	return result
}
