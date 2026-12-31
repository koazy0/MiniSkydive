package main

import (
	"embed"
	"log"
	"os"
	"path/filepath"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"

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
	sound := audio.New()
	keys := settings.NewShortcuts(prefs, sound)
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
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID:               "org.miniskydivego.desktop",
			OnSecondInstanceLaunch: reopenAssistant,
		},
		Name: appName, Description: "MiniSkydive-Go desktop agent",
		Services: []application.Service{
			application.NewService(sound), application.NewService(keys),
			application.NewService(service), application.NewService(prefs), application.NewService(desk),
		},
		Assets: application.AssetOptions{Handler: application.AssetFileServerFS(assets)},
	})
	win = app.Window.NewWithOptions(application.WebviewWindowOptions{
		Name: appName, Title: appName, Width: 64, Height: 64, MinWidth: 1, MinHeight: 1, DisableResize: true,
		Frameless: true, AlwaysOnTop: true, URL: "/",
		Windows:          application.WindowsWindow{NonClientRegionSupport: true, DisableFramelessWindowDecorations: true},
		BackgroundType:   application.BackgroundTypeTransparent,
		BackgroundColour: application.NewRGBA(0, 0, 0, 0),
	})
	installTray(app, win, service.StopForTray)
	app.Event.OnApplicationEvent(events.Windows.ApplicationStarted, func(*application.ApplicationEvent) {
		settings.Activate(keys, app.GlobalShortcut, func(action string) {
			if action == "wake" || action == "down" {
				revealAssistant(win)
			}
			win.EmitEvent("assistant:shortcut", action)
		})
	})
	if err := app.Run(); err != nil {
		log.Print(err)
	}
}
