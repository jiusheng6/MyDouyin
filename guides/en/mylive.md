# Multi-Live Hub (MyLive) guide

[Back to README](../../README.en.md) · [简体中文](../mylive.md)

MyLive occupies the Multi-Live mode group (`Cmd+5` on macOS, `Ctrl+5` on Windows / Linux). It combines **Huya Live**, **Douyu Live**, **bilibili Live**, **Douyin Live**, **PandaLive**, and **Twitch** in one native hardware-decoded workspace for single-stream focus or multi-pane viewing.

---

## Capabilities

| Module | Details |
| --- | --- |
| **Live streams on six platforms** | Built-in pure-Go Huya stream resolver and danmaku, pure-Go `goja` Douyu stream extraction and STT danmaku (with commercial CDN preference and TLS compatibility), bilibili and Douyin streams with WebSocket danmaku, and live playback with read-only chat for PandaLive and Twitch. |
| **Five layouts, quick swap, and dual-monitor pop-out** | Top bar switches among `1x1` (single), `1x2` (left/right), `2x1` (top/bottom), `1+2` (main + 2 side), and `2x2` (quad-view). Double-click any cell to zoom or enter web fullscreen, swap any secondary cell with `#1` main stage without rebuffering, drag MyLive into the side split pane, or pop it out into an independent secondary window for a second monitor. |
| **Search and custom groups** | Left sidebar manages followed streamers across all six platforms, polling live status every 90 seconds and pinning online rooms at the top. Supports custom groups (such as Esports, Console, Outdoor), parallel search, and direct room ID or URL playback. |
| **Per-pane controls and 300% volume gain** | The top bar stays clean with layout and global mute only. Each pane has its own auto-hiding player bar (fades after 2.5 seconds) with line/quality switching, contain/cover fit, per-cell danmaku toggle and size/opacity controls, independent mute and `0%–300%` volume gain (mouse-wheel adjustable, one-click `100%` reset, with the default `-6 dB` attenuation removed), right-click context menu, and a live chat drawer supporting pinned highlighted messages. |
| **Floating PiP cycling** | Picture-in-picture mode lets you cycle across all currently playing live cells using the scroll wheel or `Up` / `Down`. |
| **Platform sign-in and session reuse** | Public streams play without sign-in. For highest-bitrate sources or room chat, MyLive supports direct native Huya QR login, Douyu QR or cookie login, and automatic reuse of local bilibili and Douyin sessions. The desktop app supports signing in through PandaLive’s website. |

---

## Using PandaLive

1. Select **PandaLive** in the MyLive sidebar. In an empty single pane, click a preview to watch. Closing the stream brings the previews back. You can also search by nickname, broadcaster ID or stream title.
2. Paste `https://www.pandalive.co.kr/play/USER_ID` or enter `pandalive:USER_ID` to open a room. Older links with `/live/play/USER_ID` work too. Select **+** beside a search result to follow it locally.
3. Public streams work as a guest. To sign in on desktop, select **PandaLive**, open the account menu at the top right, choose **로그인** on the [PandaLive website](https://www.pandalive.co.kr/), and complete any verification the website requests. Select **Signed in** above the page to confirm. Use the same account menu to sign out.
4. Once signed in, select **Following** to see **Site follows**, including offline broadcasters. Use the refresh and page controls to browse the list. **Local subs** shows rooms added with **+** in MyLive and works even when signed out. Local changes leave your PandaLive follows untouched.
5. Once PandaLive confirms age verification, **19+ only** is selected by default for recommendations and search results. A red **19+** badge shows the site's rating for that broadcast. Choose **Recommended** to browse all available rooms.
6. Playback starts at the highest available resolution. Use the quality menu in the player's title bar to choose a resolution or automatic playback. In fullscreen or narrow panes, use the controls at the bottom. If the stream offers no quality list, you can retry detection.
7. Select a playing pane and press **X** to open the chat sidebar. The global danmaku switch controls scrolling comments over the video. PandaLive chat is read-only.

On Windows, **Remember on this PC** is selected by default. MyLive encrypts the confirmed session with DPAPI for the current Windows user and checks it with PandaLive on the next launch. Retry from Accounts after a network outage. Signing out clears the saved session. Sign in again when it expires. For portable updates, keep the `data` folder and `portable.flag` beside the executable. On a shared PC you can uncheck the option before signing in.

On other desktop systems the session lasts until you sign out or quit the app. Phones and TVs use guest access. PandaLive determines viewing permissions. Paid and password-protected rooms are unsupported. If the connection fails, check the overseas proxy in Settings.

## MyLive shortcuts

| Action | Default shortcut |
| --- | --- |
| Solo audio on pane 1 / 2 / 3 / 4 (mutes other panes; press again to restore) | `1` / `2` / `3` / `4` |
| Mute or unmute active pane | `M` |
| Reconnect active pane stream | `R` |
| Cycle active pane focus | `Tab` |
| Refresh live status for all followed streamers | `F5` |

> [!NOTE]
> MyLive subscriptions and platform cookies save locally in `live-follows.json`, `huya-cookies.json`, and `douyu-cookies.json`. Android TV also includes MyLive mode and accepts room IDs or URLs via the phone scan helper.
