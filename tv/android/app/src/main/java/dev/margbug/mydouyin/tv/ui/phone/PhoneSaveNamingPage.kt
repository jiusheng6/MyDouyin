package dev.margbug.mydouyin.tv.ui.phone

import androidx.compose.foundation.clickable
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.ExperimentalLayoutApi
import androidx.compose.foundation.layout.FlowRow
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.width
import androidx.compose.runtime.Composable
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.unit.dp
import dev.margbug.mydouyin.tv.image.SaveNaming
import dev.margbug.mydouyin.tv.image.SaveTag
import dev.margbug.mydouyin.tv.image.SavedPost
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.designsystem.MyDouyinColors
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneChip
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneHairlineDivider
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneSecondaryButton
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneSectionGroup
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneText
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneTypography
import dev.margbug.mydouyin.tv.ui.theme.LocalAccent

private val SAMPLE_VIDEO = SavedPost(
    "抖音", "热可可", "rekeke2021",
    "马上夏天了，终于到了不靠颜值比拼的时候了！今天带大家去海边看日落，顺便试试新买的相机，记得看到最后 #夏天 #海边", "6949876543210123456", "2021-04-11",
)
private val SAMPLE_PICTURES = SavedPost("推特", "Yellow FQ", "davidella5", "试试水", "1612521234567890123", "2026-12-30")

/** What [naming] calls a video, its cover and the pictures of a post. */
internal fun saveNamingSamples(naming: SaveNaming): List<Pair<String, String>> = listOf(
    "视频" to naming.name(SAMPLE_VIDEO) + ".mp4",
    "封面" to naming.name(SAMPLE_VIDEO, cover = true) + ".jpg",
    "多图" to naming.name(SAMPLE_PICTURES, 0, 2) + ".jpg",
    "" to naming.name(SAMPLE_PICTURES, 1, 2) + ".jpg",
)

/** 设置 → 保存文件命名 (#1890). */
@OptIn(ExperimentalLayoutApi::class)
@Composable
internal fun PhoneSaveNamingPage(vm: AppViewModel, onBack: () -> Unit) {
    val tokens = MyDouyinColors.current
    val naming = vm.saveNaming
    SubpageScaffold(SettingsSubpage.SAVE_NAMING.title, onBack) {
        item(key = "template") {
            Column {
                PhoneSectionGroup(title = "命名格式") {
                    Column(Modifier.fillMaxWidth().padding(14.dp), verticalArrangement = Arrangement.spacedBy(10.dp)) {
                        SettingsTextField(
                            value = naming.template,
                            onValueChange = { vm.updateSaveNaming(naming.copy(template = it)) },
                            placeholder = "留空则用默认格式",
                            onDone = {},
                            singleLine = false,
                            modifier = Modifier.fillMaxWidth(),
                        )
                        if (naming != SaveNaming()) PhoneSecondaryButton("恢复默认", { vm.updateSaveNaming(SaveNaming()) }, height = 34.dp)
                    }
                }
                SectionFooter("保存到相册的视频、图片和封面都按它命名，所有平台通用。文件名里不能用的符号会自动去掉。")
            }
        }
        item(key = "preview") {
            PhoneSectionGroup(title = "预览") {
                Column(Modifier.fillMaxWidth().padding(14.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                    saveNamingSamples(naming).forEach { (kind, name) ->
                        Row(horizontalArrangement = Arrangement.spacedBy(10.dp)) {
                            PhoneText(kind, Modifier.width(30.dp), style = PhoneTypography.meta, color = tokens.textTertiary)
                            PhoneText(name, Modifier.weight(1f), style = PhoneTypography.meta, color = tokens.textPrimary)
                        }
                    }
                }
            }
        }
        item(key = "tags") {
            PhoneSectionGroup(title = "标签（点一下加到末尾）") {
                SaveTag.entries.forEachIndexed { i, tag ->
                    if (i > 0) PhoneHairlineDivider()
                    Row(
                        Modifier.fillMaxWidth().clickable(role = Role.Button) {
                            val t = naming.template
                            vm.updateSaveNaming(naming.copy(template = t + (if (t.isEmpty() || t.last() in "_- ") "" else "_") + tag.token))
                        }.padding(horizontal = 14.dp, vertical = 11.dp),
                        verticalAlignment = Alignment.CenterVertically,
                        horizontalArrangement = Arrangement.spacedBy(12.dp),
                    ) {
                        PhoneText(tag.token, Modifier.width(84.dp), style = PhoneTypography.label, color = LocalAccent.current, maxLines = 1)
                        PhoneText(tag.label, Modifier.weight(1f), style = PhoneTypography.meta, color = tokens.textSecondary)
                    }
                }
            }
        }
        item(key = "length") {
            Column {
                PhoneSectionGroup(title = "作品描述最多保留") {
                    FlowRow(Modifier.fillMaxWidth().padding(14.dp), horizontalArrangement = Arrangement.spacedBy(8.dp), verticalArrangement = Arrangement.spacedBy(8.dp)) {
                        SaveNaming.TITLE_MAX_CHOICES.forEach { n ->
                            PhoneChip("$n 字", n == naming.titleMax, { vm.updateSaveNaming(naming.copy(titleMax = n)) })
                        }
                    }
                }
                SectionFooter("不超过这个字数就全部保留；超过时在字数内最后一个标点、空格或换行处断开，没有停顿才直接截断。")
            }
        }
    }
}
