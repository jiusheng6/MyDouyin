// TMDB fills in what a Emby item lacks, for a user who set a key.

import { enrichMediaItem, TmdbEnrichment } from "mydouyin:kit/tmdb";
import { EmbyItem, EmbyPrefs, SEC_TMDB_KEY } from "./api.ts";

declare const host: { secretGet(key: string): string | undefined };

export async function enrichItemWithTmdb(item: EmbyItem, prefs: EmbyPrefs): Promise<TmdbEnrichment | null> {
  const apiKey = (host.secretGet(SEC_TMDB_KEY) || "").trim();
  return enrichMediaItem({ apiKey, apiBase: prefs.tmdbApiBase }, item);
}
