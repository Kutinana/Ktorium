package main

//go:generate go run ./winres/gen.go

import (
	"errors"
	"flag"
	"io"
	"log"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	ktory "ktorium"
	"ktorium/internal/stage"
	"ktorium/locales"
)

func main() {
	recovery := &draftRecovery{}
	defer recovery.recoverPanic("main")

	options, err := parseLaunchOptions(os.Args[1:])
	if err != nil {
		usage := messages().CliUsage()
		if errors.Is(err, flag.ErrHelp) {
			showStartupMessage(usage)
			return
		}
		showStartupMessage(usage + "\n" + err.Error())
		os.Exit(2)
	}

	location := ""
	if !options.snapshot {
		if dir, err := defaultSettingsDirectory(); err == nil {
			location = filepath.Join(dir, "state-mygo.json")
			recovery.store.Dir = filepath.Join(dir, "recovery")
		}
	}
	defer recovery.start()()
	state, err := loadFileState(location)
	if err != nil {
		log.Print(messages().StartupReadStateError(err.Error()))
	}
	requested := options.path
	var pending []string
	if len(stage.AssetKinds(requested)) != 0 && !isProjectFolder(requested) {
		pending, requested = []string{requested}, ""
	}
	var editor *lab
	mygo.App.SetName("Ktorium")
	mygo.App.SetMenu(nil)
	mygo.App.OnOpenFile(func(path string) {
		defer recovery.recoverPanic("open file event")
		if editor == nil {
			if requested == "" && strings.EqualFold(filepath.Ext(path), ".ktr") && !isProjectFolder(path) {
				requested = path
			} else {
				pending = append(pending, path)
			}
			return
		}
		// AppKit delivers a Dock drop as one callback per URL. Collect all
		// of them before presenting a single import sheet on the next frame.
		editor.queueOpenFiles(path)
	})
	mygo.App.OnReady(func() {
		defer recovery.recoverPanic("application startup")
		locales.SetSystemLanguageSource(mygo.App.PreferredLanguages)
		offerNewProject := shouldOfferNewProjectOnStartup(requested, pending, state, options.snapshot)
		doc, workspace, openError := startupWorkspace(requested, state, defaultScriptPath())
		editor = newLab(doc)
		editor.files.openQueue = pending
		editor.project = workspace
		editor.recovery = recovery
		editor.diagnostics.open = recovery.openPreviewCore
		recovery.watch(doc)
		editor.applyFileState(state, location, options.theme)
		editor.refreshLanguage()
		editor.promptRecovery()
		if offerNewProject && editor.files.confirm == nil {
			editor.openNewProjectWizard()
		}
		mygo.Theme.SetSource(editor.appearance)
		windowStateKey := ""
		if location != "" {
			mygo.App.SetWindowStateStore(&editor.files)
			windowStateKey = "main"
		}
		editor.window = mygo.NewWindow(mygo.WindowOptions{
			Title: editor.title(), Width: 1120, Height: 820,
			MinWidth: 760, MinHeight: 520, UseContentSize: true,
			TitleBarStyle: mygo.TitleBarHidden, TitleBarHeight: 32, TrafficLightPosition: &mygo.Point{X: 14, Y: 14},
			StateKey: windowStateKey,
			Content:  ui.View(editor.view),
		})
		editor.window.SetWindowButtonsTheme(editor.appearance)
		editor.syncMacMenu()
		editor.files.close = editor.window.Destroy
		editor.window.OnClose(func(event *mygo.CloseEvent) {
			if !editor.requestFileClose() {
				event.PreventDefault()
			}
		})
		editor.window.OnFocus(editor.checkExternalFile)
		editor.window.OnBlur(editor.autoSaveOnBlur)
		editor.window.OnFileDrop(func(event *mygo.FileDropEvent) { editor.queueOpenFiles(event.Paths...) })
		if editorUpdateChecksEnabled() {
			timer := time.AfterFunc(updateStartupDelay, func() {
				defer recovery.recoverPanic("startup update timer")
				mygo.RunOnMain(func() {
					defer recovery.recoverPanic("startup update check")
					if !editor.window.IsDestroyed() {
						editor.checkForUpdates(true)
					}
				})
			})
			editor.window.OnClosed(func() { timer.Stop() })
		}
		editor.window.OnClosed(func() {
			editor.stopImportPreview()
			editor.leaveAssetPage()
			editor.closePreview()
			editor.webExport.browser.Close()
		})
		if openError != nil {
			editor.showFileToast(openErrorMessage(openError))
		}
	})
	mygo.App.OnQuit(func() {
		if editor != nil {
			editor.finishHistoryEdits(true)
			editor.finishRecovery(editor.doc.Dirty())
		}
	})
	mygo.App.OnWindowAllClosed(mygo.App.Quit)
	err = mygo.App.Run()
	if editor != nil {
		editor.closePreview()
	}
	if err != nil {
		reportStartupError(err)
		os.Exit(1)
	}
}

type launchOptions struct {
	path     string
	theme    mygo.ThemeSource
	snapshot bool
}

func parseLaunchOptions(args []string) (launchOptions, error) {
	var options launchOptions
	var theme string
	flags := flag.NewFlagSet("ktorium", flag.ContinueOnError)
	flags.SetOutput(io.Discard)
	flags.BoolVar(&options.snapshot, "snapshot", false, "")
	flags.StringVar(&theme, "theme", "", "")

	// FlagSet stops at the first positional argument. Keep flag values with
	// their flags while collecting the script path from anywhere in the command.
	var flagArgs, paths []string
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			paths = append(paths, args[i+1:]...)
			break
		}
		if arg == "-" || !strings.HasPrefix(arg, "-") {
			paths = append(paths, arg)
			continue
		}
		flagArgs = append(flagArgs, arg)
		if (arg == "-theme" || arg == "--theme") && i+1 < len(args) {
			i++
			flagArgs = append(flagArgs, args[i])
		}
	}
	if err := flags.Parse(flagArgs); err != nil {
		return options, err
	}
	if len(paths) > 1 {
		return options, errors.New(messages().CliSingleSource())
	}
	if len(paths) == 1 {
		options.path = paths[0]
	}
	options.theme = mygo.ThemeSource(theme)
	if options.theme != "" && options.theme != mygo.ThemeLight && options.theme != mygo.ThemeDark {
		return options, errors.New(messages().CliThemeChoices())
	}
	return options, nil
}

func startupDocument(requested, recent, sample string) (*ktory.Document, error) {
	var explicitError error
	if requested != "" {
		if doc, err := ktory.OpenDocument(requested); err == nil {
			return doc, nil
		} else {
			explicitError = err
		}
	} else if recent != "" {
		if doc, err := ktory.OpenDocument(recent); err == nil {
			return doc, nil
		}
	}
	if sample != "" {
		if doc, err := ktory.OpenDocument(sample); err == nil {
			return doc, explicitError
		} else if explicitError == nil {
			explicitError = err
		}
	}
	return ktory.NewDocument(), explicitError
}

func defaultScriptPath() string {
	path := filepath.Join("samples", "lab.ktr")
	if _, err := os.Stat(path); err == nil {
		return path
	}
	if exe, err := os.Executable(); err == nil {
		besideDist := filepath.Join(filepath.Dir(exe), "..", path)
		if _, err := os.Stat(besideDist); err == nil {
			return besideDist
		}
	}
	return ""
}
