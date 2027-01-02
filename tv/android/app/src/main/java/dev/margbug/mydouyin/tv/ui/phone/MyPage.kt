package dev.margbug.mydouyin.tv.ui.phone

import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.graphics.ImageDecoder
import android.net.Uri
import android.os.Build
import android.util.Base64
import androidx.annotation.StringRes
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateMapOf
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.setValue
import dev.margbug.mydouyin.tv.R
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.ErrorDetail
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.MyProfile
import dev.margbug.mydouyin.tv.core.PrivacySetting
import dev.margbug.mydouyin.tv.core.ProfileEdit
import dev.margbug.mydouyin.tv.ui.Load
import java.io.ByteArrayOutputStream
import kotlinx.coroutines.CoroutineScope
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.Job
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext

/** The platforms whose signed-in user has a page of their own under 我的 (#1702). */
internal val MyPageModes = listOf(Mode.DOUYIN, Mode.TIKTOK, Mode.HONGGUO)

/** The lists on that page, each a feed channel `me:<id>`. */
internal enum class MyList(val id: String, @StringRes val label: Int, private val modes: List<Mode> = listOf(Mode.DOUYIN, Mode.TIKTOK)) {
    POSTS("posts", R.string.me_posts),
    LIKES("likes", R.string.me_likes),
    COLLECT("collect", R.string.me_collect),

    /** What Douyin recorded as watched, and the lives watched on this device (#1986). */
    HISTORY("history", R.string.me_watched, listOf(Mode.DOUYIN)),

    // 红果's, as its own app lays them out (#1987). The app's 点赞 is missing: no interface known lists the dramas liked.
    DRAMAS_WATCHED("history", R.string.me_hg_history, listOf(Mode.HONGGUO)),
    DRAMAS_SAVED("favorites", R.string.me_collect, listOf(Mode.HONGGUO)),
    DRAMAS_UPDATED("updates", R.string.me_hg_updates, listOf(Mode.HONGGUO)),
    DRAMAS_RESERVED("reservations", R.string.me_hg_reservations, listOf(Mode.HONGGUO)),
    PRODUCERS("producers", R.string.me_hg_producers, listOf(Mode.HONGGUO)),
    ;

    /** 全部 / 已看完 / 未看完 apply to it. */
    val hasStatus get() = this == DRAMAS_WATCHED || this == DRAMAS_SAVED

    val channel get() = "me:$id"

    companion object {
        fun of(mode: Mode) = entries.filter { mode in it.modes }
    }
}

/** The accounts behind two of the counts on that page (#1986), each a feed channel too. */
internal enum class MyPeople(@StringRes val label: Int, val channel: String) {
    FOLLOWING(R.string.me_stat_following, "me:following"),
    FOLLOWERS(R.string.me_stat_followers, "me:followers"),
}

/** 我的: the user's own profile and privacy settings on each platform, and changing them. */
internal class MyPage(
    private val scope: CoroutineScope,
    private val client: () -> CoreClient?,
    private val toast: (String) -> Unit,
    private val showError: (Throwable) -> Unit,
    private val errorOf: (Throwable) -> ErrorDetail,
) {
    private var shown by mutableStateOf(Mode.DOUYIN)
    var mode: Mode
        get() = shown
        set(m) {
            shown = m
            val lists = MyList.of(m)
            if (list !in lists) lists.firstOrNull()?.let { list = it }
        }
    var list by mutableStateOf(MyList.POSTS)
    val profiles = mutableStateMapOf<Mode, Load<MyProfile>>()
    val privacy = mutableStateMapOf<Mode, Load<List<PrivacySetting>>>()
    var saving by mutableStateOf(false)
        private set
    private val jobs = mutableMapOf<Mode, Job>()

    /** Another account is in use: what was read is the last one's. */
    fun forget(m: Mode) {
        jobs.remove(m)?.cancel()
        profiles.remove(m)
        privacy.remove(m)
    }

    /** Reads the profile; one already shown stays up meanwhile, and when the read fails. */
    fun load(m: Mode) {
        val c = client() ?: return
        jobs.remove(m)?.cancel()
        if (profiles[m] !is Load.Ready) profiles[m] = Load.Loading
        jobs[m] = scope.launch {
            runCatching { c.me(m) }.onSuccess { profiles[m] = Load.Ready(it) }.onFailure {
                if (profiles[m] is Load.Ready) showError(it) else profiles[m] = Load.Failed(errorOf(it))
            }
        }
    }

    fun loadPrivacy(m: Mode) {
        val c = client() ?: return
        privacy[m] = Load.Loading
        scope.launch { privacy[m] = runCatching { c.privacy(m) }.fold({ Load.Ready(it) }, { Load.Failed(errorOf(it)) }) }
    }

    fun setPrivacy(m: Mode, key: String, value: Int) {
        val c = client() ?: return
        scope.launch {
            runCatching { c.setPrivacy(m, key, value) }.onSuccess {
                (privacy[m] as? Load.Ready)?.let { now -> privacy[m] = Load.Ready(now.value.map { if (it.key == key) it.copy(value = value) else it }) }
            }.onFailure(showError)
        }
    }

    /** Sends what changed, the picture by itself as the platforms' own pages do; [saved] is the toast when they say nothing. */
    fun save(m: Mode, text: ProfileEdit?, avatar: ByteArray?, saved: String, done: () -> Unit) {
        val c = client() ?: return
        saving = true
        scope.launch {
            runCatching {
                val picture = avatar?.let { c.editMe(m, ProfileEdit(avatar = Base64.encodeToString(it, Base64.NO_WRAP))) }
                val words = text?.let { c.editMe(m, it) }
                words?.note?.ifEmpty { null } ?: picture?.note.orEmpty()
            }.onSuccess {
                toast(it.ifEmpty { saved })
                done()
            }.onFailure(showError)
            saving = false
            load(m)
        }
    }
}

