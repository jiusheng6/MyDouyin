package dev.margbug.mydouyin.tv.image

import android.app.Application
import android.content.ContentValues
import android.content.Context
import android.graphics.Bitmap
import android.graphics.BitmapFactory
import android.os.Build
import android.os.Environment
import android.provider.MediaStore
import androidx.lifecycle.viewModelScope
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.DownloadItem
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.ModeInfo
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.core.SessionPhoto
import dev.margbug.mydouyin.tv.core.StreamType
import dev.margbug.mydouyin.tv.core.ToastLevel
import dev.margbug.mydouyin.tv.player.videoFileName
import dev.margbug.mydouyin.tv.ui.AppViewModel
import java.io.ByteArrayOutputStream
import java.io.File
import java.io.OutputStream
import kotlinx.coroutines.CancellationException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.NonCancellable
import kotlinx.coroutines.currentCoroutineContext
import kotlinx.coroutines.ensureActive
import kotlinx.coroutines.launch
import kotlinx.coroutines.withContext
import okhttp3.HttpUrl
import okhttp3.HttpUrl.Companion.toHttpUrl
import okhttp3.Request
import okio.ByteString.Companion.decodeHex
import okio.ByteString.Companion.toByteString

internal fun AppViewModel.downloadCover(url: String, post: SavedPost) {
    val core = client
    if (core == null || url.isBlank()) {
        showToast("封面暂不可用，请刷新后重试", ToastLevel.ERROR)
        return
    }
    viewModelScope.launch {
        val location = try {
            withContext(Dispatchers.IO) { saveImage(getApplication<Application>(), core, url, saveNaming.name(post, cover = true)) }
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            showToast("下载封面失败，请检查网络和存储空间后重试", ToastLevel.ERROR)
            return@launch
        }
        showToast("已保存封面：$location")
    }
}

/** The button that saves all of a post's pictures. */
internal fun saveImagesLabel(count: Int): String = if (count > 1) "保存全部 $count 张图片" else "保存图片"

/** What a batch save tells the user: everything, part, or none of [total] pictures landed. */
internal fun imageSaveSummary(saved: Int, total: Int): Pair<String, ToastLevel> = when {
    saved == 0 -> "保存图片失败，请检查网络和存储空间后重试" to ToastLevel.ERROR
    saved == total -> "已保存 $saved/$total 张图片到相册" to ToastLevel.INFO
    else -> "已保存 $saved/$total 张图片，${total - saved} 张失败" to ToastLevel.WARN
}

/**
 * Saves the pictures of a post (#737) one after another, in order, numbered under one name so they sort as
 * they were posted; one that fails does not stop the rest. [urls] are some or [all] of the [post]'s, and keep their number in it.
 */
internal fun AppViewModel.downloadImages(urls: List<String>, post: SavedPost, all: List<String> = urls) {
    val core = client
    val wanted = urls.mapIndexed { i, url -> (if (urls.size == all.size) i else all.indexOf(url).coerceAtLeast(0)) to url }.filter { it.second.isNotBlank() }
    if (core == null || wanted.isEmpty()) {
        showToast("图片暂不可用，请刷新后重试", ToastLevel.ERROR)
        return
    }
    if (wanted.size > 1) showToast("正在保存 ${wanted.size} 张图片…")
    viewModelScope.launch {
        val app = getApplication<Application>()
        var saved = 0
        wanted.forEach { (i, url) ->
            val ok = try {
                withContext(Dispatchers.IO) { saveImage(app, core, url, saveNaming.name(post, i, all.size)) }
                true
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                false
            }
            if (ok) saved++
        }
        val (message, level) = imageSaveSummary(saved, wanted.size)
        showToast(message, level)
    }
}

// coverUrl/sessionCoverUrl already proxy remote images. Some core responses use a relative path.
internal fun CoreClient.resolveCoverUrl(url: String): HttpUrl {
    val resolved = requireNotNull(endpoint.apiBaseUrl.toHttpUrl().resolve(url))
    require(isCoreUrl(resolved) && resolved.encodedPath == "/api/v1/image")
    return resolved
}

private const val MAX_COVER_BYTES = 12L * 1024 * 1024

internal fun saveImage(context: Context, core: CoreClient, url: String, name: String = "MyDouyin_${System.currentTimeMillis()}"): String {
    val request = Request.Builder().url(core.resolveCoverUrl(url))
        .header("Accept", "image/webp,image/jpeg,image/png,image/gif")
        .build()
    core.http.newCall(request).execute().use { response ->
        check(response.isSuccessful)
        val source = checkNotNull(response.body).source()
        val mime = when {
            source.rangeEquals(0, "ffd8ff".decodeHex()) -> "image/jpeg"
            source.rangeEquals(0, "89504e470d0a1a0a".decodeHex()) -> "image/png"
            source.rangeEquals(0, "52494646".decodeHex()) && source.rangeEquals(8, "57454250565038".decodeHex()) -> "image/webp"
            // GIF87a / GIF89a: animated stickers save as-is.
            source.rangeEquals(0, "474946383761".decodeHex()) || source.rangeEquals(0, "474946383961".decodeHex()) -> "image/gif"
            else -> error("Invalid cover image")
        }
        check(!source.request(MAX_COVER_BYTES + 1))
        val ext = if (mime == "image/jpeg") "jpg" else mime.substringAfter('/')
        return saveToAlbum(context, name, ext, mime) { source.inputStream().copyTo(it) }
    }
}

