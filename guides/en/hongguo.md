# Hongguo Short Dramas (MyHongguo) guide

[Back to README](../../README.en.md) · [简体中文](../hongguo.md)

MyHongguo occupies the Hongguo Short Dramas mode group (`Cmd+2` on macOS, `Ctrl+2` on Windows / Linux). It runs natively on macOS and Windows with no login and no Android emulator, delivering live-action short dramas and animated dramas with real-time CENC decryption, danmaku, comments, and local episode resume.

<div align="center">

<img src="../../docs/screenshots/hongguo-orbit.webp" width="880" alt="MyHongguo Dual-Wing Orbit home screen showing Porcelain Light live-action wing and Pure Black animated drama wing">

<br>

<table>
  <tr>
    <td align="center" width="50%">
      <img src="../../docs/screenshots/hongguo-detail.webp" alt="MyHongguo series detail view with portrait cover, heat score, tags, cast links, grouped episodes, and series reviews">
      <br><sub>Series Detail · Grouped Episodes · Reviews</sub>
    </td>
    <td align="center" width="50%">
      <img src="../../docs/screenshots/hongguo-player.webp" alt="MyHongguo native episode player with real-time CENC decryption, controls, and episodes, comments, and danmaku drawer">
      <br><sub>Native Episode Player · Episodes / Comments / Danmaku</sub>
    </td>
  </tr>
</table>

</div>

---

## Capabilities

| Module | Details |
| --- | --- |
| **Dual-wing Orbit home** | Arranges 3:4 portrait posters into a live-action left wing and an animated-drama right wing around the centered search bar. Switch among Dual, Live-action, Animated, and Tracking views, cycle batches with the scroll wheel, and open instantly from local snapshots. |
| **Catalog, rankings, and New Releases filter** | The floating left rail covers Orbit, Discover (Recommend, Live-action, Animated with batched cover heat scores), Rankings (series and actor boards), multi-row Filters, New Releases (with cross-date **All / Live-action / Animated** filter pills and automatic pagination), and filtered Search (Live-action, Animated, AI Drama, Film) with actor profile pages. |
| **Details, related works, and Fanqie novel jump** | Detail pages display ratings, heat, follower counts, clickable cast pills, synopsis, multi-season selector, grouped episode grids, series reviews with nested replies, and a **Related works** section (animated drama detail pages prioritize animated recommendations and exclude sibling seasons). The player drawer keeps four tabs (**Episodes / Synopsis / Comments / Danmaku**) and embeds a **Fanqie original novel card** (one-click jump into `MyFanqie`), a full list of same-novel adaptations (marked with live-action or animated badges, episode count, cast, heat, and current-watching badge), and similar animated recommendations under **Synopsis**. |
| **Streaming CENC decryption and auto next season** | Resolves anonymous playback URLs and decrypts ISO-BMFF CENC (AES-128-CTR) streams on the fly through a pure-Go loopback proxy. Probes `512 KiB` in one round trip to capture `moov` and opening keyframes, prewarms the next episode at 75% progress, drains end-of-episode audio completely without clipping final dialogue, and automatically continues into Episode 1 of the next released season after finishing a season finale. Supports background and minimized auto-advance, fullscreen continuous play, and theater **Fit to video**. |
| **Danmaku, comments, and clean-screen toggle** | Right-hand drawer combines episodes, synopsis, episode comments, series reviews, and clickable danmaku timestamps alongside real-time danmaku overlay and posting. Clean screen hides only the top-left title and fades controls; danmaku visibility remains controlled independently by the danmaku button. |
| **Tracking, reservations, and completion filters** | Saves per-episode resume positions locally every 2 seconds. **Tracking** and **Recent Watch** support **All / Unfinished / Finished** filtering, display Finished badges, and allow deleting individual local records. **Reservations** paginates completely (up to 1,000 per category) with **All / Upcoming / Released** tabs. |
| **Episode downloads and HEIC covers** | Downloads episodes to `<download dir>/<series title>/第001集.mp4`. Decodes signed Hongguo HEIC covers via ImageIO on macOS and pure-Go `h265/heic` on Windows, saving compact local JPEG caches with no Windows Store HEIF extension required. |

---

## Hongguo shortcuts

