# YouTube (MyYouTube) and Renren Video (MyRenren) guide

[Back to README](../../README.en.md) · [简体中文](../youtube-renren.md)

MyYouTube belongs to the Video Community group (`Cmd+3` / `Ctrl+3`, paired with MyBili). MyRenren belongs to the Series & Movies group (`Cmd+4` / `Ctrl+4`, paired with MyTV).

---

## MyYouTube mode

The floating left rail provides five entries: **Home, Explore, Subscriptions, Live, and Mine**.

### Sign-in and account management

Select **Sign in** at the top right to open **Web sign-in**. **Account sync is optional.** If you want both features, set up sync first. Once signed in, select your avatar to see your sync account, web playback account and membership status in the **YouTube account** panel.

- To sync Home recommendations, subscriptions, history, Watch Later and likes, choose **Account sync** or select **Set up sync** in the panel. Select **Sign in with browser** or scan the QR code with your phone. After adding or switching sync accounts, confirm the web playback account again if prompted.
- To use your web account for playback, select **Open YouTube** on the **Web sign-in** tab or in the account panel. Sign in with Google, return to YouTube, check your account and membership, then select **Use this web account**. The current video reloads at the same position. To change accounts, select **Switch web account** and confirm the new account the same way.

When you restart with the same app data, the app remembers your web playback choice and checks your sign-in again. Google determines when your session expires. **Enabled** means you chose web playback. After a connection issue, select **Check again** to check the existing session. **Unconfirmed** means YouTube has yet to confirm your membership. Select **Verify again** if the prompt persists.

**Session unavailable** means the app could not read the local web session. **No sign-in status** means YouTube did not return a clear answer. In either case, try **Check again** before signing out. If the problem persists, select **Verify on YouTube**. This opens the YouTube account page and turns off web playback while keeping your web sign-in. Confirm your account and select **Use this web account** to resume web playback.

**Before updating or moving the portable app**, quit the app and keep `portable.flag` and the entire `data/` folder beside the app. Include `data/cache/`, which holds web sign-in data.

| Account panel action | Effect |
| --- | --- |
| **Sign out of sync** | Signing out of the only sync account keeps web playback enabled. If another saved sync account takes over, confirm the web account again. |
| **Turn off web playback** | Returns to guest playback and keeps your local web sign-in and account sync intact. |
| **Sign out of YouTube web** | Confirm to turn off web playback and clear the YouTube web sign-in in this app only. Account sync and sign-ins on other Google sites stay intact. |

### Capabilities

| Module | Details |
| --- | --- |
| **YouTube on demand** | The built-in Go SABR client selects AV1 or H.264 using your quality preference and device capabilities. Windows x64 uses bundled libmpv when available, with Media Foundation as an option. macOS uses AVFoundation. No separate Node, Deno, yt-dlp, or FFmpeg installation is required. The WebView used for authorization and signing closes after three idle minutes. |
| **Playback identity and delays** | The bar chart shows which session opened this video. The app displays Premium only when the website explicitly confirms it. “Premium unverified” means the response provided insufficient information. A countdown shows when the server asked the player to retry. The delay alone cannot identify an ad or an expired membership. |
| **Playback stats** | Select the bar chart in the playback controls to view the active engine, resolution, codec, startup time, dropped frames, recent media download rate and estimated seconds buffered ahead. Unavailable values appear as “—”. The four-second download average can fall to zero when the buffer fills. |
| **Buffering and seeking** | On Windows, embedded libmpv targets 30 seconds of read-ahead for YouTube SABR video on demand, with up to 128 MiB ahead and 32 MiB behind. Playback can start as soon as the first frame is ready. Seeking reuses cached data and cancels unneeded speculative downloads. |
| **Multi-language audio track switcher** | Selects the video's original audio language by default so auto-dubbing does not replace original speech. Use the **Audio track** selector on the player control bar to switch across available dubbed tracks anytime. |
| **Bilingual subtitles and watch drawer** | Fetches multilingual captions with translation support, letting you toggle **Bilingual (Original + Chinese) / Translation Only / Off** in the player menu. Videos without native captions can use the global AI subtitles pipeline. The right drawer combines nested comments, clickable video chapters, and related videos. |
| **Home, Explore, channels, and direct URLs** | Browse personalized Home, Explore topics (Music, News, Courses, Sports, Live), Subscriptions, Live, and Mine (History, Watch Later, Liked). Search supports suggestions as well as pasting a YouTube URL or video ID directly; open any channel page to browse uploads and subscribe. |
| **Overseas proxy and live platform notes** | Shares the overseas proxy setting with MyTikTok (auto-detects OS system proxy when blank, or manual `http://` / `socks5://`) without affecting domestic modes. YouTube Live plays natively on macOS; on Windows, SABR live streams are not yet supported and prompt to open in a browser. |

---

## MyRenren mode

The floating left rail provides cross-mode **History** plus **Home, Categories, Rankings, and Mine** for US, Korean, and Japanese series, movies, and anime via a pure-Go client and native OS hardware decoding.

### Capabilities

| Module | Details |
| --- | --- |
| **Home channels and poster shelves** | Horizontal channel navigation covers Featured, US, Korean, Japanese dramas, movies, and anime, paired with a hero banner strip and 2:3 vertical poster shelves displaying ratings, corner badges, and episode status tags. |
| **Multi-row filters and two-level rankings** | **Categories** offers multi-row filter pills for type, area, year, genre, and sort order with one-click reset. **Rankings** switches across top-level boards and sub-boards in two-column wide cards showing rank medals, ratings, and synopses. |
| **Cross-source search and hot search** | Top search integrates shared recent searches (single-item delete and clear all), cross-source search, debounced suggestions, and Renren hot search to jump straight into playback or results. |
| **Native playback and Alibaba Cloud CDN failover** | Pure-Go client prefers direct Alibaba Cloud CDN routes with automatic backup failover. Supports multi-season and grouped episode switching, auto-advance, quality selection (`SD / HD / 4K`), VIP pre-roll auto-skip, trailer fallback for web-restricted titles, `0.5x–2x` playback speed, theater mode, and fullscreen. |
| **Four-tab player drawer** | Right-hand drawer integrates **Episodes**, **Comments** (hot/latest sort with expandable nested replies), **Danmaku** (All and Curated toggle with clickable timestamps and live overlay), and **Related** titles. |
| **Public browsing and zero-copy sign-in** | Browse and play public episodes without signing in. For HD streams or cloud sync, sign in inside the app via **SMS verification code (with built-in Shumei slider captcha)**, **Android App QR scan**, or **automatic in-app WebView login** with no manual token copy-paste. Sessions persist in `renren-session.json` (`0600` permissions), syncing cloud watch history and favorites under **Mine**. Connects directly as a domestic mode. |
