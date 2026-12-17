// Command slynk runs the Slynk panel and a few helper commands.
package main

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"golang.org/x/term"

	"slynk/internal/app"
	"slynk/internal/auth"
	"slynk/internal/config"
	"slynk/internal/scan"
)

func main() {
	cmd := "serve"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	var err error
	switch cmd {
	case "serve":
		err = serve()
	case "hashpw":
		err = hashpw()
	case "healthcheck":
		err = healthcheck()
	case "scanworker":
		err = scanWorker()
	case "version", "--version", "-v":
		fmt.Println("slynk", app.Version)
	case "help", "--help", "-h":
		fmt.Println("usage: slynk [serve|hashpw|healthcheck|scanworker|version]\n\n  serve        run the panel (default)\n  hashpw       create a SLYNK_PASSWORD_HASH value\n  healthcheck  exit 0 if the panel answers (used by Docker)\n  scanworker   virus-scan finished downloads with ClamAV (runs in the scanner container)")
	default:
		err = fmt.Errorf("unknown command %q (try: slynk help)", cmd)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "slynk:", err)
		os.Exit(1)
	}
}

func serve() error {
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	if !auth.ValidHash(cfg.PasswordHash) {
		return errors.New("SLYNK_PASSWORD_HASH isn't a valid hash (create one with: slynk hashpw)")
	}
	level := slog.LevelInfo
	if cfg.LogLevel == "debug" {
		level = slog.LevelDebug
	}
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: level})))

	// Keep the panel small: collect garbage early and aim well under the container limit.
	debug.SetGCPercent(50)
	debug.SetMemoryLimit(40 << 20)

	a := app.New(cfg)
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	a.Run(ctx)

	srv := &http.Server{
		Addr:              cfg.Listen,
		Handler:           a.Handler(),
		ReadHeaderTimeout: 10 * time.Second,
		ReadTimeout:       60 * time.Second,
		WriteTimeout:      60 * time.Second,
		IdleTimeout:       120 * time.Second,
		MaxHeaderBytes:    16 << 10,
	}
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = srv.Shutdown(sctx)
	}()
	slog.Info("Slynk is up", "version", app.Version, "listen", cfg.Listen)
	if err := srv.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return err
	}
	return nil
}

func hashpw() error {
	var pw string
	if term.IsTerminal(int(os.Stdin.Fd())) {
		fmt.Fprint(os.Stderr, "Choose a password for the Slynk panel (min 8 characters): ")
		a, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Fprintln(os.Stderr)
		if err != nil {
			return err
		}
		fmt.Fprint(os.Stderr, "Type it again: ")
		b, err := term.ReadPassword(int(os.Stdin.Fd()))
		fmt.Fprintln(os.Stderr)
		if err != nil {
			return err
		}
		if string(a) != string(b) {
			return errors.New("the two passwords didn't match")
		}
		pw = string(a)
	} else {
		line, err := bufio.NewReader(os.Stdin).ReadString('\n')
		if err != nil && line == "" {
			return errors.New("no password on stdin")
		}
		pw = strings.TrimRight(line, "\r\n")
	}
	h, err := auth.HashPassword(pw)
	if err != nil {
		return err
	}
	fmt.Println(h)
	return nil
}

func healthcheck() error {
	listen := os.Getenv("SLYNK_LISTEN")
	if listen == "" {
		listen = ":8443"
	}
	_, port, err := net.SplitHostPort(listen)
	if err != nil {
		return err
	}
	c := http.Client{Timeout: 3 * time.Second}
	resp, err := c.Get("http://127.0.0.1:" + port + "/healthz")
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("health check returned %d", resp.StatusCode)
	}
	return nil
}

// scanWorker runs in the scanner container (the ClamAV image plus this binary). It needs no secrets.
func scanWorker() error {
	slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, nil)))
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	env := func(k, def string) string {
		if v := strings.TrimSpace(os.Getenv(k)); v != "" {
			return v
		}
		return def
	}
	if on := strings.ToLower(env("SLYNK_SCAN", "true")); on == "false" || on == "0" || on == "no" || on == "off" {
		slog.Info("virus scanning is switched off (SCAN_DOWNLOADS=false); idling")
		<-ctx.Done()
		return nil
	}
	w := &scan.Worker{
		Dir:      scan.Dir(env("SLYNK_SCAN_DIR", "/scan")),
		MediaDir: env("SLYNK_MEDIA_DIR", "/media"),
		DBDir:    env("SLYNK_CLAMAV_DB", "/var/lib/clamav"),
	}
	return w.Loop(ctx)
}
