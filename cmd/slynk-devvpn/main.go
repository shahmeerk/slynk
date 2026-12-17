// Command slynk-devvpn stands in for gluetun in the local development stack.
// It speaks the same control-server API, and (like gluetun) owns the network namespace that qBittorrent
// joins. It never opens a tunnel, so the dev stack makes no VPN or torrent connections.
package main

import (
	"fmt"
	"net/http"
	"os"
	"time"

	"slynk/internal/fakes"
)

func main() {
	if len(os.Args) > 1 && os.Args[1] == "healthcheck" {
		c := http.Client{Timeout: 2 * time.Second}
		resp, err := c.Get("http://127.0.0.1:8000/healthz")
		if err != nil || resp.StatusCode != 200 {
			os.Exit(1)
		}
		_ = resp.Body.Close()
		return
	}
	key := os.Getenv("GLUETUN_API_KEY")
	if key == "" {
		fmt.Fprintln(os.Stderr, "GLUETUN_API_KEY is required")
		os.Exit(1)
	}
	g := fakes.NewGluetun(key)
	g.ConnectDelay = 2 * time.Second
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("ok")) })
	mux.Handle("/", g)
	srv := &http.Server{Addr: ":8000", Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	fmt.Println("slynk-devvpn (fake gluetun) listening on :8000")
	if err := srv.ListenAndServe(); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}
