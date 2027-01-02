package dev.margbug.mydouyin.tv.ui

import android.content.ComponentName
import android.content.Context
import android.content.pm.PackageManager
import androidx.annotation.DrawableRes
import androidx.compose.foundation.Image
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.height
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.shape.RoundedCornerShape
import androidx.compose.runtime.Composable
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.clip
import androidx.compose.ui.res.painterResource
import androidx.compose.ui.semantics.selected
import androidx.compose.ui.semantics.semantics
import androidx.compose.ui.unit.Dp
import androidx.compose.ui.unit.dp
import androidx.tv.material3.MaterialTheme
import androidx.tv.material3.Text
import dev.margbug.mydouyin.tv.R
import dev.margbug.mydouyin.tv.ui.theme.LocalAccent
import dev.margbug.mydouyin.tv.ui.theme.TvColors

/**
 * The icons 设置 → 应用图标 offers (#1650), each a launcher alias of AppActivity in the manifest.
 * The system keeps which one is enabled, over updates too, so that is the saved choice.
 */
internal enum class AppIcon(val label: String, private val alias: String, @DrawableRes val art: Int) {
    DOUYIN("抖音", "MainActivity", R.drawable.mode_douyin),
    HONGGUO("红果", "LauncherHongguo", R.drawable.launcher_hongguo),
    TIKTOK("TikTok", "LauncherTikTok", R.drawable.launcher_tiktok),
    BILI("B站", "LauncherBili", R.drawable.launcher_bili),
    YOUTUBE("YouTube", "LauncherYouTube", R.drawable.launcher_youtube),
    RENREN("人人视频", "LauncherRenren", R.drawable.launcher_renren),
    TVBOX("影视", "LauncherTVBox", R.drawable.launcher_tvbox),
    FANQIE("番茄小说", "LauncherFanqie", R.drawable.launcher_fanqie),
    XIMALAYA("喜马拉雅", "LauncherXimalaya", R.drawable.launcher_ximalaya),
    LIVE("聚合直播", "LauncherLive", R.drawable.launcher_live),
    ;

    internal fun component(context: Context) = ComponentName(context, "dev.margbug.mydouyin.tv.$alias")

    /** Enables this entry before the others go, so the app is never without one. */
    fun apply(context: Context) {
        val on = if (this == DOUYIN) PackageManager.COMPONENT_ENABLED_STATE_DEFAULT else PackageManager.COMPONENT_ENABLED_STATE_ENABLED
        context.setState(this, on)
        entries.filter { it != this }.forEach { context.setState(it, PackageManager.COMPONENT_ENABLED_STATE_DISABLED) }
    }

    companion object {
        fun current(context: Context): AppIcon = entries.firstOrNull {
            context.packageManager.getComponentEnabledSetting(it.component(context)) == PackageManager.COMPONENT_ENABLED_STATE_ENABLED
        } ?: DOUYIN

        private fun Context.setState(icon: AppIcon, state: Int) =
            packageManager.setComponentEnabledSetting(icon.component(this), state, PackageManager.DONT_KILL_APP)
    }
}

@Composable
internal fun AppIconTile(icon: AppIcon, size: Dp) {
    Image(painterResource(icon.art), contentDescription = null, modifier = Modifier.size(size).clip(RoundedCornerShape(percent = 23)))
}

/** The TV settings' 应用图标: a row that opens the ten icons under it. */
@Composable
internal fun TvAppIconSetting(vm: AppViewModel) {
    var open by rememberSaveable { mutableStateOf(false) }
    Column(verticalArrangement = Arrangement.spacedBy(8.dp)) {
        SettingRow("应用图标", vm.appIcon.label) { open = !open }
        if (open) {
            FlowRow(
                Modifier.fillMaxWidth(),
                maxItemsInEachRow = 5,
                horizontalArrangement = Arrangement.spacedBy(8.dp),
                verticalArrangement = Arrangement.spacedBy(8.dp),
            ) {
                AppIcon.entries.forEach { icon ->
                    val chosen = icon == vm.appIcon
                    TvSurface(
                        onClick = { vm.chooseAppIcon(icon) },
                        modifier = Modifier.weight(1f).height(96.dp).semantics { selected = chosen },
                        focusScale = 1.0f,
                    ) {
                        Column(
                            Modifier.fillMaxSize(),
                            verticalArrangement = Arrangement.spacedBy(6.dp, Alignment.CenterVertically),
                            horizontalAlignment = Alignment.CenterHorizontally,
                        ) {
                            AppIconTile(icon, 48.dp)
                            Text(
                                if (chosen) "${icon.label} · 已选" else icon.label,
                                style = MaterialTheme.typography.bodySmall,
                                color = if (chosen) LocalAccent.current else TvColors.text,
                            )
                        }
                    }
                }
            }
        }
    }
}
