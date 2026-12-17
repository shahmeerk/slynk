// Package quality explains, from Jellyfin's stream info, how a title will look and sound on the player
// the owner watches on: resolution, HDR, the best audio track, and anything that will cost quality on the way.
package quality

import (
	"fmt"
	"strings"
)

// Players Slynk knows the playback limits of.
const (
	PlayerGeneric = "generic" // facts only, plus notes that hold for any player
	PlayerFireTV  = "firetv"  // Amazon Fire TV Stick 4K / 4K Max with the Jellyfin app
)

// Players lists the accepted SLYNK_PLAYER values.
var Players = []string{PlayerGeneric, PlayerFireTV}

// Stream is the part of a Jellyfin media stream that matters here.
type Stream struct {
	Type           string `json:"Type"` // Video, Audio, Subtitle
	Codec          string `json:"Codec"`
	Profile        string `json:"Profile"` // ffprobe's profile, e.g. "Dolby TrueHD + Dolby Atmos"
	DisplayTitle   string `json:"DisplayTitle"`
	Width          int    `json:"Width"`
	Height         int    `json:"Height"`
	VideoRangeType string `json:"VideoRangeType"` // SDR, HDR10, HDR10Plus, HLG, DOVI, DOVIWithHDR10, ...
	DvProfile      int    `json:"DvProfile"`
	Channels       int    `json:"Channels"`
	BitRate        int64  `json:"BitRate"`
	IsDefault      bool   `json:"IsDefault"`
}

// Note is one remark about playback. Level is "ok", "info" or "warn".
type Note struct {
	Level string `json:"level"`
	Text  string `json:"text"`
}

// Report is what the library shows for a title.
type Report struct {
	Badges []string `json:"badges"`
	Notes  []Note   `json:"notes,omitempty"`
}

// audio kinds, best first
type kind int

const (
	other kind = iota
	aac
	dd
	ddp
	dts
	truehd
	dtsHD
	atmosDDP
	dtsX
	atmosTrueHD
)

type track struct {
	kind  kind
	label string
	def   bool
}

func classify(s Stream) track {
	c := strings.ToLower(s.Codec)
	p := strings.ToLower(s.Profile + " " + s.DisplayTitle)
	ch := channels(s.Channels)
	t := track{def: s.IsDefault}
	switch {
	case c == "truehd" && strings.Contains(p, "atmos"):
		t.kind, t.label = atmosTrueHD, "Dolby Atmos (TrueHD)"
	case c == "eac3" && strings.Contains(p, "atmos"):
		t.kind, t.label = atmosDDP, "Dolby Atmos (DD+)"
	case c == "dts" && strings.Contains(p, "dts:x"):
		t.kind, t.label = dtsX, "DTS:X"
	case c == "truehd":
		t.kind, t.label = truehd, "Dolby TrueHD "+ch
	case c == "dts" && strings.Contains(p, "dts-hd"):
		t.kind, t.label = dtsHD, "DTS-HD "+ch
	case c == "dts":
		t.kind, t.label = dts, "DTS "+ch
	case c == "eac3":
		t.kind, t.label = ddp, "Dolby Digital+ "+ch
	case c == "ac3":
		t.kind, t.label = dd, "Dolby Digital "+ch
	case c == "aac":
		t.kind, t.label = aac, "AAC "+ch
	default:
		t.kind, t.label = other, strings.TrimSpace(strings.ToUpper(c)+" "+ch)
	}
	t.label = strings.TrimSpace(t.label)
	return t
}

func channels(n int) string {
	switch {
	case n >= 8:
		return "7.1"
	case n >= 6:
		return "5.1"
	case n == 2:
		return "stereo"
	case n == 1:
		return "mono"
	}
	return ""
}

func isDTS(k kind) bool    { return k == dts || k == dtsHD || k == dtsX }
func isTrueHD(k kind) bool { return k == truehd || k == atmosTrueHD }

