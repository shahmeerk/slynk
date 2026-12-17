package app

import (
	"context"
	"sync"
	"time"

	"slynk/internal/media"
	"slynk/internal/qbt"
	"slynk/internal/vpn"
)

// TorrentView is one row in Downloads.
type TorrentView struct {
	Hash       string  `json:"hash"`
	Name       string  `json:"name"`
	Category   string  `json:"category"`
	Status     string  `json:"status"`
	Progress   float64 `json:"progress"`
	Size       int64   `json:"size"`
	Downloaded int64   `json:"downloaded"`
	Uploaded   int64   `json:"uploaded"` // total sent to other peers
	DLSpeed    int64   `json:"dlSpeed"`
	UPSpeed    int64   `json:"upSpeed"`
	ETA        int64   `json:"eta"` // seconds, -1 when unknown
	Peers      int     `json:"peers"`
	Added      int64   `json:"added"`
	Paused     bool    `json:"paused"`
	Done       bool    `json:"done"`
}

// DiskView is the free space summary with its guard level.
type DiskView struct {
	Free      uint64 `json:"free"`
	Total     uint64 `json:"total"`
	Level     string `json:"level"` // ok | low | critical
	WarnBytes int64  `json:"warnBytes"`
	MinBytes  int64  `json:"minBytes"`
	Paused    int    `json:"autoPaused"` // downloads paused by the guard since start
}

// Service is the health of one connected service.
type Service struct {
	OK      bool   `json:"ok"`
	Version string `json:"version,omitempty"`
	Error   string `json:"error,omitempty"`
}

// State is everything the UI polls for.
type State struct {
	VPN        vpn.View      `json:"vpn"`
	Torrents   []TorrentView `json:"torrents"`
	DLSpeed    int64         `json:"dlSpeed"`
	UPSpeed    int64         `json:"upSpeed"`
	Disk       DiskView      `json:"disk"`
	QBT        Service       `json:"qbittorrent"`
	Jellyfin   JellyfinView  `json:"jellyfin"`
	Categories []string      `json:"categories"`
	BlockedExt []string      `json:"blockedExtensions"`
}

// JellyfinView describes the Jellyfin link.
type JellyfinView struct {
	OK         bool   `json:"ok"`
	Configured bool   `json:"configured"`
	URL        string `json:"url"`
	Error      string `json:"error,omitempty"`
}

type stateCache struct {
	mu   sync.Mutex
	at   time.Time
	data State
}

const stateTTL = 1500 * time.Millisecond

// State gathers a snapshot, reusing a recent one so several open tabs don't multiply upstream calls.
func (a *App) State(ctx context.Context) State {
	a.sc.mu.Lock()
	defer a.sc.mu.Unlock()
	if time.Since(a.sc.at) < stateTTL {
		return a.sc.data
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()

	var (
		wg       sync.WaitGroup
		view     vpn.View
		tors     []qbt.Torrent
		tErr     error
		xfer     qbt.Transfer
		ver      string
		jfErr    error
		jfHealth bool
	)
	wg.Add(3)
	go func() { defer wg.Done(); view = a.vpn.View(ctx) }()
	go func() {
		defer wg.Done()
		if tors, tErr = a.qb.Torrents(ctx); tErr == nil {
			xfer, _ = a.qb.TransferInfo(ctx)
			ver, _ = a.qb.Version(ctx)
		}
	}()
	go func() { defer wg.Done(); jfErr = a.jf.Health(ctx); jfHealth = jfErr == nil }()
	wg.Wait()

	s := State{VPN: view, Torrents: []TorrentView{}, DLSpeed: xfer.DLSpeed, UPSpeed: xfer.UPSpeed, Categories: []string{}, BlockedExt: a.cfg.BlockedExtensions}
	for _, c := range a.cfg.Categories {
		s.Categories = append(s.Categories, c.Name)
	}
	if tErr != nil {
		s.QBT = Service{Error: friendlyQBT(tErr)}
	} else {
		s.QBT = Service{OK: true, Version: ver}
		for _, t := range tors {
			s.Torrents = append(s.Torrents, toView(t))
		}
	}
	s.Jellyfin = JellyfinView{OK: jfHealth, Configured: a.jf.Configured(), URL: a.cfg.JellyfinPublicURL}
	if jfErr != nil {
		s.Jellyfin.Error = "Jellyfin isn't answering yet."
	}
	s.Disk = a.diskView()
	a.sc.data, a.sc.at = s, time.Now()
	return s
}

func (a *App) diskView() DiskView {
	d := DiskView{WarnBytes: a.cfg.DiskWarnBytes, MinBytes: a.cfg.DiskMinBytes, Level: "ok", Paused: int(a.diskPaused.Load())}
	u, err := media.DiskUsage(a.cfg.MediaDir)
	if err != nil {
		return d
	}
	d.Free, d.Total = u.Free, u.Total
	switch {
	case int64(u.Free) < a.cfg.DiskMinBytes:
		d.Level = "critical"
	case int64(u.Free) < a.cfg.DiskWarnBytes:
		d.Level = "low"
	}
	return d
}

func toView(t qbt.Torrent) TorrentView {
	st := qbt.Simplify(t.State, t.Progress)
	eta := t.ETA
	if eta < 0 || eta >= 8640000 {
		eta = -1
	}
	size := t.Size
	if size == 0 {
		size = t.TotalSize
	}
	return TorrentView{
		Hash: t.Hash, Name: t.Name, Category: t.Category, Status: string(st), Progress: t.Progress,
		Size: size, Downloaded: t.Downloaded, Uploaded: t.Uploaded, DLSpeed: t.DLSpeed, UPSpeed: t.UPSpeed, ETA: eta,
		Peers: t.NumSeeds + t.NumLeechs, Added: t.AddedOn, Paused: st == qbt.StatusPaused, Done: t.Progress >= 1,
	}
}
