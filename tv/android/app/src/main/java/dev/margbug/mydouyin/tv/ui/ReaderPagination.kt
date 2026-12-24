package dev.margbug.mydouyin.tv.ui

import androidx.compose.ui.text.TextMeasurer
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.unit.Constraints
import dev.margbug.mydouyin.tv.core.Episode

/** Touch tap hotzones in paginated mode (#481). */
enum class ReaderTapZone { PREV, NEXT, MENU }

internal const val READER_ZONE_LEFT_RATIO = 0.35f
internal const val READER_ZONE_RIGHT_RATIO = 0.65f
internal const val READER_ZONE_TOP_RATIO = 0.22f
internal const val READER_ZONE_BOTTOM_RATIO = 0.78f
internal const val READER_LONG_PRESS_MS = 450L

/**
 * Partitions a [width] x [height] viewport into 3 disjoint zones with zero dead gaps:
 * - [ReaderTapZone.MENU]: centered 30% x 56% rectangle (`[0.35W, 0.65W] x [0.22H, 0.78H]`)
 * - [ReaderTapZone.PREV]: upper-left L (`y < 0.22H` or `x < 0.35W && y <= 0.78H`)
 * - [ReaderTapZone.NEXT]: lower-right L (`y > 0.78H` or `x > 0.65W && y >= 0.22H`)
 */
internal fun classifyReaderTapZone(x: Float, y: Float, width: Float, height: Float): ReaderTapZone {
    if (width <= 0f || height <= 0f) return ReaderTapZone.MENU
    val leftX = width * READER_ZONE_LEFT_RATIO
    val rightX = width * READER_ZONE_RIGHT_RATIO
    val topY = height * READER_ZONE_TOP_RATIO
    val bottomY = height * READER_ZONE_BOTTOM_RATIO
    return when {
        y < topY -> ReaderTapZone.PREV
        y > bottomY -> ReaderTapZone.NEXT
        x < leftX -> ReaderTapZone.PREV
        x > rightX -> ReaderTapZone.NEXT
        else -> ReaderTapZone.MENU
    }
}

/** Normalizes a chapter paragraph into its indented display string. */
internal fun normalizeReaderParagraph(raw: String): String {
    val clean = raw.trim().replace(Regex("\\s*\\r?\\n+\\s*"), " ")
    return if (clean.isEmpty()) "" else "\u3000\u3000$clean"
}

/** One measured visual line inside a normalized paragraph string. */
data class MeasuredLine(
    val startChar: Int,
    val endChar: Int,
    val heightPx: Float,
)

/** One contiguous slice of a paragraph placed onto a discrete page. */
data class PageParagraphSlice(
    val paragraphIndex: Int,
    val startChar: Int,
    val endChar: Int,
    val text: String,
    val isParagraphEnd: Boolean,
)

/** One discrete measured page of a chapter. */
data class ReaderPage(
    val pageIndex: Int,
    val showHeader: Boolean,
    val slices: List<PageParagraphSlice>,
    val showEndFooter: Boolean,
    val usedHeightPx: Float,
) {
    /** Anchor pointing to the first character rendered on this page. */
    val firstAnchor: ReaderAnchor
        get() = slices.firstOrNull()?.let { ReaderAnchor(it.paragraphIndex, it.startChar) } ?: ReaderAnchor(0, 0)
}

/**
 * Slices a chapter's [paragraphs] into exact discrete [ReaderPage]s using measured line heights.
 * Guarantees:
 * - No line is clipped vertically across page boundaries (except if a single block exceeds [viewportHeightPx]).
 * - Concatenating slices per paragraph reconstructs 100% of normalized text with zero drops or duplicates.
 * - The last page is naturally top-aligned; end footer appears on it only if it fits without creating an empty page.
 */
