// MailStone Notify Verify is the desktop application of msn-verify: the same
// verification engine (internal/verify), reached by dropping the archive on
// the window instead of typing a command. Everything runs on this computer;
// the only network access, the Stellar network, happens on request.
package main

import (
	"embed"
	"log"
	"os"
	"path/filepath"
	"strings"

	"github.com/wailsapp/wails/v2"
	"github.com/wailsapp/wails/v2/pkg/options"
	"github.com/wailsapp/wails/v2/pkg/options/assetserver"
	"github.com/wailsapp/wails/v2/pkg/options/linux"
	"github.com/wailsapp/wails/v2/pkg/options/mac"
	"github.com/wailsapp/wails/v2/pkg/options/windows"
)

//go:embed all:frontend
var assets embed.FS

// Linux has no bundle to carry an icon: the window gets this one (256 px at
// most, X11 drops larger ones).
//
//go:embed build/linux/appicon.png
var linuxIcon []byte

//go:embed build/appicon.png
var themeIcon []byte

//go:embed wails.json
var wailsConfig []byte

func main() {
	// The archive given on the command line opens at startup.
	var startup string
	for _, a := range os.Args[1:] {
		if !strings.HasPrefix(a, "-") {
			if abs, err := filepath.Abs(a); err == nil {
				startup = abs
			}
			break
		}
	}
	app, err := NewApp(startup, productVersion(wailsConfig))
	if err != nil {
		log.Fatal("Error:", err.Error())
	}
	err = wails.Run(&options.App{
		Title:     "MailStone Notify Verify",
		Width:     1240,
		Height:    840,
		MinWidth:  940,
		MinHeight: 620,
		AssetServer: &assetserver.Options{
			Assets: assets,
		},
		BackgroundColour: &options.RGBA{R: 243, G: 244, B: 246, A: 255},
		OnStartup:        app.startup,
		OnShutdown:       app.shutdown,
		// The dropped paths are read through the web view itself; the page
		// cancels the default drop (opening the file in the view) with
		// runtime.OnFileDrop, and Go receives the paths in startup.
		DragAndDrop: &options.DragAndDrop{
			EnableFileDrop: true,
		},
		Bind: []interface{}{
			app,
		},
		Windows: &windows.Options{
			WebviewIsTransparent: false,
			WindowIsTranslucent:  false,
		},
		Linux: &linux.Options{
			Icon:        linuxIcon,
			ProgramName: "mailstone-notify-verify",
		},
		Mac: &mac.Options{
			About: &mac.AboutInfo{Title: "MailStone Notify Verify", Message: "© 2026 MailStone · Licence MIT", Icon: themeIcon},
		},
	})
	if err != nil {
		log.Fatal("Error:", err.Error())
	}
}
