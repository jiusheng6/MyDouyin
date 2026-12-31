// Danmaku for a file, by the name it goes by.

import { DanmakuItem, fetchDanmaku as fetchByTitle } from "mydouyin:kit/danmu";
import { Prefs } from "./api.ts";
import { Parsed } from "./library.ts";

export async function fetchDanmaku(p: Parsed, prefs: Prefs): Promise<DanmakuItem[]> {
  if (!prefs.danmuEnabled) return [];
  return fetchByTitle(prefs.danmuApi, { title: p.title, episode: p.episode, seasonInTitle: true });
}