internal fun paginateChapter(
    paragraphs: List<String>,
    viewportHeightPx: Float,
    headerHeightPx: Float,
    paraGapPx: Float,
    endFooterHeightPx: Float,
    imageHeightPx: (paragraphIndex: Int) -> Float? = { null },
    measureLines: (displayText: String) -> List<MeasuredLine>,
): List<ReaderPage> {
    val maxH = viewportHeightPx.coerceAtLeast(1f)
    val gap = paraGapPx.coerceAtLeast(0f)
    val pages = mutableListOf<ReaderPage>()
    var showHeader = true
    var usedHeight = headerHeightPx.coerceAtLeast(0f)
    var slices = mutableListOf<PageParagraphSlice>()

    fun flushPage() {
        pages += ReaderPage(
            pageIndex = pages.size,
            showHeader = showHeader,
            slices = slices.toList(),
            showEndFooter = false,
            usedHeightPx = usedHeight,
        )
        showHeader = false
        usedHeight = 0f
        slices = mutableListOf()
    }

    for (paragraphIndex in paragraphs.indices) {
        // A picture takes its paragraph whole: on this page if it fits, else atop the next (#1104).
        val imageH = imageHeightPx(paragraphIndex)
        if (imageH != null) {
            val h = imageH.coerceIn(1f, maxH)
            if ((showHeader || slices.isNotEmpty()) && usedHeight + (if (slices.isNotEmpty()) gap else 0f) + h > maxH) flushPage()
            usedHeight += (if (slices.isNotEmpty()) gap else 0f) + h
            slices += PageParagraphSlice(paragraphIndex, startChar = 0, endChar = 0, text = "", isParagraphEnd = true)
            continue
        }
        val displayText = normalizeReaderParagraph(paragraphs[paragraphIndex])
        if (displayText.isEmpty()) continue
        val lines = measureLines(displayText)
        if (lines.isEmpty()) continue

        var lineIdx = 0
        while (lineIdx < lines.size) {
            val topGap = if (lineIdx == 0 && slices.isNotEmpty()) gap else 0f
            val firstLineH = lines[lineIdx].heightPx.coerceAtLeast(0f)
            val pageHasContent = showHeader || slices.isNotEmpty()
            if (pageHasContent && usedHeight + topGap + firstLineH > maxH) {
                flushPage()
            }

            val effectiveGap = if (lineIdx == 0 && slices.isNotEmpty()) gap else 0f
            val sliceStartLine = lineIdx
            var sliceHeight = effectiveGap + lines[lineIdx].heightPx.coerceAtLeast(0f)
            var endLine = lineIdx
            while (endLine + 1 < lines.size) {
                val nextH = lines[endLine + 1].heightPx.coerceAtLeast(0f)
                if (usedHeight + sliceHeight + nextH <= maxH) {
                    sliceHeight += nextH
                    endLine++
                } else {
                    break
                }
            }

            val startChar = lines[sliceStartLine].startChar.coerceIn(0, displayText.length)
            val endChar = lines[endLine].endChar.coerceIn(startChar, displayText.length)
            if (endChar > startChar) {
                slices += PageParagraphSlice(
                    paragraphIndex = paragraphIndex,
                    startChar = startChar,
                    endChar = endChar,
                    text = displayText.substring(startChar, endChar),
                    isParagraphEnd = endLine == lines.lastIndex,
                )
            }
            usedHeight += sliceHeight
            lineIdx = endLine + 1
        }
    }

    val footerH = endFooterHeightPx.coerceAtLeast(0f)
    val fitsEndFooter = footerH > 0f && usedHeight + footerH <= maxH
    pages += ReaderPage(
        pageIndex = pages.size,
        showHeader = showHeader,
        slices = slices.toList(),
        showEndFooter = fitsEndFooter,
        usedHeightPx = if (fitsEndFooter) usedHeight + footerH else usedHeight,
    )
    return pages
}

/** Normalized height/width ratio for a chapter picture; unknown or invalid values default to 1:1. */
internal fun normalizedReaderImageRatio(ratio: Double): Float =
    ratio.takeIf { it.isFinite() && it > 0.0 }?.toFloat()?.coerceIn(0.05f, 20f) ?: 1f

/** A chapter picture's height at [widthPx]; one of unknown shape is drawn square. */
internal fun readerImageHeightPx(ratio: Double, widthPx: Float): Float = widthPx * normalizedReaderImageRatio(ratio)

