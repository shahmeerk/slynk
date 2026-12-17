# Watching on your TV

Slynk puts the files in a Jellyfin library. Your TV just needs the Jellyfin app and the address of your server.

## 1. Find the address

It's whatever you set as `JELLYFIN_PUBLIC_URL`, for example `http://my-server:8096`. The TV must be able to reach that address:

- **Same home network:** bind Jellyfin to the machine's LAN address (`JELLYFIN_BIND=192.168.x.x`) and use that IP on the TV. Give the machine a fixed address in your router.
- **Different place:** put the TV on your [Tailscale](https://tailscale.com) network (Android TV, Apple TV and Fire TV have apps) and use the Tailscale address.

## 2. Install the Jellyfin app

| TV | App |
|---|---|
| Android TV / Google TV / Chromecast with Google TV | Jellyfin (Play Store) |
| Amazon Fire TV | Jellyfin (Amazon Appstore) |
| LG (webOS) | Jellyfin (LG Content Store) |
| Samsung (Tizen) | Jellyfin for Tizen, installed through the Samsung store or sideloaded (see the Jellyfin docs) |
| Apple TV | Swiftfin or Infuse |
| Roku | Jellyfin (Roku Channel Store) |
| Anything with a browser | open the server address directly |

Open it, choose **Add server**, type the address, and sign in with the Jellyfin user you created. Your Movies, TV and Other libraries appear.

## 3. From the panel

In **Library**, each item has **Watch on TV**: it opens that title in Jellyfin. On a phone, that's a quick way to find something and then cast or continue on the TV.

## Smooth playback

- **Direct play is best:** the file plays untouched with zero server work. See [Best picture and sound](#best-picture-and-sound-4k-hdr-dolby-vision-atmos) below.
- If a title needs transcoding, a small server can only do one at a time. The stack is tuned for one concurrent transcode.
- If a file stutters, try the TV app's *Playback → Prefer direct play* setting, or a lower quality in the player.
- Subtitles in image formats (PGS) force transcoding on many TVs. Prefer SRT.
- **Hardware transcoding** helps weak CPUs: see [install.md](install.md#optional-extras).

## Best picture and sound (4K, HDR, Dolby Vision, Atmos)

Slynk and Jellyfin never lower the quality of a file by themselves. qBittorrent saves the exact file, and Jellyfin sends it untouched (**direct play**) whenever the player can handle it. Quality is lost only when the player *can't* handle something and Jellyfin has to convert it. A small server can convert audio easily, but it can't convert 4K video at all, so for 4K, direct play is the only way.

**See it in the panel.** Each title in **Library** shows its resolution, HDR type and best audio track, for example `4K · Dolby Vision · Dolby Atmos (DD+)`. Set `PLAYER` in `.env` to what you watch on, and each title also gets a note saying whether it plays untouched or what will be converted. Today `firetv` is the only player with notes.

### What reaches your sound system

The Jellyfin app on a Fire TV Stick 4K or 4K Max, sending sound over HDMI to the TV and on to a sound system over eARC:

| Audio track | Result |
|---|---|
| Dolby Digital Plus **with Atmos** (common on streaming-sourced files) | ✅ Atmos, untouched |
| Dolby Digital / Dolby Digital Plus 5.1 or 7.1 | ✅ untouched |
| Dolby TrueHD **with Atmos** (common on disc-sourced files) | ⚠️ the app often converts it to 5.1 and **Atmos is lost** |
| DTS, DTS-HD MA | ⚠️ converted to surround; you keep the channels |
| DTS:X | ⚠️ converted; the height channels are lost |

Many files carry more than one audio track. When a title has a Dolby Digital Plus Atmos track but plays something else first, the panel says so. Pick that track in the player's audio menu.

The panel's notes on Fire TV come from public reports, not Amazon documentation, and app updates change things. If your sound system shows "Dolby Atmos" on its display, it's working.

**Lossless TrueHD Atmos** can be passed through on a Fire TV Stick 4K Max (2nd generation) by **Kodi** with the *Jellyfin for Kodi* add-on, according to user reports. Test one file before relying on it. **DTS** can't reach a sound system through TVs that don't support it, whatever the player. LG's 2025 TVs (such as the C5) have no DTS at all, so DTS is always converted on those.

### Picture

- **4K, HDR10, HDR10+ and Dolby Vision** (profiles 5 and 8) play untouched on a Fire TV Stick 4K / 4K Max.
- **Dolby Vision profile 7** (from UHD discs) plays as HDR10 on Fire TV and most other players. The panel flags these.
- The basic **Fire TV Stick (HD) and Fire TV Stick Lite are 1080p only**. 4K needs a Fire TV Stick 4K, 4K Max or Fire TV Cube.

### Fire TV Stick + TV + sound system checklist

**On the TV** (menu names from LG webOS; other brands are similar):

1. Plug the Fire TV Stick into any HDMI port, and the sound system into the TV's **eARC** HDMI port.
2. Switch on **HDMI Ultra HD Deep Colour** for the Fire TV's HDMI port. Without it, the TV can't get 4K HDR.
3. **Sound → Sound Out:** HDMI (eARC) device. **Advanced settings:** Digital Sound Output **Pass Through** and **eARC Support On**.

**On the Fire TV Stick:**

4. **Display & Sounds → Display:** Video Resolution **Auto**, **Match Original Frame Rate On** (films play at 24 fps without judder) and Dynamic Range **Adaptive** (HDR only when the film is HDR).
5. **Display & Sounds → Audio:** Surround Sound **Best Available**.

**In the Jellyfin app on the Fire TV Stick (Settings → Playback):**

6. Set the maximum streaming bitrate to the **highest** value. A low limit is the most common reason a 4K file gets converted for no good reason.
7. Audio output: **Direct**, not stereo downmix. If there's an option to bitstream Dolby (AC3/E-AC3), switch it on. Leave the DTS and TrueHD bitstream options off unless you've tested them, because a wrong setting gives silence.
8. If the app offers refresh-rate switching, switch it on.

**Network:** high-quality 4K files can peak at 60–100 Mb/s. Put the Fire TV Stick on strong 5 GHz Wi-Fi (the 4K Max supports Wi-Fi 6/6E), and wire the server to the router if you can. If a 4K file buffers but 1080p doesn't, the network is the bottleneck.

**Check it's working:** while a film plays, open the Jellyfin dashboard on the server: **Dashboard → Activity / Active devices**. It should say **Direct playing**. "Transcoding" with a reason (for example "audio codec not supported") tells you exactly what was converted.

## Safety on the TV side

Anyone on the same network who can reach Jellyfin can try to sign in, so use a strong Jellyfin password. Jellyfin only sees the library read-only: it can't touch downloads or settings.
