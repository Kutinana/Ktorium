package main

import (
	"fmt"
	"log"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	ktory "ktory-lab"
)

func main() {
	var path string
	switch len(os.Args) {
	case 1:
		path = defaultScriptPath()
	case 2:
		path = os.Args[1]
	default:
		fmt.Fprintln(os.Stderr, "用法：ktory-lab [剧本.ktr]")
		os.Exit(2)
	}

	doc, err := ktory.OpenDocument(path)
	if err != nil {
		log.Fatal(err)
	}
	lab := newLab(doc)
	mygo.App.SetName("Ktory")
	mygo.App.OnReady(func() {
		lab.window = mygo.NewWindow(mygo.WindowOptions{
			Title: lab.title(), Width: 1080, Height: 820,
			MinWidth: 420, MinHeight: 300, UseContentSize: true,
			Content: ui.View(lab.view),
		})
		lab.window.OnClosed(lab.closePreview)
	})
	mygo.App.OnWindowAllClosed(mygo.App.Quit)
	err = mygo.App.Run()
	lab.closePreview()
	if err != nil {
		log.Fatal(err)
	}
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
