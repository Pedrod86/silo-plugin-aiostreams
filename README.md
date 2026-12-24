# AIOStreams for Silo

Search movies and shows inside Silo, pick a stream from your own [AIOStreams](https://github.com/Viren070/AIOStreams) setup, and play it. By Pedrod86.

## Install

1. Download `silo-plugin-aiostreams-linux-amd64.zip` (`arm64` for ARM servers).
2. In Silo: **Admin → Plugins → Upload Plugin**, and upload the zip.
3. In AIOStreams, open your configure page, save, and copy the install link (ends in `/manifest.json`).
4. Paste it into the plugin's **Settings**.
5. Open **AIOStreams** from Silo's menu.

## What you get

- Title search, plus your AIOStreams catalogs
- Season and episode picker
- Streams in the order AIOStreams sorts them
- Play in the browser (or the Omniplay app's own player), VLC, Infuse, M3U or copy link
- Choose who can use it: admins only until you add people

## Choosing who has access

Open **AIOStreams** as a Silo admin and press **Manage access**. Add people by their Silo username, or tick them once they have opened the plugin. Untick to remove access. Links someone has already copied keep working until they expire.

## Good to know

- Streams do **not** appear in Silo's libraries. Silo [rules out remote stream links](https://github.com/Silo-Server/silo-server/blob/main/docs/non-goals.md), including through plugins, so this is unofficial and a future Silo change could affect it.
- Video goes straight from the source to your device. Silo does not transcode it, so some MKV, HEVC or DTS files need VLC or Infuse.
- Your devices must be able to reach the stream links. If Silo is on HTTPS, AIOStreams should be too.
- Torrent-only results need a debrid service configured in AIOStreams.
- Stream links can contain your AIOStreams credentials, so only open access to everyone if you trust your users.
- Search uses Stremio's public Cinemeta service.
- Only use sources you have the right to watch.

## Build

```sh
make test
make package GOOS=linux GOARCH=amd64
```
