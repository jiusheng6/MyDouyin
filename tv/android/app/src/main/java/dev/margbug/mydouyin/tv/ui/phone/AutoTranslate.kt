package dev.margbug.mydouyin.tv.ui.phone

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.padding
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.setValue
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.TextStyle
import androidx.compose.ui.unit.dp
import dev.margbug.mydouyin.tv.core.CoreClient
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneText
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneTypography
import kotlinx.coroutines.CoroutineScope

/** The sites whose captions and comments 自动翻译 puts into Chinese (#1651). */
internal val TranslatedModes = setOf(Mode.TIKTOK, Mode.YOUTUBE)

/** 自动翻译 as a comments surface reads and flips it. */
internal interface AutoTranslateSwitch {
    var on: Boolean
}

private class AutoTranslateSetting(private val vm: AppViewModel) : AutoTranslateSwitch {
    override var on: Boolean
        get() = vm.settings.autoTranslate
        set(value) = vm.updateSettings { it.copy(autoTranslate = value) }
}

/** The comments of [target] as this app's screens open them, following the 自动翻译 setting. */
internal fun AppViewModel.commentsController(
    core: CoreClient,
    scope: CoroutineScope,
    target: CommentTarget,
    initialScope: CommentScope = if (target.hasEpisodeTab) CommentScope.EPISODE else CommentScope.SERIES,
) = CommentsController(
    core, scope, target, initialScope,
    autoTranslate = if (target.mode in TranslatedModes) AutoTranslateSetting(this) else null,
    onMessage = { showToast(it) },
)

/** Draws [text], or its Chinese with a way back to it while 自动翻译 is on and the core has one. */
@Composable
internal fun AutoTranslated(vm: AppViewModel, mode: Mode, text: String, linkStyle: TextStyle = PhoneTypography.meta, linkModifier: Modifier = Modifier, content: @Composable (String) -> Unit) {
    val wanted = vm.settings.autoTranslate && mode in TranslatedModes && text.isNotBlank()
    LaunchedEffect(wanted, mode, text) { if (wanted) vm.translateCaption(mode, text) }
    val translated = if (wanted) vm.captionTranslations[text] else null
    if (translated == null) return content(text)
    var original by remember(text) { mutableStateOf(false) }
    Column {
        content(if (original) text else translated)
        PhoneText(
            if (original) "查看译文" else "已自动翻译 · 查看原文",
            linkModifier.clickable(role = Role.Button) { original = !original }.padding(vertical = 2.dp),
            style = linkStyle.copy(fontWeight = FontWeight.Medium),
            maxLines = 1,
        )
    }
}
