package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.FeedPage
import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.remote.KeyInput
import dev.margbug.mydouyin.tv.remote.KeyPhase
import dev.margbug.mydouyin.tv.remote.RemoteKey
import dev.margbug.mydouyin.tv.remote.RemoteState
import kotlinx.serialization.encodeToString
import org.junit.After
import org.junit.Assert.assertEquals
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config

/** #1774: 关注直播 is read again on the way back from a room, so one that went off the air is gone from it. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "w390dp-h844dp-port-xhdpi")
class FollowLiveReturn1774Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    @Volatile private var onAir = listOf("甲", "乙")
    @Volatile private var plays = true

    private fun room(name: String) = MediaCard(Mode.DOUYIN, "live:$name", "${name}的直播", author = name, isLive = true)

    @After fun stop() = core.stop()

    private fun open(): AppViewModel {
        core.route = { req, _ ->
            when (req.requestUrl!!.encodedPath) {
                "/api/v1/modes/douyin/channels" -> PhoneTestCore.json("""{"channels":[{"id":"follow_live","title":"关注直播","kind":"live"}]}""")
                "/api/v1/modes/douyin/feed" -> PhoneTestCore.json(CoreJson.encodeToString(FeedPage(items = onAir.map(::room))))
                "/api/v1/play" -> if (!plays) PhoneTestCore.json("""{"error":{"code":"not_found","message":"主播已下播"}}""", 404)
                    else PhoneTestCore.json(CoreJson.encodeToString(PlaySession("s1", Mode.DOUYIN, "live:甲", isLive = true, streamUrl = core.server.url("/a.flv").toString())))
                else -> null
            }
        }
        core.start()
        val vm = core.readyVm(Mode.DOUYIN)
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        core.await { shown(vm) == listOf("甲", "乙") }
        return vm
    }

    private fun shown(vm: AppViewModel) = vm.feeds[vm.feedKey(Mode.DOUYIN, "follow_live")]?.load?.valueOrNull?.items?.map { it.author }

    @Test fun aRoomThatEndedWhileWatchedIsGoneOnReturn() {
        val vm = open()
        compose.runMain { vm.openCard(room("甲"), onAir.map(::room)) }
        core.await { vm.playback.session?.id == "live:甲" }
        onAir = listOf("乙")
        compose.runMain { vm.onKey(KeyInput(RemoteKey.BACK, KeyPhase.DOWN)) }
        core.await { shown(vm) == listOf("乙") }
        assertEquals(RemoteState.BrowseContent, vm.remote)
    }

    @Test fun soIsOneThatHadEndedBeforeItWasOpened() {
        val vm = open()
        onAir = listOf("乙")
        plays = false
        compose.runMain { vm.openCard(room("甲"), listOf(room("甲"), room("乙"))) }
        // The player closes by itself when a room will not open.
        core.await { shown(vm) == listOf("乙") }
    }
}
