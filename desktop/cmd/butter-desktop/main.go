//go:build darwin

// Command butter-desktop is Butter's native macOS client.
package main

import (
	"io"
	"log"
	"os"

	"github.com/egoist/mygo"

	"go.orx.me/apps/butter/desktop/internal/app"
	"go.orx.me/apps/butter/desktop/internal/credentials"
	"go.orx.me/apps/butter/desktop/internal/prefs"
)

// secretService is the Keychain service the session token is stored under.
const secretService = "go.orx.me/apps/butter/desktop"

func main() {
	if mygo.App.IsPackaged() {
		harden()
	}
	// Two at once would end each other's sessions and overwrite each other's
	// preferences.
	if !mygo.App.RequestSingleInstanceLock() {
		return
	}
	path, err := prefs.DefaultPath()
	if err != nil {
		log.Printf("desktop: preferences will not be saved: %v", err)
	}
	cfg, err := prefs.Load(path)
	if err != nil {
		log.Printf("desktop: ignoring broken preferences: %v", err)
	}

	a := app.New(app.Options{
		Prefs:     cfg,
		PrefsPath: path,
		Store:     credentials.NewSystem(secretService),
	})
	mygo.App.WhenReady(a.Start)
	if err := mygo.App.Run(); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}

// harden takes away what other programs could use to read the password or
// the token, both of which the Keychain keeps from them: a certificate
// authority of their own, and net/http's log of all it sends, which GODEBUG
// turns on.
func harden() {
	for _, name := range []string{"SSL_CERT_FILE", "SSL_CERT_DIR"} {
		_ = os.Unsetenv(name)
	}
	log.SetOutput(io.Discard)
}
