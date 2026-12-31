package dev.margbug.mydouyin.tv.ui

import androidx.activity.ComponentActivity
import androidx.compose.runtime.CompositionLocalProvider
import androidx.compose.ui.test.assertIsDisplayed
import androidx.compose.ui.test.assertIsSelected
import androidx.compose.ui.test.hasText
import androidx.compose.ui.test.isSelectable
import androidx.compose.ui.test.junit4.createAndroidComposeRule
import androidx.compose.ui.test.onNodeWithText
import androidx.compose.ui.test.performClick
import dev.margbug.mydouyin.tv.core.CoreJson
import dev.margbug.mydouyin.tv.core.LiveChannel
import dev.margbug.mydouyin.tv.core.LiveGroup
import dev.margbug.mydouyin.tv.core.LiveGroups
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.PlayRequest
import dev.margbug.mydouyin.tv.core.PlaySession
import kotlinx.serialization.encodeToString
import org.junit.After
import org.junit.Before
import org.junit.Rule
import org.junit.Test
import org.junit.runner.RunWith
import org.robolectric.RobolectricTestRunner
import org.robolectric.annotation.Config
import org.robolectric.annotation.GraphicsMode
import org.robolectric.shadows.ShadowLooper

/** #1884: MyTV live lists its groups beside the chosen one's channels, on its page and in the player's 频道列表. */
@RunWith(RobolectricTestRunner::class)
@Config(sdk = [35], qualifiers = "zh-rCN-w390dp-h844dp-port-xhdpi")
@GraphicsMode(GraphicsMode.Mode.NATIVE)
class LiveChannelMenu1884Test {
    @get:Rule val compose = createAndroidComposeRule<ComponentActivity>()
    private val core = PhoneTestCore(compose)
    private lateinit var vm: AppViewModel

    private val groups = listOf("央视频道", "卫视频道", "电影轮播", "体育赛事", "少儿动画", "音乐频道", "港澳台", "地方频道", "超高清", "纪录片", "广播电台", "抖音直播", "虎牙一起看", "咪视界体育赛事")
        .mapIndexed { g, name -> LiveGroup(name, List(40) { LiveChannel("live:$g-$it", "$name ${it + 1} 台", group = name) }) }

    @Before fun setUp() {
        core.start()
        core.route = { req, body ->
            when (val path = req.requestUrl!!.encodedPath) {
                "/api/v1/modes/tvbox/channels" -> PhoneTestCore.json("""{"channels":[{"id":"live","title":"直播","kind":"live"}]}""")
                "/api/v1/tvbox/live/groups" -> PhoneTestCore.json(CoreJson.encodeToString(LiveGroups(groups)))
                "/api/v1/play" -> {
                    val id = CoreJson.decodeFromString(PlayRequest.serializer(), body).id
                    val name = groups.flatMap { it.channels }.first { it.id == id }.name
                    PhoneTestCore.json(CoreJson.encodeToString(PlaySession("s-$id", Mode.TVBOX, id, title = name, isLive = true, streamUrl = core.server.url("/live.mp4").toString())))
                }
                else -> if (path.endsWith(".mp4")) PhoneTestCore.json("", code = 404) else null
            }
        }
        vm = core.readyVm(Mode.TVBOX)
        compose.setContent { CompositionLocalProvider(LocalIsTv provides false) { AppRoot(vm) } }
        core.await { vm.liveGroups is Load.Ready && vm.currentChannel()?.id == "live" }
    }

    @After fun tearDown() {
        compose.runMain { vm.playback.close() }
        repeat(2) { ShadowLooper.idleMainLooper() }
        core.stop()
    }

    private fun group(name: String) = compose.onNode(hasText(name) and isSelectable())

    private fun browseThenSwitch(shot: String) {
        group("电影轮播").performClick()
        compose.onNodeWithText("电影轮播 1 台").assertIsDisplayed()
        compose.saveUiCapture("$shot-page")

        compose.runMain { vm.playTvboxLive(groups, 11, 29) }
        core.await { vm.playback.session?.id == "live:11-29" }
        compose.onNodeWithText("频道列表").performClick()
        compose.idleMain()
        group("抖音直播").assertIsDisplayed().assertIsSelected()
        compose.onNodeWithText("播放中").assertIsDisplayed()
        compose.saveUiCapture("$shot-sheet")

        group("虎牙一起看").performClick()
        compose.onNodeWithText("虎牙一起看 2 台").performClick()
        core.await { vm.playback.session?.id == "live:12-1" }
    }

    @Test fun phoneGroupsStandBesideTheirChannels() = browseThenSwitch("android-phone")

    @Config(qualifiers = "zh-rCN-w800dp-h1280dp-port-xhdpi")
    @Test fun tabletGroupsStandBesideTheirChannels() = browseThenSwitch("android-tablet")
}
