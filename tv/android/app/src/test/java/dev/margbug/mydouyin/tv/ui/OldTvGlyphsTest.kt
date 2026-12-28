package dev.margbug.mydouyin.tv.ui

import java.io.File
import org.junit.Assert.assertEquals
import org.junit.Assert.assertFalse
import org.junit.Test

/**
 * Old TVs carry only DroidSansFallback (CJK) and Roboto (Latin and basic punctuation). A symbol outside
 * them, as the ⌕ of the search pill on a Xiaomi TV 4, draws as an empty box (#1200), so the code of TV
 * screens keeps such symbols out and draws icons with [dev.margbug.mydouyin.tv.ui.theme.Glyph].
 */
class OldTvGlyphsTest {
    @Test fun tvScreensUseNoSymbolOldTvFontsLack() {
        val root = File("src/main/java/dev/margbug/mydouyin/tv")
        val offenders = root.walk()
            .filter { it.isFile && it.extension == "kt" && "/ui/phone/" !in it.invariantSeparatorsPath }
            .flatMap { file ->
                file.readLines().mapIndexedNotNull { i, line ->
                    val code = codeOf(line)
                    val missing = code.codePoints().toArray().filter(::lackedByOldTvFonts)
                    if (missing.isEmpty()) null
                    else "${file.relativeTo(root).invariantSeparatorsPath}:${i + 1} " +
                        missing.joinToString("") { String(Character.toChars(it)) }
                }
            }
            .toList()
        assertEquals("symbols old TV fonts draw as empty boxes; use Glyph or plain text", emptyList<String>(), offenders)
    }

    @Test fun theCheckKnowsWhatOldTvFontsHave() {
        assertEquals(listOf(true, true, true, true, true), "⌕↻★✓📱".codePoints().toArray().map(::lackedByOldTvFonts))
        assertFalse("搜索A·…×›−≤—".codePoints().toArray().any(::lackedByOldTvFonts))
    }

    /** [line] without its comment: what reaches the screen is in code, not in `//` or KDoc. */
    private fun codeOf(line: String): String {
        val trimmed = line.trimStart()
        if (trimmed.startsWith("//") || trimmed.startsWith("*") || trimmed.startsWith("/*")) return ""
        var quoted = false
        for (i in line.indices) {
            if (line[i] == '"' && (i == 0 || line[i - 1] != '\\')) quoted = !quoted
            if (!quoted && line.startsWith("//", i)) return line.substring(0, i)
        }
        return line
    }

    /** Blocks neither DroidSansFallback nor Roboto of Android 6 draws anything of, checked against their cmaps. */
    private fun lackedByOldTvFonts(cp: Int): Boolean = when (cp) {
        in 0x2190..0x21FF, // Arrows
        in 0x2300..0x23FF, // Miscellaneous Technical
        in 0x2500..0x257F, // Box Drawing
        in 0x2600..0x26FF, // Miscellaneous Symbols
        in 0x2700..0x27BF, // Dingbats
        -> true
        in 0x25A0..0x25FF -> cp != 0x25CA // Geometric Shapes, but ◊
        in 0x2200..0x22FF -> cp !in ROBOTO_MATH // Mathematical Operators
        else -> cp > 0xFFFF // emoji and every other supplementary-plane symbol
    }

    private companion object {
        val ROBOTO_MATH = setOf(0x2202, 0x2206, 0x220F, 0x2211, 0x2212, 0x221A, 0x221E, 0x222B, 0x2248, 0x2260, 0x2264, 0x2265)
    }
}