All shortcuts below can be customized under **Settings > Shortcuts**:

| Action | Default shortcut |
| --- | --- |
| Previous or next episode (or switch series in feed mode) | `Up` / `Down` or `W` / `S` |
| Toggle comments | `X` |
| Next drama (or enter continuous drama feed) | `N` |
| Track or untrack series | `C` |
| Episode picker (arrows to pick, `Enter` to play, `Esc` to close) | `E` |
| Switch to next season | `Shift+E` |
| Download current episode | `V` |

---

## Device registration during sign-in

The Hongguo sign-in page and device registration use different hosts. If the app cannot resolve `log5-applog-lq.fqnovel.com`, check your connection, DNS and filtering logs. If a filter blocked this host by mistake, limit any exception to this host.

- If device setup fails before you scan, request a fresh QR code after reconnecting. If you have yet to sign in on the website, choose **Refresh** to check again.
- If you already signed in on the website and verification encounters a network error, keep the dialog open. The app retries once. You can also choose **Retry verification** after reconnecting. If the service limits requests, wait and retry manually.

## Windows HEVC setup and diagnostics

### 1. Free Microsoft HEVC extension on Windows

Hongguo streams HEVC (H.265) video exclusively. If your PC lacks an HEVC decoder, click **One-click install** (`一键安装`) in the player. MyDouyin downloads Microsoft's free "HEVC Video Extensions from Device Manufacturer" directly from Microsoft servers, verifies it, installs it, and resumes playback within seconds. This works even with Windows Update disabled or the Microsoft Store blocked (falling back to the Store only when Microsoft's download servers are unreachable).

Do not sideload paid HEVC packages from third-party sites because they fail license checks with error `0xc00db3b3`. If one is already installed, click **One-click repair** (`一键修复`) in the player to remove it and install the free package instead. Windows N and KN editions also require the built-in **Media Feature Pack** under **Settings > Apps > Optional features**.

### 2. Diagnosing `0xc00d36b4` after installing HEVC

1. Play an episode until the error appears, then open **Settings > Update** and click **Copy** next to **Diagnostics**. Paste the output into your GitHub issue (it includes app version, OS, GPU driver, and the `MF playback failure:` line).
2. For detailed playback traces, exit MyDouyin completely and run PowerShell in the folder containing `MyDouyin.exe`:

```powershell
$env:MYDOUYIN_VIDEO_DIAG = '1'
.\MyDouyin.exe
```

Reproduce the failure, then extract the last error line:

```powershell
Select-String -Path "$env:TEMP\mydouyin-video-diag.log" -Pattern 'MF playback failure:' | Select-Object -Last 1 -ExpandProperty Line
```

In that line, `size` reports the MP4 dimensions, `general_level_idc=186->153 rewrite=true` means the proxy lowered the declared level from 6.2 to 5.1, `rewrite=false` means it checked without rewriting, and `unobserved` means that path did not observe the field.

3. If you have the Windows SDK installed and need to inspect whether the decoder receives `MFVideoFormat_HEVC` (GUID prefix `43564548`) or `MFVideoFormat_HEVC_ES` (GUID prefix `53564548`), run the following in another PowerShell window after opening MyDouyin and before starting playback:

```powershell
$mftrace = Get-ChildItem "${env:ProgramFiles(x86)}\Windows Kits\10\bin\*\x64\mftrace.exe" | Sort-Object FullName -Descending | Select-Object -First 1
& $mftrace.FullName -a MyDouyin.exe -o "$env:TEMP\mydouyin-mftrace.txt"
Select-String -Path "$env:TEMP\mydouyin-mftrace.txt" -Pattern 'SetInputType|c00d36b4' -Context 1,1
```

Include only the `SetInputType` subtype, return code, and call sequence in your report, not the full trace file (see [Microsoft MFTrace documentation](https://learn.microsoft.com/windows/win32/medfound/using-mftrace)).

### 3. Proxy or anonymous rate-limit issues

Open **Settings > Per-mode > MyHongguo** and verify **Bypass system proxy (direct connection)** is enabled (on by default). If an anonymous device profile hits rate limits, click **Reset anonymous device**. Advanced users can also configure a custom remote signer URL and token in the same section.
