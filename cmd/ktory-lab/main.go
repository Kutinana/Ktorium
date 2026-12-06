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

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	ktory "ktory-lab"
)

func main() {
	options, err := parseLaunchOptions(os.Args[1:])
	if err != nil {
		const usage = "用法：ktory-lab [--theme=light|dark] [--snapshot] [剧本.ktr]"
		if errors.Is(err, flag.ErrHelp) {
			showStartupMessage(usage)
			return
		}
		showStartupMessage(usage + "\n" + err.Error())
		os.Exit(2)
	}

	location := ""
	if !options.snapshot {
		if dir, err := os.UserConfigDir(); err == nil {
			location = filepath.Join(dir, "KtoryLab", "state-mygo.json")
		}
	}
	state, err := loadFileState(location)
	if err != nil {
		log.Printf("没能读取上次的状态：%v", err)
	}
	doc, openError := startupDocument(options.path, state.LastPath, defaultScriptPath())
	lab := newLab(doc)
	lab.applyFileState(state, location, options.theme)
	mygo.App.SetName("Ktory")
	mygo.App.SetMenu(nil)
	mygo.Theme.SetSource(lab.appearance)
	windowStateKey := ""
	if location != "" {
		mygo.App.SetWindowStateStore(&lab.files)
		windowStateKey = "main"
	}
	mygo.App.OnReady(func() {
		lab.window = mygo.NewWindow(mygo.WindowOptions{
			Title: lab.title(), Width: 1120, Height: 820,
			MinWidth: 760, MinHeight: 520, UseContentSize: true,
			TitleBarStyle: mygo.TitleBarHidden, TitleBarHeight: 32, TrafficLightPosition: &mygo.Point{X: 14, Y: 14},
			StateKey: windowStateKey,
			Content:  ui.View(lab.view),
		})
		lab.window.SetWindowButtonsTheme(lab.appearance)
		lab.files.close = lab.window.Destroy
		lab.window.OnClose(func(event *mygo.CloseEvent) {
			if !lab.requestFileClose() {
				event.PreventDefault()
			}
		})
		lab.window.OnFocus(lab.checkExternalFile)
		lab.window.OnFileDrop(func(event *mygo.FileDropEvent) { lab.requestFileDrop(event.Paths) })
		lab.window.OnClosed(lab.closePreview)
		if openError != nil {
			lab.showFileToast(openErrorMessage(openError))
		}
	})
	mygo.App.OnWindowAllClosed(mygo.App.Quit)
	err = mygo.App.Run()
	lab.closePreview()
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
	flags := flag.NewFlagSet("ktory-lab", flag.ContinueOnError)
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
		return options, errors.New("只能打开一个剧本")
	}
	if len(paths) == 1 {
		options.path = paths[0]
	}
	options.theme = mygo.ThemeSource(theme)
	if options.theme != "" && options.theme != mygo.ThemeLight && options.theme != mygo.ThemeDark {
		return options, errors.New("外观只接受 light 或 dark")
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
	if doc, err := ktory.OpenDocument(sample); err == nil {
		return doc, explicitError
	} else if explicitError == nil {
		explicitError = err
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
	return path
}
