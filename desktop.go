//go:build desktop

package main

import (
	"io"
	"log"
	"os"
	"path/filepath"
	"runtime"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func main() {
	paths, err := resolveDesktopPaths()
	if err != nil {
		log.Fatalf("resolve desktop paths: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(paths.DataDir), 0o700); err != nil {
		log.Fatalf("create data directory: %v", err)
	}
	logFile, err := os.OpenFile(paths.LogFile, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		log.Fatalf("open log file: %v", err)
	}
	defer logFile.Close()
	log.SetOutput(io.MultiWriter(os.Stderr, logFile))
	paths.applyEnvironment()

	rt, err := startRuntime(runtimeConfig{
		databasePath:      paths.DatabasePath,
		pluginsDir:        paths.PluginsDir,
		openRouterKey:     os.Getenv("OPENROUTER_API_KEY"),
		ratingConcurrency: envInt("GH_RATING_CONCURRENCY", 3),
		syncInterval:      syncInterval(),
	})
	if err != nil {
		log.Fatalf("start app: %v", err)
	}
	defer rt.Close()

	var wailsApp *application.App
	handler := newAppServer(rt.application, serverOptions{
		openExternal: func(rawURL string) error {
			return wailsApp.Browser.OpenURL(rawURL)
		},
	})

	var mainWindow *application.WebviewWindow
	wailsApp = application.New(application.Options{
		Name:        "get hired",
		Description: "A pluggable personal job board with AI match ratings.",
		Assets: application.AssetOptions{
			Handler:        handler,
			DisableLogging: true,
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
		Linux: application.LinuxOptions{
			ProgramName:   "get-hired",
			ApplicationID: "dev.metruzanca.gethired",
		},
		SingleInstance: &application.SingleInstanceOptions{
			UniqueID: "dev.metruzanca.gethired",
			OnSecondInstanceLaunch: func(application.SecondInstanceData) {
				if mainWindow != nil {
					mainWindow.Restore()
					mainWindow.Focus()
				}
			},
		},
		OnShutdown: rt.Close,
	})

	menu := wailsApp.Menu.New()
	if runtime.GOOS == "darwin" {
		menu.AddRole(application.AppMenu)
	}
	menu.AddRole(application.FileMenu)
	menu.AddRole(application.EditMenu)
	menu.AddRole(application.WindowMenu)
	menu.AddRole(application.HelpMenu)

	mainWindow = wailsApp.Window.NewWithOptions(application.WebviewWindowOptions{
		Name:             "main",
		Title:            "get hired",
		Width:            1360,
		Height:           900,
		MinWidth:         960,
		MinHeight:        640,
		InitialPosition:  application.WindowCentered,
		BackgroundColour: application.NewRGB(246, 245, 241),
		URL:              "/",
	})
	mainWindow.SetMenu(menu)
	mainWindow.Show()

	if err := wailsApp.Run(); err != nil {
		log.Printf("run desktop app: %v", err)
	}
}
