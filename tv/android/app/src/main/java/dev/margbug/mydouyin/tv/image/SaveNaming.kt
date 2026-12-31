package dev.margbug.mydouyin.tv.image

import dev.margbug.mydouyin.tv.core.MediaCard
import dev.margbug.mydouyin.tv.core.PlaySession
import dev.margbug.mydouyin.tv.ui.AppViewModel
import java.io.File
import java.text.SimpleDateFormat
import java.util.Date
import java.util.Locale
import kotlinx.serialization.json.JsonPrimitive
import kotlinx.serialization.json.contentOrNull

/** What a file saved from a post can be named after (#1890); a part its site does not give is "". */
internal data class SavedPost(
    val platform: String,
    val author: String = "",
    val authorId: String = "",
    val title: String = "",
    val id: String = "",
    val date: String = "",
)

/** The tags of a template, as 设置 lists them. */
internal enum class SaveTag(val key: String, val label: String) {
    PLATFORM("platform", "平台名，如 抖音、推特"),
    AUTHOR("author", "作者名"),
    AUTHOR_ID("author_id", "作者 ID：抖音号或 @用户名，取不到时用平台内部 ID"),
    TITLE("title", "作品描述，太长时按下面的字数断句"),
    ID("id", "作品 ID"),
    DATE("date", "发布日期，平台没给时用保存当天"),
    INDEX("index", "第几张图；不写时多图自动加 _1、_2");

    val token: String get() = "{$key}"
}

/** How saved videos, pictures and covers are named (#1890): [template] with its tags filled in, a description over [titleMax] characters cut at a pause. */
internal data class SaveNaming(val template: String = DEFAULT_TEMPLATE, val titleMax: Int = DEFAULT_TITLE_MAX) {
    /** The name, without extension, of picture [index] (from 0) of [total], or of the post's [cover]. */
    fun name(post: SavedPost, index: Int = 0, total: Int = 1, cover: Boolean = false): String {
        val pattern = template.ifBlank { DEFAULT_TEMPLATE }
        val suffix = (if (total > 1 && SaveTag.INDEX.token !in pattern) "_${index + 1}" else "") + if (cover) "_封面" else ""
        val room = MAX_NAME_BYTES - suffix.utf8Size()
        fun fill(title: String) = cleanFileName(TAG.replace(pattern) { m ->
            when (SaveTag.entries.firstOrNull { it.key == m.groupValues[1] }) {
                SaveTag.PLATFORM -> post.platform
                SaveTag.AUTHOR -> post.author
                SaveTag.AUTHOR_ID -> post.authorId
                SaveTag.TITLE -> title
                SaveTag.ID -> post.id
                SaveTag.DATE -> post.date
                SaveTag.INDEX -> "${index + 1}"
                null -> m.value
            }
        })
        var title = shortTitle(post.title, titleMax)
        var name = fill(title)
        while (name.utf8Size() > room && title.isNotEmpty()) {
            title = title.dropLastCharacter()
            name = fill(title)
        }
        while (name.utf8Size() > room) name = name.dropLastCharacter()
        return name.ifEmpty { "MyDouyin_${System.currentTimeMillis()}" } + suffix
    }

    companion object {
        const val DEFAULT_TEMPLATE = "{platform}_{author}_{author_id}_{title}"
        const val DEFAULT_TITLE_MAX = 40
        val TITLE_MAX_CHOICES = listOf(20, 30, 40, 60)
    }
}

/** A file system takes 255 bytes; the rest is for the extension, a Motion Photo's MP and the album's " (1)". */
private const val MAX_NAME_BYTES = 230
private val TAG = Regex("\\{(\\w+)\\}")
private val FORBIDDEN = Regex("[\\\\/:*?\"<>|#\\p{Cntrl}\\u200B\\u200E\\u200F\\u202A-\\u202E\\u2066-\\u2069\\uFEFF]")
private const val PAUSES = "，。！？；：、…,.!?;:#"

private fun String.utf8Size() = toByteArray().size

private fun String.dropLastCharacter(): String = substring(0, offsetByCodePoints(length, -1))

/** [text] without what a file name cannot hold, and without the doubled or loose separators a missing part leaves. */
private fun cleanFileName(text: String): String =
    text.replace(FORBIDDEN, " ").replace(Regex("\\s+"), " ").replace(Regex(" ?_[_ ]*"), "_").trim(' ', '_', '.')

/** [text] whole when it has at most [max] characters, else up to its last punctuation or space within them, else its first [max]. */
internal fun shortTitle(text: String, max: Int): String {
    val whole = text.trim()
    if (whole.codePointCount(0, whole.length) <= max) return whole
    val end = whole.offsetByCodePoints(0, max)
    // A pause right at the start would leave next to nothing of the description.
    val least = whole.offsetByCodePoints(0, max / 4)
    val cut = (end downTo least).firstOrNull { whole.pausesAt(it) } ?: return whole.substring(0, end)
    return whole.substring(0, cut).trimEnd { it.isWhitespace() || it in PAUSES }
}

private fun String.pausesAt(i: Int): Boolean {
    val c = this[i]
    if (c in ".,:" && getOrNull(i - 1)?.isDigit() == true && getOrNull(i + 1)?.isDigit() == true) return false // 3.5, 1,000, 8:30
    return c.isWhitespace() || c in PAUSES
}

private val DAY = Regex("\\d{4}-\\d{2}-\\d{2}")

private fun dayOf(date: Date): String = SimpleDateFormat("yyyy-MM-dd", Locale.US).format(date)

private fun MediaCard.extraText(key: String): String = (extra[key] as? JsonPrimitive)?.contentOrNull?.trim().orEmpty()

internal fun AppViewModel.savedPost(card: MediaCard): SavedPost = SavedPost(
    platform = modeInfo(card.source).label,
    author = card.author,
    authorId = card.extraText("authorHandle").removePrefix("@").ifEmpty { card.extraText("authorUid") }.ifEmpty { card.authorId },
    title = card.title.ifBlank { card.extraText("text") },
    id = card.id,
    date = DAY.find(card.extraText("pubTime"))?.value ?: dayOf(Date()),
)

/** The post [session] plays, with what only its card in the feed tells. */
internal fun AppViewModel.savedPost(session: PlaySession?): SavedPost {
    val s = session ?: return currentPlayerCard()?.let(::savedPost) ?: SavedPost("MyDouyin")
    val card = listOfNotNull(playbackQueue?.current, playOrigin).firstOrNull { it.source == s.source && it.id == s.id }
    val post = savedPost(card ?: MediaCard(s.source, s.id, authorId = s.authorId))
    return post.copy(
        author = s.author.ifBlank { post.author },
        authorId = post.authorId.ifBlank { s.authorId },
        title = s.title.ifBlank { post.title },
        date = DAY.find(s.pubTime)?.value ?: if (s.publishedAt > 0) dayOf(Date(s.publishedAt * 1000)) else post.date,
    )
}

/** A new empty file [name].[ext] in [dir], numbered as the album does when there is one already. */
internal fun newFile(dir: File, name: String, ext: String): File =
    generateSequence(0) { it + 1 }.map { File(dir, if (it == 0) "$name.$ext" else "$name ($it).$ext") }.first { it.createNewFile() }