/** Saves the video file the core serves at [url]; where it went is returned. */
internal fun saveVideo(context: Context, core: CoreClient, url: String, name: String): String =
    core.http.newCall(Request.Builder().url(url).build()).execute().use { response ->
        if (!response.isSuccessful) core.textOrThrow(response)
        val source = checkNotNull(response.body).source()
        val (ext, mime) = when {
            source.rangeEquals(4, "66747970".decodeHex()) -> "mp4" to "video/mp4" // ftyp
            source.rangeEquals(0, "47".decodeHex()) -> "ts" to "video/mp2t"
            source.rangeEquals(0, "1a45dfa3".decodeHex()) -> "mkv" to "video/x-matroska"
            source.rangeEquals(0, "464c56".decodeHex()) -> "flv" to "video/x-flv"
            else -> error("这个视频的格式不支持")
        }
        saveToAlbum(context, name, ext, mime) { source.inputStream().copyTo(it) }
    }

/** Has [write] fill a new picture or video of the album, or, before Android 10, of the app's own folder; whole or not at all. */
private fun saveToAlbum(context: Context, name: String, ext: String, mime: String, write: (OutputStream) -> Unit): String {
    val video = mime.startsWith("video/")
    val dir = if (video) Environment.DIRECTORY_MOVIES else Environment.DIRECTORY_PICTURES
    if (Build.VERSION.SDK_INT < Build.VERSION_CODES.Q) {
        val file = newFile(context.getExternalFilesDir(dir) ?: context.filesDir, name, ext)
        try {
            file.outputStream().use(write)
        } catch (e: Exception) {
            file.delete()
            throw e
        }
        return file.absolutePath
    }

    val resolver = context.contentResolver
    val folder = "$dir/MyDouyin"
    val values = ContentValues().apply {
        put(MediaStore.MediaColumns.DISPLAY_NAME, "$name.$ext")
        put(MediaStore.MediaColumns.MIME_TYPE, mime)
        put(MediaStore.MediaColumns.RELATIVE_PATH, folder)
        put(MediaStore.MediaColumns.IS_PENDING, 1)
    }
    val collection = if (video) MediaStore.Video.Media.EXTERNAL_CONTENT_URI else MediaStore.Images.Media.EXTERNAL_CONTENT_URI
    val uri = checkNotNull(resolver.insert(collection, values))
    try {
        checkNotNull(resolver.openOutputStream(uri)).use(write)
        val publish = ContentValues().apply { put(MediaStore.MediaColumns.IS_PENDING, 0) }
        check(resolver.update(uri, publish, null, null) == 1)
    } catch (e: Exception) {
        resolver.delete(uri, null, null)
        throw e
    }
    return "$folder/$name.$ext"
}

/** Whether [savePost] takes [session]: a 抖音 video or 图文 post, or the video of a plugin of posts, as 小红书 and 推特 are (#1776). */
internal fun canSavePost(session: PlaySession, info: ModeInfo = ModeInfo(session.source)): Boolean =
    (session.source == Mode.DOUYIN || info.isSocialLayout || info.isFeedLayout) && !session.isLive && (session.photos.isNotEmpty() || session.streamKind == StreamType.PROGRESSIVE)

/**
 * Saves the post playing to the album, a 抖音 one without its watermark (#1761): a video as the MP4 it plays, in the
 * quality on screen; a 图文 post as its pictures, a 实况 one as a Motion Photo the album plays (#1837). It
 * plays the post anew for that, as [session]'s addresses go once the user swipes on.
 */
internal fun AppViewModel.savePost(session: PlaySession, addMusic: AddMusic = ::putMusicUnder) {
    val core = client
    val request = playback.request?.takeIf { playback.session?.sessionId == session.sessionId }
    if (core == null || request == null) {
        showToast("作品暂不可用，请重新打开后再保存", ToastLevel.ERROR)
        return
    }
    showToast("正在保存…")
    val app = getApplication<Application>()
    viewModelScope.launch {
        val named = savedPost(session)
        val quality = session.qualities.firstOrNull { it.active }?.id.orEmpty()
        val (message, level) = try {
            val post = core.play(request.copy(quality = quality))
            try {
                withContext(Dispatchers.IO) {
                    if (post.photos.isEmpty()) "已保存视频：${saveVideo(app, core, post.streamUrl, saveNaming.name(named))}" to ToastLevel.INFO
                    else savePhotos(app, core, post, { saveNaming.name(named, it, post.photos.size) }, addMusic)
                }
            } finally {
                withContext(NonCancellable) { runCatching { core.closePlay(post.sessionId) } }
            }
        } catch (e: CancellationException) {
            throw e
        } catch (e: Exception) {
            "保存失败，请检查网络和存储空间后重试" to ToastLevel.ERROR
        }
        showToast(message, level)
    }
}

