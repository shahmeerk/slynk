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

- **Direct play is best.** MP4 or MKV with H.264 video and AAC or AC3 audio plays on nearly every TV with zero server work. Pick those when you have a choice.
- If a title needs transcoding, a small server can only do one at a time. The stack is tuned for one concurrent transcode.
- If a file stutters, try the TV app's *Playback → Prefer direct play* setting, or a lower quality in the player.
- Subtitles in image formats (PGS) force transcoding on many TVs. Prefer SRT.
- **Hardware transcoding** helps weak CPUs: see [install.md](install.md#optional-extras).

## Safety on the TV side

Anyone on the same network who can reach Jellyfin can try to sign in, so use a strong Jellyfin password. Jellyfin only sees the library read-only: it can't touch downloads or settings.