private const val AVATAR_SIDE = 720

/** The middle square of a picked picture as a JPEG; null when it is no picture. */
internal suspend fun avatarJpeg(context: Context, uri: Uri): ByteArray? = withContext(Dispatchers.IO) {
    val picked = runCatching {
        if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.P) {
            ImageDecoder.decodeBitmap(ImageDecoder.createSource(context.contentResolver, uri)) { decoder, info, _ ->
                decoder.allocator = ImageDecoder.ALLOCATOR_SOFTWARE
                decoder.setTargetSampleSize((minOf(info.size.width, info.size.height) / AVATAR_SIDE).coerceAtLeast(1))
            }
        } else {
            context.contentResolver.openInputStream(uri)?.use(BitmapFactory::decodeStream)
        }
    }.getOrNull() ?: return@withContext null
    val side = minOf(picked.width, picked.height)
    val square = Bitmap.createBitmap(picked, (picked.width - side) / 2, (picked.height - side) / 2, side, side)
    val size = minOf(side, AVATAR_SIDE)
    ByteArrayOutputStream().also { Bitmap.createScaledBitmap(square, size, size, true).compress(Bitmap.CompressFormat.JPEG, 92, it) }.toByteArray()
}

private val OnOff = mapOf(1 to R.string.me_on, 0 to R.string.me_off)
private val DmInto = mapOf(1 to R.string.me_dm_inbox, 2 to R.string.me_dm_requests, 3 to R.string.me_dm_none)

/** What a privacy setting is called, and each value the platforms give it. */
internal enum class PrivacyText(val key: String, @StringRes val title: Int, @StringRes val hint: Int, val values: Map<Int, Int>) {
    ONLINE("online_status", R.string.me_online, R.string.me_online_hint, mapOf(1 to R.string.me_online_friends, 4 to R.string.me_online_hidden)),
    RECOMMEND("recommend_visibility", R.string.me_recommend, R.string.me_recommend_hint, mapOf(0 to R.string.me_recommend_mutual, 1 to R.string.me_recommend_fans)),
    WATCHED("view_history_permission", R.string.me_history, R.string.me_history_hint, OnOff),
    VISITED("freq_visit_perm", R.string.me_visited, R.string.me_visited_hint, OnOff),
    LIVES("webcast_records", R.string.me_lives, R.string.me_lives_hint, OnOff),
    PRIVATE("private_account", R.string.me_private, R.string.me_private_hint, OnOff),
    COMMENT("comment", R.string.me_comment, R.string.me_comment_hint, mapOf(0 to R.string.me_everyone, 1 to R.string.me_friends, 3 to R.string.me_no_one)),
    DM_FRIENDS("dm_setting_friends", R.string.me_dm_friends, R.string.me_dm_hint, DmInto),
    DM_POTENTIAL("dm_setting_potential_connection", R.string.me_dm_potential, R.string.me_dm_hint, DmInto),
    DM_OTHERS("dm_setting_others", R.string.me_dm_others, R.string.me_dm_hint, DmInto),
    ;

    companion object {
        fun of(key: String) = entries.firstOrNull { it.key == key }
    }
}