// Assess builds the report for one title's streams on the given player.
func Assess(streams []Stream, player string) *Report {
	r := &Report{}
	var video *Stream
	var tracks []track
	for i := range streams {
		switch streams[i].Type {
		case "Video":
			if video == nil {
				video = &streams[i]
			}
		case "Audio":
			tracks = append(tracks, classify(streams[i]))
		}
	}
	if video == nil && len(tracks) == 0 {
		return nil
	}

	if video != nil {
		if res := resolution(video.Width, video.Height); res != "" {
			r.Badges = append(r.Badges, res)
		}
		if hdr := hdrName(video.VideoRangeType); hdr != "" {
			r.Badges = append(r.Badges, hdr)
		}
	}
	var best, def *track
	for i := range tracks {
		if best == nil || tracks[i].kind > best.kind {
			best = &tracks[i]
		}
		if def == nil && tracks[i].def {
			def = &tracks[i]
		}
	}
	if def == nil && len(tracks) > 0 {
		def = &tracks[0] // players start on the first track when none is marked default
	}
	if best != nil {
		r.Badges = append(r.Badges, best.label)
	}

	if player == PlayerFireTV && def != nil {
		r.Notes = append(r.Notes, fireTVAudio(*def, tracks)...)
	}
	if video != nil {
		if video.DvProfile == 7 || strings.Contains(video.VideoRangeType, "WithEL") {
			r.Notes = append(r.Notes, Note{"info", "Dolby Vision profile 7 (from UHD discs): most players, Fire TV included, show it as HDR10 instead."})
		}
		if mbps := video.BitRate / 1_000_000; mbps >= 80 {
			r.Notes = append(r.Notes, Note{"info", fmt.Sprintf("Very high bitrate (%d Mb/s): give the player strong 5 GHz Wi-Fi or a wired link, or it may buffer.", mbps)})
		}
	}
	return r
}

// fireTVAudio says what happens to the audio on a Fire TV Stick with the Jellyfin app, sending sound to the TV over HDMI
// (and on to a sound system over eARC). Dolby Digital Plus, including Atmos, passes through; lossless TrueHD and any
// DTS are often converted by the app, and DTS can't pass through TVs that don't list it (LG's 2025 models, for one).
func fireTVAudio(def track, tracks []track) []Note {
	has := func(k kind) bool {
		for _, t := range tracks {
			if t.kind == k {
				return true
			}
		}
		return false
	}
	switch {
	case def.kind == atmosDDP:
		return []Note{{"ok", "Dolby Atmos plays untouched on Fire TV."}}
	case (isTrueHD(def.kind) || isDTS(def.kind)) && has(atmosDDP):
		return []Note{{"warn", "The default audio track is " + def.label + ", which Fire TV may convert. Pick the Dolby Atmos (DD+) track in the player to keep Atmos."}}
	case def.kind == atmosTrueHD:
		return []Note{{"warn", "Atmos here is lossless TrueHD. The Fire TV Jellyfin app may convert it to 5.1 without Atmos. A release with a Dolby Digital Plus Atmos track keeps it."}}
	case isDTS(def.kind) && (has(ddp) || has(dd)):
		return []Note{{"warn", "The default audio track is DTS, which usually gets converted. Pick the Dolby track in the player instead."}}
	case def.kind == dtsX:
		return []Note{{"warn", "DTS:X gets converted to plain surround on this setup, so the height channels are lost."}}
	case isDTS(def.kind):
		return []Note{{"info", "DTS gets converted to Dolby or PCM surround on the way. You keep the channels."}}
	case def.kind == truehd:
		return []Note{{"info", "TrueHD may be converted to Dolby surround by the Fire TV app. You keep the channels."}}
	case def.kind == ddp || def.kind == dd:
		return []Note{{"ok", "Dolby surround plays untouched on Fire TV."}}
	}
	return nil
}

func resolution(w, h int) string {
	switch {
	case w >= 3200 || h >= 1800:
		return "4K"
	case w >= 1800 || h >= 1000:
		return "1080p"
	case w >= 1200 || h >= 700:
		return "720p"
	case w > 0:
		return "SD"
	}
	return ""
}

func hdrName(rangeType string) string {
	switch {
	case strings.HasPrefix(rangeType, "DOVI") && rangeType != "DOVIInvalid":
		return "Dolby Vision"
	case rangeType == "HDR10Plus":
		return "HDR10+"
	case rangeType == "HDR10":
		return "HDR10"
	case rangeType == "HLG":
		return "HLG"
	}
	return ""
}
