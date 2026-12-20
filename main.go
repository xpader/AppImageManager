package main

import (
	"log"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
)

func main() {
	// Pin a stable app name so MyGo derives one user data/cache/log directory
	// (and single-instance lock) across dev and packaged builds. MyGo joins
	// these paths with App.Name(), so config, registry, window state and logs
	// all land in ~/.config/AppImageManager instead of splitting by case.
	mygo.App.SetName("AppImageManager")

	m, err := newAppModel()
	if err != nil {
		log.Fatal(err)
	}
	mygo.App.WhenReady(func() {
		mygo.NewWindow(mygo.WindowOptions{
			Title:     "AppImageManager",
			Width:     680,
			Height:    520,
			MinWidth:  480,
			MinHeight: 360,
			// Opens where the user left it last time.
			StateKey: "main",
			// The window shows the interface MyGo draws, not a web page.
			Content: ui.View(m.view),
		})
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
