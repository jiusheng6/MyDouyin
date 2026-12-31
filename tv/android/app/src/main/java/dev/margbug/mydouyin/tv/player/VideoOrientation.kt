package dev.margbug.mydouyin.tv.player

import android.content.Context
import androidx.compose.runtime.Composable
import androidx.compose.runtime.State
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.ui.Modifier
import androidx.compose.ui.graphics.graphicsLayer
import androidx.compose.ui.layout.layout
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.unit.Constraints

/** Picture orientation for a player surface, independent of the screen's orientation lock. */
enum class VideoRotation(val degrees: Float, val label: String) {
    NORMAL(0f, "默认方向"),
    CLOCKWISE_90(90f, "顺时针旋转 90°"),
    ROTATE_180(180f, "旋转 180°"),
    COUNTERCLOCKWISE_90(270f, "逆时针旋转 90°");

    val swapsDimensions: Boolean
        get() = this == CLOCKWISE_90 || this == COUNTERCLOCKWISE_90
}

enum class VideoMirror(val label: String, val scaleX: Float, val scaleY: Float) {
    NONE("不镜像", 1f, 1f),
    HORIZONTAL("水平镜像", -1f, 1f),
    VERTICAL("垂直镜像", 1f, -1f),
}

data class VideoOrientation(
    val rotation: VideoRotation = VideoRotation.NORMAL,
    val mirror: VideoMirror = VideoMirror.NONE,
) {
    val isDefault: Boolean
        get() = rotation == VideoRotation.NORMAL && mirror == VideoMirror.NONE

    /** The aspect the picture shows with. */
    fun shownAspect(aspect: Float): Float = if (rotation.swapsDimensions) 1f / aspect else aspect
}

/**
 * Local per-device picture orientation. Kept out of the core's AppSettings so that
 * a phone, tablet and TV sharing one account don't force each other's orientation.
 */
object VideoOrientationStore {
    private const val PREFS = "player_video_orientation"
    private const val KEY_ROTATION = "rotation"
    private const val KEY_MIRROR = "mirror"
    private val state = mutableStateOf(VideoOrientation())
    private var loaded = false

    @Composable
    fun remember(): State<VideoOrientation> {
        val context = LocalContext.current
        if (!loaded) {
            val prefs = context.getSharedPreferences(PREFS, Context.MODE_PRIVATE)
            state.value = VideoOrientation(
                rotation = runCatching {
                    VideoRotation.valueOf(prefs.getString(KEY_ROTATION, VideoRotation.NORMAL.name)!!)
                }.getOrDefault(VideoRotation.NORMAL),
                mirror = runCatching {
                    VideoMirror.valueOf(prefs.getString(KEY_MIRROR, VideoMirror.NONE.name)!!)
                }.getOrDefault(VideoMirror.NONE),
            )
            loaded = true
        }
        return state
    }

    fun set(context: Context, value: VideoOrientation) {
        state.value = value
        context.getSharedPreferences(PREFS, Context.MODE_PRIVATE).edit()
            .putString(KEY_ROTATION, value.rotation.name)
            .putString(KEY_MIRROR, value.mirror.name)
            .apply()
    }
}

/**
 * Turns and mirrors a player's picture, measuring it with width and height swapped for a quarter turn. Only a
 * TextureView shows it: a SurfaceView's picture is a layer of its own, which moves and scales but never turns.
 */
internal fun Modifier.videoOrientation(orientation: VideoOrientation): Modifier {
    if (orientation.isDefault) return this
    val swap = orientation.rotation.swapsDimensions
    val mirror = orientation.mirror
    return layout { measurable, constraints ->
        val placeable = measurable.measure(
            if (swap) Constraints(constraints.minHeight, constraints.maxHeight, constraints.minWidth, constraints.maxWidth) else constraints,
        )
        val w = if (swap) placeable.height else placeable.width
        val h = if (swap) placeable.width else placeable.height
        layout(w, h) { placeable.place((w - placeable.width) / 2, (h - placeable.height) / 2) }
    }.graphicsLayer(
        rotationZ = orientation.rotation.degrees,
        // A layer scales before it turns, and mirroring follows the screen, as on the desktop.
        scaleX = if (swap) mirror.scaleY else mirror.scaleX,
        scaleY = if (swap) mirror.scaleX else mirror.scaleY,
    )
}

/** 画面方向's choices, each drawn by [chip]. */
@Composable
internal fun VideoOrientationChoices(chip: @Composable (label: String, selected: Boolean, pick: () -> Unit) -> Unit) {
    val context = LocalContext.current
    val now by VideoOrientationStore.remember()
    VideoRotation.entries.forEach { chip(it.label, now.rotation == it) { VideoOrientationStore.set(context, now.copy(rotation = it)) } }
    VideoMirror.entries.forEach { chip(it.label, now.mirror == it) { VideoOrientationStore.set(context, now.copy(mirror = it)) } }
}
