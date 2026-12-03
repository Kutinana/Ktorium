package main

import (
	"fmt"
	"log"
	"os"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	ktory "ktory-lab"
)

func main() {
	path := "samples/lab.ktr"
	switch len(os.Args) {
	case 1:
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
	})
	mygo.App.OnWindowAllClosed(mygo.App.Quit)
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
