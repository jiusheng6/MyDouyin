package dev.margbug.mydouyin.tv.player

import androidx.annotation.OptIn
import androidx.media3.common.util.UnstableApi
import androidx.media3.exoplayer.hls.playlist.DefaultHlsPlaylistTracker
import androidx.media3.exoplayer.hls.playlist.HlsPlaylistTracker

/** HLS playlists given up on after [coefficient] target durations without a new one; Media3 1.8's, as src/media3 has 1.11's. */
@OptIn(UnstableApi::class)
internal fun patientPlaylistTracker(coefficient: Double) =
    HlsPlaylistTracker.Factory { source, errors, parsers, cmcd ->
        DefaultHlsPlaylistTracker(source, errors, parsers, cmcd, coefficient)
    }
