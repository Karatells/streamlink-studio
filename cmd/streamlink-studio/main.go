// Streamlink Studio records live streams and serves a web panel to manage them.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/Karatells/streamlink-studio/internal/api"
	"github.com/Karatells/streamlink-studio/internal/auth"
	"github.com/Karatells/streamlink-studio/internal/fsutil"
	"github.com/Karatells/streamlink-studio/internal/ftp"
	"github.com/Karatells/streamlink-studio/internal/store"
	"github.com/Karatells/streamlink-studio/internal/studio"
	"github.com/Karatells/streamlink-studio/internal/telegram"
	"github.com/Karatells/streamlink-studio/internal/update"
	"github.com/Karatells/streamlink-studio/internal/version"
)

func env(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func main() {
	var cfg studio.Config
	showVersion := flag.Bool("version", false, "print version and exit")
	flag.StringVar(&cfg.Addr, "addr", env("STUDIO_ADDR", ":8080"), "listen address (env STUDIO_ADDR)")
	flag.StringVar(&cfg.DataDir, "data", env("STUDIO_DATA", "./data"), "data directory (env STUDIO_DATA)")
	flag.StringVar(&cfg.RecDir, "rec", os.Getenv("STUDIO_RECORDINGS"), "recordings directory (env STUDIO_RECORDINGS, default <data>/recordings)")
	flag.StringVar(&cfg.SavedDir, "saved", os.Getenv("STUDIO_SAVED"), "Saved files directory (env STUDIO_SAVED, default <data>/saved)")
	flag.Parse()
	if *showVersion {
		c := version.CurrentCommit()
		if len(c) > 7 {
			c = c[:7]
		}
		if c != "" {
			fmt.Printf("streamlink-studio %s (%s)\n", version.Version, c)
		} else {
			fmt.Println("streamlink-studio", version.Version)
		}
		return
	}
	if cfg.RecDir == "" {
		cfg.RecDir = filepath.Join(cfg.DataDir, "recordings")
	}
	if cfg.SavedDir == "" {
		cfg.SavedDir = filepath.Join(cfg.DataDir, "saved")
	}
	for _, d := range []string{cfg.DataDir, cfg.RecDir, cfg.SavedDir} {
		if err := fsutil.EnsureDir(d); err != nil {
			log.Fatalf("cannot create %s: %v", d, err)
		}
	}
	st, err := store.Open(filepath.Join(cfg.DataDir, "studio.json"))
	if err != nil {
		log.Fatalf("open store: %v", err)
	}
	// leftovers of interrupted runs may contain secrets
	_ = os.RemoveAll(filepath.Join(cfg.DataDir, "tmp"))

	m := studio.New(cfg, st)
	login := auth.New(os.Getenv("STUDIO_USER"), os.Getenv("STUDIO_PASS"), cfg.DataDir)
	upd := update.New(st, m.Notes)
	tg := telegram.New(m, upd)
	m.ExtraSink, m.OnRecorded = tg.Enqueue, tg.Recorded
	files := ftp.New(m)
	handler := login.Middleware(api.New(m, login, upd, tg, files).Routes(api.Static()))

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go m.Run(ctx)
	go upd.Run(ctx)
	go tg.Run(ctx)
	go files.Run(ctx)
	go m.RunAutoCompress(ctx)
	go m.RunStorage(ctx)

	srv := &http.Server{Addr: cfg.Addr, Handler: handler, ReadHeaderTimeout: 10 * time.Second}
	go func() {
		log.Printf("Streamlink Studio %s listening on %s (data: %s, recordings: %s)", version.Version, cfg.Addr, cfg.DataDir, cfg.RecDir)
		if !login.Enabled() {
			log.Println("WARNING: no STUDIO_USER/STUDIO_PASS set - the panel is open to anyone who can reach it")
		}
		if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatal(err)
		}
	}()

	<-ctx.Done()
	log.Println("shutting down: stopping recordings...")
	m.Shutdown(30 * time.Second)
	sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_ = srv.Shutdown(sctx)
	if update.RestartRequested.Load() {
		log.Println("restarting after update")
		os.Exit(update.RestartExitCode)
	}
}