/** Writes a clip (first file) with music (second) under it to the third. */
internal typealias AddMusic = suspend (Context, File, File, File) -> Unit

/** Saves [post]'s pictures in order; a 实况 one that cannot be put together is saved still, and one that fails does not stop the rest. */
private suspend fun savePhotos(context: Context, core: CoreClient, post: PlaySession, nameOf: (Int) -> String, addMusic: AddMusic): Pair<String, ToastLevel> {
    val photos = post.photos
    val work = File(context.cacheDir, "motion-${System.currentTimeMillis()}").apply { mkdirs() }
    var moving = 0
    var saved = 0
    try {
        photos.forEachIndexed { i, photo ->
            currentCoroutineContext().ensureActive()
            val each = nameOf(i)
            if (photo.isLive && runCatching { saveMotionPhoto(context, core, photo, post.streamUrl, each, work, addMusic) }.isSuccess) {
                moving++
                saved++
            } else {
                currentCoroutineContext().ensureActive()
                if (runCatching { saveImage(context, core, photo.url, each) }.isSuccess) saved++
            }
        }
    } finally {
        work.deleteRecursively()
    }
    val live = photos.count { it.isLive }
    if (live == 0 || saved == 0) return imageSaveSummary(saved, photos.size)
    val problems = listOfNotNull(
        "${live - moving} 张实况没能存成动态".takeIf { moving < live },
        "${photos.size - saved} 张图片失败".takeIf { saved < photos.size },
    )
    val done = "已保存 $saved 张图片到相册，其中 $moving 张动态照片"
    return if (problems.isEmpty()) done to ToastLevel.INFO else "$done；${problems.joinToString("，")}" to ToastLevel.WARN
}

/** Saves [photo], its clip and the post's [music] as one picture; the name ends in MP, as the format asks. */
private suspend fun saveMotionPhoto(context: Context, core: CoreClient, photo: SessionPhoto, music: String, name: String, work: File, addMusic: AddMusic) {
    val picture = core.download(core.resolveCoverUrl(photo.url), File(work, "picture")).readBytes()
    val jpeg = if (picture.toByteString(0, 3) == "ffd8ff".decodeHex()) picture else ByteArrayOutputStream().also {
        BitmapFactory.decodeByteArray(picture, 0, picture.size).compress(Bitmap.CompressFormat.JPEG, 95, it)
    }.toByteArray()
    val clip = File(work, "joined.mp4")
    addMusic(context, core.download(photo.liveUrl.toHttpUrl(), File(work, "clip")), core.download(music.toHttpUrl(), File(work, "music")), clip)
    saveToAlbum(context, "${name}MP", "jpg", "image/jpeg") { out ->
        out.write(motionPhotoHead(jpeg, clip.length()))
        clip.inputStream().use { it.copyTo(out) }
    }
}

private fun CoreClient.download(url: HttpUrl, to: File): File = http.newCall(Request.Builder().url(url).build()).execute().use { response ->
    check(response.isSuccessful)
    to.outputStream().use { checkNotNull(response.body).byteStream().copyTo(it) }
    to
}

/** Where [saveDownloads] puts its copies, as a file manager shows it. */
internal fun savedVideosFolder(context: Context): String =
    if (Build.VERSION.SDK_INT >= Build.VERSION_CODES.Q) "${Environment.DIRECTORY_MOVIES}/MyDouyin"
    else "Android/data/${context.packageName}/files/${Environment.DIRECTORY_MOVIES}"

/**
 * Copies finished downloads to [savedVideosFolder], where the album and file managers find them (#1781). The app keeps
 * its own to play offline.
 */
internal fun AppViewModel.saveDownloads(items: List<DownloadItem>) {
    val core = client ?: return showToast("离线下载暂不可用", ToastLevel.ERROR)
    val app = getApplication<Application>()
    showToast("正在存到手机…")
    viewModelScope.launch {
        var failed = 0
        var reason = ""
        for (item in items) {
            val episode = item.subtitle.ifBlank { if (item.totalEpisodes > 1) "第${item.episodeIndex + 1}集" else "" }
            val name = videoFileName("${item.title} $episode", item.jobId)
            try {
                withContext(Dispatchers.IO) { saveVideo(app, core, core.downloadExportUrl(item.jobId), name) }
            } catch (e: CancellationException) {
                throw e
            } catch (e: Exception) {
                failed++
                reason = e.message.orEmpty()
            }
        }
        val saved = items.size - failed
        if (failed == 0) showToast("已存 $saved 个视频到 ${savedVideosFolder(app)}")
        else showToast("已存 $saved 个视频，$failed 个失败：$reason", if (saved == 0) ToastLevel.ERROR else ToastLevel.WARN)
    }
}
