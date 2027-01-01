// Streamlink Studio records live streams and serves a web panel to manage them.
package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"

	"github.com/Karatells/streamlink-studio/internal/api"
	"github.com/Karatells/streamlink-studio/internal/auth"
	"github.com/Karatells/streamlink-studio/internal/fsutil"
	"github.com/Karatells/streamlink-studio/internal/ftp"
	"github.com/Karatells/streamlink-studio/internal/listen"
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
	flag.StringVar(&cfg.Addr, "addr", env("STUDIO_ADDR", ":8080"), "address and port: :8080, 127.0.0.1:8080, wg0:8080 or wg0,localhost:8080 (env STUDIO_ADDR)")
	health := flag.Bool("health", false, "ask the running panel whether it is well and exit")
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
	if *health {
		if err := listen.Healthy(cfg.DataDir, cfg.Addr); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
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
	web := api.New(m, login, upd, tg, files)
	srv, err := listen.New(login.Middleware(web.Routes(api.Static())), cfg.DataDir, cfg.Addr, func(level, msg string) {
		log.Println(msg)
		m.Log.Add(store.Channel{}, "system", level, msg, "")
	})
	if err != nil {
		log.Fatalf("STUDIO_ADDR: %v", err)
	}
	web.Listen = srv

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	log.Printf("Streamlink Studio %s (data: %s, recordings: %s)", version.Version, cfg.DataDir, cfg.RecDir)
	if !login.Enabled() {
		log.Println("WARNING: no STUDIO_USER/STUDIO_PASS set - the panel is open to anyone who can reach it")
	}
	if err := srv.Start(ctx); err != nil {
		log.Fatal(err)
	}
	go m.Run(ctx)
	go upd.Run(ctx)
	go tg.Run(ctx)
	go files.Run(ctx)
	go m.RunAutoCompress(ctx)
	go m.RunStorage(ctx)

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