/** Measures visual lines using Compose [TextMeasurer], returning a contiguous partition of `[0, text.length)`. */
internal fun measureTextLines(
    textMeasurer: TextMeasurer,
    text: String,
    style: TextStyle,
    maxWidthPx: Int,
): List<MeasuredLine> {
    if (text.isEmpty() || maxWidthPx <= 0) return emptyList()
    val layout = textMeasurer.measure(
        text = text,
        style = style,
        constraints = Constraints(maxWidth = maxWidthPx),
    )
    val count = layout.lineCount
    if (count <= 0) return emptyList()
    return List(count) { i ->
        val start = layout.getLineStart(i).coerceIn(0, text.length)
        val end = if (i + 1 < count) {
            layout.getLineStart(i + 1).coerceIn(start, text.length)
        } else {
            text.length
        }
        val height = (layout.getLineBottom(i) - layout.getLineTop(i)).coerceAtLeast(1f)
        MeasuredLine(startChar = start, endChar = end, heightPx = height)
    }
}

/** Maps a `(paragraphIndex, charOffset)` reading anchor to the page index containing it. */
internal fun findPageForAnchor(pages: List<ReaderPage>, anchor: ReaderAnchor): Int {
    if (pages.isEmpty()) return 0
    val targetP = anchor.paragraphIndex.coerceAtLeast(0)
    val targetC = anchor.charOffset.coerceAtLeast(0)
    for (page in pages) {
        for (slice in page.slices) {
            if (slice.paragraphIndex == targetP) {
                if (targetC in slice.startChar until slice.endChar) return page.pageIndex
                if (targetC == slice.endChar && slice.isParagraphEnd) return page.pageIndex
            }
        }
    }
    val lastSamePara = pages.lastOrNull { page -> page.slices.any { it.paragraphIndex == targetP } }
    if (lastSamePara != null) return lastSamePara.pageIndex
    val nextPage = pages.firstOrNull { page -> page.slices.any { it.paragraphIndex >= targetP } }
    if (nextPage != null) return nextPage.pageIndex
    return pages.lastIndex
}

internal const val TOC_RANGE_SIZE = 100

data class TocRange(
    val label: String,
    val startIndex: Int,
    val endIndexInclusive: Int,
    val listStartIndex: Int,
)

/** Builds 100-chapter range jump chips for the in-reader TOC drawer in normal or reversed order. */
internal fun buildTocRanges(totalChapters: Int, reversed: Boolean, rangeSize: Int = TOC_RANGE_SIZE): List<TocRange> {
    if (totalChapters <= 0 || rangeSize <= 0) return emptyList()
    val count = (totalChapters + rangeSize - 1) / rangeSize
    if (!reversed) {
        return List(count) { g ->
            val start = g * rangeSize
            val end = minOf(totalChapters - 1, start + rangeSize - 1)
            TocRange(
                label = "${start + 1}-${end + 1}",
                startIndex = start,
                endIndexInclusive = end,
                listStartIndex = start,
            )
        }
    }
    return List(count) { g ->
        val origGroup = count - 1 - g
        val start = origGroup * rangeSize
        val end = minOf(totalChapters - 1, start + rangeSize - 1)
        val listStart = (totalChapters - 1 - end).coerceAtLeast(0)
        TocRange(
            label = "${end + 1}-${start + 1}",
            startIndex = start,
            endIndexInclusive = end,
            listStartIndex = listStart,
        )
    }
}

/** Finds the active chapter's index inside the displayed (normal or reversed) TOC list, or -1 if absent. */
internal fun findTocDisplayIndex(
    episodes: List<Episode>,
    currentItemId: String,
    currentChapterIndex: Int,
    reversed: Boolean,
): Int {
    if (episodes.isEmpty()) return -1
    val origPos = when {
        currentItemId.isNotEmpty() -> episodes.indexOfFirst { it.id == currentItemId }
            .takeIf { it >= 0 }
            ?: episodes.indexOfFirst { it.index == currentChapterIndex }
        else -> episodes.indexOfFirst { it.index == currentChapterIndex }
    }
    if (origPos < 0) return -1
    return if (reversed) episodes.lastIndex - origPos else origPos
}

/** Computes a list index that centers [targetIndex] inside a vertical viewport. */
internal fun centeredTocTargetIndex(targetIndex: Int, totalCount: Int, visibleItemsEstimate: Int = 9): Int {
    if (totalCount <= 0 || targetIndex < 0) return 0
    val clamped = targetIndex.coerceIn(0, totalCount - 1)
    return (clamped - (visibleItemsEstimate / 2)).coerceAtLeast(0)
}
