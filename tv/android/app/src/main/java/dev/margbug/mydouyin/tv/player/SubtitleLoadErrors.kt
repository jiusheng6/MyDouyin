package dev.margbug.mydouyin.tv.player

import androidx.annotation.OptIn
import androidx.media3.common.C
import androidx.media3.common.util.UnstableApi
import androidx.media3.exoplayer.source.MediaPeriod
import androidx.media3.exoplayer.source.MediaSource
import androidx.media3.exoplayer.source.SampleStream
import androidx.media3.exoplayer.source.WrappingMediaSource
import androidx.media3.exoplayer.trackselection.ExoTrackSelection
import androidx.media3.exoplayer.upstream.Allocator

/**
 * A file whose sound and picture alone report that it cannot be loaded: they do once their buffer has run out.
 * One loader reads every track of a progressive file and goes on retrying while the player plays from its
 * buffer. A subtitle between two lines has nothing buffered, though, so Media3's TextRenderer reported the
 * fourth failure in a row at once, and the player stopped with seconds of video still to play (#1640).
 * Not for HLS or DASH, whose subtitles have a loader of their own that only they can report.
 */
@OptIn(UnstableApi::class)
internal class SubtitlesWaitOutLoadErrors(file: MediaSource) : WrappingMediaSource(file) {
    override fun createPeriod(id: MediaSource.MediaPeriodId, allocator: Allocator, startPositionUs: Long): MediaPeriod =
        Period(super.createPeriod(id, allocator, startPositionUs))

    override fun releasePeriod(mediaPeriod: MediaPeriod) = super.releasePeriod((mediaPeriod as Period).file)

    private class Period(val file: MediaPeriod) : MediaPeriod by file {
        override fun prepare(callback: MediaPeriod.Callback, positionUs: Long) = file.prepare(
            object : MediaPeriod.Callback {
                override fun onPrepared(mediaPeriod: MediaPeriod) = callback.onPrepared(this@Period)
                override fun onContinueLoadingRequested(source: MediaPeriod) = callback.onContinueLoadingRequested(this@Period)
            },
            positionUs,
        )

        override fun selectTracks(
            selections: Array<out ExoTrackSelection?>, mayRetainStreamFlags: BooleanArray,
            streams: Array<SampleStream?>, streamResetFlags: BooleanArray, positionUs: Long,
        ): Long {
            val before = streams.map { it as? Subtitles }
            before.forEachIndexed { i, subtitles -> if (subtitles != null) streams[i] = subtitles.track }
            val startUs = file.selectTracks(selections, mayRetainStreamFlags, streams, streamResetFlags, positionUs)
            streams.forEachIndexed { i, track ->
                if (track != null && selections[i]?.trackGroup?.type == C.TRACK_TYPE_TEXT) {
                    // The player tells a stream it goes on with by its identity.
                    streams[i] = before[i]?.takeIf { it.track === track } ?: Subtitles(track)
                }
            }
            return startUs
        }
    }

    private class Subtitles(val track: SampleStream) : SampleStream by track {
        override fun maybeThrowError() = Unit
    }
}
