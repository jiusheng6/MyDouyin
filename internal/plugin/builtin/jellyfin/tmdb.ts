// TMDB fills in what a Jellyfin item lacks, for a user who set a key.

import { enrichMediaItem, TmdbEnrichment } from "mydouyin:kit/tmdb";
import { JellyfinItem, JellyfinPrefs, SEC_TMDB_KEY } from "./api.ts";

declare const host: { secretGet(key: string): string | undefined };

export async function enrichItemWithTmdb(item: JellyfinItem, prefs: JellyfinPrefs): Promise<TmdbEnrichment | null> {
  const apiKey = (host.secretGet(SEC_TMDB_KEY) || "").trim();
  return enrichMediaItem({ apiKey, apiBase: prefs.tmdbApiBase }, item);
}
