// GoPost is a native desktop API client built with the MyGo GUI framework.
// It speaks HTTP, WebSocket, gRPC and MCP, and imports OpenAPI/Swagger specs.
package main

import (
	"log"
	"os"
	"path/filepath"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/gopost/gopost/internal/engine"
	"github.com/gopost/gopost/internal/store"
	gopostui "github.com/gopost/gopost/internal/ui"
)

func main() {
	// Persist data next to the executable, falling back to the home directory.
	dataDir, err := appDataDir()
	if err != nil {
		log.Fatal(err)
	}
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		log.Fatal(err)
	}

	st, err := store.Open(dataDir)
	if err != nil {
		log.Fatal(err)
	}
	defer st.Close()

	eng := &engine.Engine{}
	app := gopostui.New(st, eng)

	mygo.App.WhenReady(func() {
		win := mygo.NewWindow(mygo.WindowOptions{
			Title:   "GoPost - API Client",
			Width:   1280,
			Height:  840,
			Content: ui.View(app.View),
		})
		app.AttachWindow(win)
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}

func appDataDir() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, ".gopost"), nil
}
