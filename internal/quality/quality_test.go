package quality

import (
	"reflect"
	"strings"
	"testing"
)

// Streams as Jellyfin reports them (Profile is ffprobe's profile name).
var (
	uhdHDR10 = Stream{Type: "Video", Codec: "hevc", Width: 3840, Height: 2160, VideoRangeType: "HDR10", BitRate: 40_000_000}
	uhdDV7   = Stream{Type: "Video", Codec: "hevc", Width: 3840, Height: 2160, VideoRangeType: "DOVIWithHDR10", DvProfile: 7, BitRate: 85_000_000}
	hdSDR    = Stream{Type: "Video", Codec: "h264", Width: 1920, Height: 800, VideoRangeType: "SDR"}

	thdAtmos = Stream{Type: "Audio", Codec: "truehd", Profile: "Dolby TrueHD + Dolby Atmos", Channels: 8, IsDefault: true}
	ddpAtmos = Stream{Type: "Audio", Codec: "eac3", Profile: "Dolby Digital Plus + Dolby Atmos", Channels: 6}
	dtsXMA   = Stream{Type: "Audio", Codec: "dts", Profile: "DTS-HD MA + DTS:X", Channels: 8, IsDefault: true}
	dtsMA    = Stream{Type: "Audio", Codec: "dts", Profile: "DTS-HD MA", Channels: 6, IsDefault: true}
	ac3      = Stream{Type: "Audio", Codec: "ac3", Channels: 6}
)

func TestBadges(t *testing.T) {
	for _, tc := range []struct {
		name    string
		streams []Stream
		want    []string
	}{
		{"4K HDR10 with TrueHD Atmos", []Stream{uhdHDR10, thdAtmos, ac3}, []string{"4K", "HDR10", "Dolby Atmos (TrueHD)"}},
		{"Dolby Vision with DTS:X", []Stream{uhdDV7, dtsXMA}, []string{"4K", "Dolby Vision", "DTS:X"}},
		{"best track wins over the default", []Stream{hdSDR, {Type: "Audio", Codec: "aac", Channels: 2, IsDefault: true}, ddpAtmos}, []string{"1080p", "Dolby Atmos (DD+)"}},
		{"plain codecs", []Stream{hdSDR, dtsMA}, []string{"1080p", "DTS-HD 5.1"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := Assess(tc.streams, PlayerGeneric)
			if !reflect.DeepEqual(got.Badges, tc.want) {
				t.Fatalf("badges = %q, want %q", got.Badges, tc.want)
			}
		})
	}
}

func TestNoStreamsNoReport(t *testing.T) {
	if r := Assess(nil, PlayerFireTV); r != nil {
		t.Fatalf("want nil report, got %+v", r)
	}
}

func TestGenericHasNoPlayerAdvice(t *testing.T) {
	r := Assess([]Stream{uhdHDR10, thdAtmos}, PlayerGeneric)
	if len(r.Notes) != 0 {
		t.Fatalf("generic player should give no audio advice, got %+v", r.Notes)
	}
}

func TestFireTVAudio(t *testing.T) {
	notDefault := func(s Stream) Stream { s.IsDefault = false; return s }
	asDefault := func(s Stream) Stream { s.IsDefault = true; return s }
	for _, tc := range []struct {
		name    string
		streams []Stream
		level   string
		mention string
	}{
		{"DD+ Atmos plays untouched", []Stream{uhdHDR10, asDefault(ddpAtmos)}, "ok", "untouched"},
		{"TrueHD default but a DD+ Atmos track exists", []Stream{uhdHDR10, thdAtmos, ddpAtmos}, "warn", "Pick the Dolby Atmos (DD+) track"},
		{"only TrueHD Atmos", []Stream{uhdHDR10, thdAtmos, ac3}, "warn", "without Atmos"},
		{"DTS default with a Dolby track", []Stream{hdSDR, dtsMA, ac3}, "warn", "Pick the Dolby track"},
		{"DTS:X only", []Stream{uhdHDR10, dtsXMA}, "warn", "height channels are lost"},
		{"plain DTS only", []Stream{hdSDR, dtsMA}, "info", "keep the channels"},
		{"no default flag: first track counts", []Stream{hdSDR, notDefault(thdAtmos), ddpAtmos}, "warn", "Pick the Dolby Atmos (DD+) track"},
		{"Dolby Digital", []Stream{hdSDR, asDefault(ac3)}, "ok", "untouched"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := Assess(tc.streams, PlayerFireTV)
			if len(r.Notes) == 0 {
				t.Fatal("no notes")
			}
			n := r.Notes[0]
			if n.Level != tc.level || !strings.Contains(n.Text, tc.mention) {
				t.Fatalf("note = %+v, want level %q mentioning %q", n, tc.level, tc.mention)
			}
		})
	}
}

func TestVideoNotes(t *testing.T) {
	r := Assess([]Stream{uhdDV7, asDefaultDDP()}, PlayerFireTV)
	var texts []string
	for _, n := range r.Notes {
		texts = append(texts, n.Text)
	}
	all := strings.Join(texts, " | ")
	for _, want := range []string{"profile 7", "85 Mb/s"} {
		if !strings.Contains(all, want) {
			t.Errorf("notes %q should mention %q", all, want)
		}
	}
}

func asDefaultDDP() Stream { s := ddpAtmos; s.IsDefault = true; return s }
