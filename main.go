package main

import (
	"flag"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"time"

	"cfe/sound"

	caution "github.com/nullentropy/caution"
	"github.com/nullentropy/caution/native"
)

func logPanicsTo() {
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}
	dir := filepath.Join(home, "Library", "Logs")
	_ = os.MkdirAll(dir, 0o755)
	f, err := os.OpenFile(filepath.Join(dir, "CFE.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644)
	if err != nil {
		return
	}
	redirectStderr(f)
	os.Stderr = f
	log.SetOutput(f)
	log.Printf("---- CFE launched %s ----", time.Now().Format(time.RFC3339))
}

var (
	startDir     string
	customChrome bool
)

func main() {
	serve := flag.Bool("serve", false, "serve browsers over HTTP instead of opening a window")
	addr := flag.String("addr", ":8090", `listen address for -serve: ":8090" or "unix:/path.sock"`)
	flag.StringVar(&startDir, "root", "", "starting directory (default: your home)")
	shot := flag.String("shot", "", "headless verification: render offscreen to this PNG and exit")
	settle := flag.Float64("settle", 2500, "shot mode: ms to run before capturing")
	shotW := flag.Int("w", 1280, "shot mode: window width")
	shotH := flag.Int("h", 820, "shot mode: window height")
	clicks := flag.String("clicks", "", `shot mode: scripted input, "x,y@ms;type:txt@ms;key:cmd+g@ms"`)
	flag.Parse()

	caution.ServeClient()
	http.Handle(sound.Path, sound.Handler())

	if *serve && *shot == "" && !native.InBundle() {
		log.Printf("cfe on %s", *addr)
		log.Fatal(caution.Serve(*addr, mount))
	}

	if native.InBundle() {
		logPanicsTo()
	}
	w, h := *shotW, *shotH // shot mode stays fixed so headless renders are deterministic
	if *shot == "" {
		p := loadPrefs()
		w, h = p.WinW, p.WinH
	}

	customChrome = true
	if runtime.GOOS == "darwin" {
		lightsW = 78
	}
	err := native.Run(mount, native.Options{
		Title: "cfe", W: w, H: h,
		CustomTitlebar: true, TitlebarStyle: "tall",
		Shot: *shot, SettleMs: *settle, Clicks: *clicks,
	})
	if err != nil {
		log.Fatal(err)
	}
}
