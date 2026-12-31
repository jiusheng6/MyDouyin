// Danmaku for what MyEmby plays.

import { DanmakuItem, fetchMediaItemDanmaku } from "mydouyin:kit/danmu";
import { EmbyItem, EmbyPrefs } from "./api.ts";

export async function fetchDanmakuForItem(item: EmbyItem, prefs: EmbyPrefs): Promise<DanmakuItem[]> {
  return prefs.danmuEnabled ? fetchMediaItemDanmaku(prefs.danmuApi, item) : [];
}
