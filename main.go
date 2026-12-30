package main

import (
	"embed"
	"log"
	"os"
	"path/filepath"

	"github.com/wailsapp/wails/v3/pkg/application"

	"miniskydive-go/internal/assistant"
	"miniskydive-go/internal/audio"
	"miniskydive-go/internal/float"
	"miniskydive-go/internal/settings"
)

//go:embed all:frontend/dist
var assets embed.FS

const appName = "MiniSkydive-Go"

func main() {
	root, err := os.UserCacheDir()
	if err != nil {
		log.Fatal(err)
	}
	prefs, err := settings.Open(filepath.Join(root, appName, "settings.db"))
	if err != nil {
		log.Fatal(err)
	}
	var app *application.App
	var win *application.WebviewWindow
	desk := float.New(func() float.Window {
		if win == nil {
			return nil
		}
		return win
	})
	service := assistant.WithWindow(func(update assistant.Update) { app.Event.Emit("agent:progress", update) }, func() uintptr {
		if win == nil {
			return 0
		}
		return uintptr(win.NativeWindow())
	})
	app = application.New(application.Options{
		Name: appName, Description: "MiniSkydive-Go desktop agent",
		Services: []application.Service{
			application.NewService(audio.New()),
			application.NewService(service), application.NewService(prefs), application.NewService(desk),
		},
		Assets: application.AssetOptions{Handler: application.AssetFileServerFS(assets)},
	})
	win = app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title: appName, Width: 64, Height: 64, MinWidth: 1, MinHeight: 1, DisableResize: true,
		Frameless: true, AlwaysOnTop: true, URL: "/",
		Windows:          application.WindowsWindow{NonClientRegionSupport: true, DisableFramelessWindowDecorations: true},
		BackgroundType:   application.BackgroundTypeTransparent,
		BackgroundColour: application.NewRGBA(0, 0, 0, 0),
	})
	if err := app.Run(); err != nil {
		log.Print(err)
	}
}
