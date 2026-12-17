package app

import (
	"context"
	"log/slog"
	"path"
	"strings"
	"time"
)

// qbtPrefs builds the qBittorrent settings Slynk enforces. qBittorrent ignores keys it doesn't know.
func (a *App) qbtPrefs() map[string]any {
	var excluded []string
	for _, e := range a.cfg.BlockedExtensions {
		excluded = append(excluded, "*."+e)
	}
	prefs := map[string]any{
		"save_path":                     path.Join(a.cfg.MediaDir, "downloads", "complete"),
		"temp_path_enabled":             true,
		"temp_path":                     path.Join(a.cfg.MediaDir, "downloads", "incomplete"),
		"auto_tmm_enabled":              true,
		"torrent_changed_tmm_enabled":   true,
		"save_path_changed_tmm_enabled": true,
		"category_changed_tmm_enabled":  true,

		"max_connec":              a.cfg.MaxConnections,
		"max_connec_per_torrent":  max(20, a.cfg.MaxConnections/4),
		"max_uploads":             8,
		"max_uploads_per_torrent": 4,
		"dl_limit":                a.cfg.DownloadLimitKiB * 1024,
		"up_limit":                a.cfg.UploadLimitKiB * 1024,
		"max_active_downloads":    a.cfg.MaxActiveDownloads,
		"max_active_torrents":     a.cfg.MaxActiveDownloads + 3,
		"max_active_uploads":      3,
		// No seeding: a torrent stops the moment it completes (ratio 0, seeding time 0, action "stop").
		// stopFinished in the supervisor backs this up for torrents that slip past it.
		"max_ratio_enabled":        true,
		"max_ratio":                0,
		"max_seeding_time_enabled": true,
		"max_seeding_time":         0,
		"max_ratio_act":            0,

		"excluded_file_names_enabled": true,
		"excluded_file_names":         strings.Join(excluded, "\n"),

		"autorun_enabled":                      false, // never run programs on completion
		"autorun_on_torrent_added_enabled":     false,
		"upnp":                                 false,
		"lsd":                                  false, // no use inside a VPN
		"bypass_local_auth":                    false,
		"bypass_auth_subnet_whitelist_enabled": false,
		"current_network_interface":            a.cfg.VPNInterface,
		"preallocate_all":                      false,
	}
	return prefs
}

// applyQBT pushes preferences and categories to qBittorrent.
func (a *App) applyQBT(ctx context.Context) error {
	if err := a.lib.EnsureDirs(); err != nil {
		slog.Warn("could not create media folders", "err", err)
	}
	for _, c := range a.cfg.Categories {
		if err := a.qb.EnsureCategory(ctx, c.Name, a.lib.CategoryDir(c.Name)); err != nil {
			return err
		}
	}
	return a.qb.SetPreferences(ctx, a.qbtPrefs())
}

// rebind makes qBittorrent reopen its sockets on the VPN interface after the tunnel is recreated.
func (a *App) rebind(ctx context.Context) {
	if err := a.qb.SetPreferences(ctx, map[string]any{"current_network_interface": ""}); err == nil {
		time.Sleep(500 * time.Millisecond)
	}
	if err := a.qb.SetPreferences(ctx, map[string]any{"current_network_interface": a.cfg.VPNInterface}); err != nil {
		slog.Warn("could not rebind qBittorrent to the VPN interface", "err", err)
	}
}
