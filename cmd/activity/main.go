package main

import (
	"crypto/ed25519"
	"encoding/hex"
	"flag"
	"log"
	"net/http"
	"os"
	"time"

	"github.com/imcollapse/Refrain/internal/activity"
)

func main() {
	dev := flag.Bool("dev", false, "unsigned preview on loopback only")
	flag.Parse()
	auth := activity.Auth{Local: *dev, AppID: os.Getenv("DISCORD_APPLICATION_ID")}
	addr := os.Getenv("REFRAIN_ACTIVITY_ADDRESS")
	if addr == "" {
		addr = ":3333"
	}
	if *dev {
		addr = "127.0.0.1:3333"
	} else {
		key, err := hex.DecodeString(os.Getenv("DISCORD_PUBLIC_KEY"))
		if auth.AppID == "" || err != nil || len(key) != ed25519.PublicKeySize {
			log.Fatal("set DISCORD_APPLICATION_ID and DISCORD_PUBLIC_KEY")
		}
		auth.Key = key
	}
	if _, err := os.Stat("activity/dist/app.js"); err != nil {
		log.Fatal("run npm --prefix activity run build first")
	}
	app, err := activity.NewWithSources(activity.Sources{
		Dir:         os.Getenv("REFRAIN_ACTIVITY_DIR"),
		MetadataDir: os.Getenv("REFRAIN_METADATA_DIR"),
		Manifest:    os.Getenv("REFRAIN_ACTIVITY_MANIFEST"),
		LibraryURL:  os.Getenv("REFRAIN_SUBSONIC_URL"),
		APIKey:      os.Getenv("REFRAIN_SUBSONIC_API_KEY"),
		Playlist:    os.Getenv("REFRAIN_SUBSONIC_PLAYLIST"),
	}, auth)
	if err != nil {
		log.Fatal(err)
	}
	defer app.Close()
	server := http.Server{Addr: addr, Handler: app.Handler(os.DirFS("activity/dist")), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, IdleTimeout: 60 * time.Second}
	log.Print("Refrain Activity listening on ", addr)
	if err := server.ListenAndServe(); err != nil {
		log.Print(err)
		os.Exit(1)
	}
}
