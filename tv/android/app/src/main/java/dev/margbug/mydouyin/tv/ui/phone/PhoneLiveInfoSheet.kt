package dev.margbug.mydouyin.tv.ui.phone

import android.os.SystemClock
import androidx.compose.foundation.background
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.platform.testTag
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.unit.dp
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.player.LiveInfoGroup
import dev.margbug.mydouyin.tv.player.LiveRateMeter
import dev.margbug.mydouyin.tv.player.LiveRates
import dev.margbug.mydouyin.tv.player.LiveSample
import dev.margbug.mydouyin.tv.player.LiveStreamState
import dev.margbug.mydouyin.tv.player.PlaybackController
import dev.margbug.mydouyin.tv.player.liveInfoGroups
import dev.margbug.mydouyin.tv.ui.designsystem.MyDouyinColors
import dev.margbug.mydouyin.tv.ui.designsystem.MyDouyinRadius
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneBottomSheet
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneText
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneTypography
import kotlinx.coroutines.delay

internal const val LIVE_INFO_TAG = "phone_live_info"

/** 直播信息: what the stream playing is made of and how it arrives, read again each second (#1944). */
@Composable
internal fun PhoneLiveInfoSheet(pb: PlaybackController, s: PlaySession, onDismiss: () -> Unit) {
    var groups by remember(s.sessionId) { mutableStateOf(liveInfoGroups(s, LiveStreamState(), LiveRates())) }
    LaunchedEffect(pb, s) {
        val meter = LiveRateMeter()
        while (true) {
            val st = pb.liveStreamState()
            if (st != null) {
                val sample = LiveSample(SystemClock.elapsedRealtime(), pb.traffic.bytes, st.bufferedMs, pb.isPlaying, st.rendered, st.dropped)
                groups = liveInfoGroups(s, st, meter.add(sample))
            }
            delay(1_000)
        }
    }
    PhoneBottomSheet(onDismiss = onDismiss) {
        Column(
            Modifier.fillMaxWidth().verticalScroll(rememberScrollState()).padding(horizontal = 16.dp, vertical = 4.dp),
            verticalArrangement = Arrangement.spacedBy(12.dp),
        ) {
            PhoneText("直播信息", style = PhoneTypography.sheetTitle)
            LiveInfoRows(groups)
            Spacer(Modifier.height(8.dp))
        }
    }
}

@Composable
internal fun LiveInfoRows(groups: List<LiveInfoGroup>) {
    val tokens = MyDouyinColors.current
    Column(Modifier.fillMaxWidth().testTag(LIVE_INFO_TAG), verticalArrangement = Arrangement.spacedBy(10.dp)) {
        groups.forEach { group ->
            Column(
                Modifier.fillMaxWidth().background(tokens.surfaceElevated, RoundedCornerShape(MyDouyinRadius.control))
                    .padding(horizontal = 12.dp, vertical = 10.dp),
                verticalArrangement = Arrangement.spacedBy(6.dp),
            ) {
                PhoneText(group.title, style = PhoneTypography.meta.copy(fontWeight = FontWeight.SemiBold), color = tokens.textTertiary)
                group.rows.forEach { (label, value) ->
                    Row(Modifier.fillMaxWidth()) {
                        PhoneText(label, Modifier.width(84.dp).alignByBaseline(), style = PhoneTypography.caption, color = tokens.textSecondary, maxLines = 1)
                        // A CDN node's name is long: it wraps instead of losing its end.
                        PhoneText(value, Modifier.weight(1f).alignByBaseline(), style = PhoneTypography.caption, maxLines = 2)
                    }
                }
            }
        }
    }
}
