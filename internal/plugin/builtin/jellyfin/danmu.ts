// Danmaku for what MyJellyfin plays.

import { DanmakuItem, fetchMediaItemDanmaku } from "mydouyin:kit/danmu";
import { JellyfinItem, JellyfinPrefs } from "./api.ts";

export async function fetchDanmakuForItem(item: JellyfinItem, prefs: JellyfinPrefs): Promise<DanmakuItem[]> {
  return prefs.danmuEnabled ? fetchMediaItemDanmaku(prefs.danmuApi, item) : [];
}
