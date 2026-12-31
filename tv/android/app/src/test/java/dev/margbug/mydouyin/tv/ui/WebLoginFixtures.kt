package dev.margbug.mydouyin.tv.ui

import androidx.compose.runtime.MutableState
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.ModeInfo
import dev.margbug.mydouyin.tv.core.QrLogin
import dev.margbug.mydouyin.tv.core.WebLogin

internal val douyinWebLogin = WebLogin(
    url = "https://www.douyin.com/user/self", domains = listOf("douyin.com"), sessionCookies = listOf("sessionid"),
)

internal val huyaWebLogin = WebLogin(
    title = "虎牙网页登录", hint = "向左滑动页面，点右上角的「登录」", url = "https://www.huya.com/", domains = listOf("huya.com"),
    popupHosts = listOf("qq.com", "weibo.com"), sessionCookies = listOf("udb_biztoken", "udb_l", "udb_n"), settleSec = 3,
)

internal val douyuWebLogin = WebLogin(
    title = "斗鱼网页登录", url = "https://passport.douyu.com/index/login?type=login", domains = listOf("douyu.com"),
    popupHosts = listOf("qq.com", "weibo.com"), sessionCookies = listOf("acf_auth", "wan_auth37wan"),
)

internal val xhsWebLogin = WebLogin(
    url = "https://www.xiaohongshu.com/login", domains = listOf("xiaohongshu.com", "rednote.com"),
    sessionCookies = listOf("web_session"), visitorSession = true,
)

internal val renrenWebLogin = WebLogin(
    url = "https://mh.yichengwlkj.com/pc", domains = listOf("yichengwlkj.com"), tokenJs = "localStorage.token",
)

/** Lists web logins in the view model's modes, as the core's /modes answer does. */
@Suppress("UNCHECKED_CAST")
internal fun AppViewModel.listWebLogins(
    logins: Map<Mode, List<WebLogin>> = mapOf(
        Mode.DOUYIN to listOf(douyinWebLogin),
        Mode.LIVE to listOf(huyaWebLogin, douyuWebLogin),
        Mode.of("xhs") to listOf(xhsWebLogin),
        Mode.RENREN to listOf(renrenWebLogin),
    ),
) {
    val listed = modes.map {
        val qr = if (it.id == Mode.LIVE) listOf(QrLogin("huya", "虎牙扫码登录"), QrLogin("douyu", "斗鱼扫码登录")) else emptyList()
        it.copy(webLogins = logins[it.id].orEmpty(), qrLogins = qr)
    }
    val state = AppViewModel::class.java.getDeclaredField("modes\$delegate").apply { isAccessible = true }.get(this) as MutableState<List<ModeInfo>>
    state.value = listed + (logins.keys - listed.map { it.id }.toSet()).map { ModeInfo(it, isPlugin = true, webLogins = logins.getValue(it)) }
}
