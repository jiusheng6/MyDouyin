# MyTV (TVBox) guide

[Back to README](../../README.en.md) · [简体中文](../mytv-tvbox.md)

MyTV belongs to the Series & Movies mode group (`Cmd+4` / `Ctrl+4`, paired with MyRenren). It is a pure-Go TVBox client that runs TVBox ecosystem subscriptions and plays videos directly from your own OpenList (AList) or WebDAV drives. The floating left rail provides cross-mode **History** plus **Discover, Library, Drives, Live, and Mine**.

> [!IMPORTANT]
> MyTV ships with no built-in content or recommended sources. On first entry, open **Sources** (`片源管理`) to add your own TVBox subscriptions, network drives, or live playlists, and make sure you have the right to use them.

---

## Capabilities

| Module | Details |
| --- | --- |
| **TVBox subscription import** | Paste a subscription URL or raw JSON config. Supports FongMi encrypted configs and multi-repo subscriptions. Remote HTTP(S) subscription fetches negotiate `User-Agent: okhttp/3.15` first and fall back to the default browser UA on failure. Plays T4 API, CMS (`type 0 / 1`, JSON and XML), and plain JS (`type 3`) sites. A subscription is saved only after the entire config parses cleanly. |
| **alist-tvbox integration** | Add the `/t4/{token}` address from **System Config > T4 API** in the alist-tvbox admin panel. Aliyun, Quark, and 115 drives and plugin sources work with no extra engine. PG subscriptions (`/sub/pg`) contain mostly Android spider sites and work after installing the optional Android source engine below. |
| **OpenList and WebDAV drives** | Connect OpenList (AList, with password or token) or WebDAV (Synology, Jianguoyun, and standard servers). Browse folders, search by file name, and stream directly with automatic same-name `SRT / ASS` subtitle loading. |
| **Pure-Go MKV remuxing, multi-audio, and embedded subtitles** | Remuxes MKV streams to fMP4 in pure Go through the local proxy so OS hardware players decode them without codec packs. The built-in player detects multiple MKV audio tracks for in-player track switching without restarting playback and extracts embedded `UTF-8 / ASS / SSA / WEBVTT` text subtitles on the fly (`PGS / VOBSUB` bitmap subtitles and `DTS / TrueHD` audio tracks should be sent to an external player). |
| **Discover and parallel search** | Discover displays Douban trending lists by default, switching to TMDB lists and HD posters after entering a TMDB API key under **Settings > Per-mode > MyTV**. Search queries all sources in parallel with live progress and joins top-bar cross-source search and global history. |
| **Native playback, ad filtering, and 4K overseas match** | Decodes via AVFoundation (macOS) and Media Foundation (Windows). Supports multi-line switching (auto-advances when a line fails), speed control, intro/outro skip, m3u8 mid-roll ad filtering, external and online subtitle search (Simplified Chinese and English), and audio-only track playback without false no-picture errors. Selected titles offer one-click **4K overseas source** matching with automatic fallback. |
| **M3U and TXT live TV** | Import M3U or TXT live playlists and switch channels by group (M3U `group-title`) under **Live**. |
| **DLNA casting and external players** | Discovers LAN DLNA (UPnP) TVs and casts with a live casting status bar. Hand off playback to local external players configured under **Settings > General > External player** (supports auto-detection and one-click reset): IINA, mpv, Infuse, VLC, and Movist Pro on macOS; PotPlayer, mpv, VLC, and MPC-HC on Windows (including `winget` and non-system-drive installs). |
| **Drive QR sign-in** | Displays QR codes in-app when a drive spider requires login. For subscriptions with a config site, **Scan again** opens the drive's login page, destroys the WebView to release memory once closed, and replays automatically. |

---

## Optional Android source engine (type 3 spiders)

Standard T4 sites, CMS sites, drives, live TV, and **plain JS sites** need **no** extra engine. Install it only when a subscription has Android JAR, Python, PHP, or drpy sites (`type: 3`).

A plain JS site has `type: 3`, an `api` that is a `.js` / `.mjs` ES module, and no `jar` / `spider` field on the site or the subscription. The app's built-in JavaScript runtime runs it on desktop, web, Android, and iOS. Its script can reach public addresses and the server it came from, nothing else on your network. Only a local subscription file can load scripts from disk, from its own folder and the folders inside it. `drpy2.js` rules call functions that only the engine has, so they still need it.

To set up the Android source engine:

1. Click **One-click install** under **Settings > Per-mode > MyTV**, or click **Install Android source engine** on the source prompt banner.
2. The download bundles Java (about `110 MB` on macOS, `210 MB` on Windows with Python, Node, and PHP runtimes; Windows ARM64 falls back to x64 JRE via Prism if native ARM64 Java is absent).
3. The engine runs as a separate process based on the GPL-3.0 [xiugou-tv](https://github.com/qfw66/xiugou-tv), is not bundled inside MyDouyin, starts only when needed, and exits with the app (using `javaw.exe` on Windows with no console window). To build it yourself, run `./scripts/build-tvbox-engine.sh` and enter the local `.zip` path under **Manual setup**.
4. On Android TV, running `type: 3` spiders that need the engine requires pairing with either the desktop companion or the headless Docker companion (which pre-installs JRE 21; see [Android TV and Companion guide](android-tv-and-companion.md)).

---

## MyTV proxy routing

- **Blank overseas proxy**: Subscription and site APIs connect directly. Only TMDB requests follow the OS system proxy automatically.
- **Configured overseas proxy**: Subscription and site APIs use the overseas proxy. Video streams try a direct connection first so domestic CDNs do not reject them, falling back to the proxy on failure and caching that host for 30 minutes.
- **Local networks stay direct**: LAN, `.local`, and Tailscale (`100.64.0.0/10`) addresses always connect directly, leaving NAS drives untouched.
