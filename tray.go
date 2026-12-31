// SPDX-License-Identifier: Apache-2.0
package main

import (
	_ "embed"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

//go:embed build/windows/icon.ico
var trayIcon []byte

func revealAssistant(w application.Window) {
	application.InvokeSync(func() {
		w.Show()
		if w.IsMinimised() {
			w.UnMinimise()
		}
		w.Focus()
		w.EmitEvent("assistant:show")
	})
}

func reopenAssistant(application.SecondInstanceData) {
	if w, ok := application.Get().Window.GetByName(appName); ok {
		revealAssistant(w)
	}
}

// Keep the same WebView alive so the conversation, draft and window position
// survive a close. app.Quit performs Wails shutdown without closing via this hook.
func installTray(app *application.App, w *application.WebviewWindow, onHide func()) {
	show := func() { revealAssistant(w) }
	menu := app.Menu.New()
	menu.Add("显示助手").OnClick(func(*application.Context) { show() })
	menu.AddSeparator()
	menu.Add("退出").OnClick(func(*application.Context) { app.Quit() })

	tray := app.SystemTray.New()
	tray.SetIcon(trayIcon).SetDarkModeIcon(trayIcon).SetMenu(menu)
	tray.SetTooltip(appName)
	tray.OnClick(show).OnDoubleClick(show)

	w.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		e.Cancel()
		onHide()
		app.Event.Emit("assistant:tray")
		w.Hide()
	})
}
