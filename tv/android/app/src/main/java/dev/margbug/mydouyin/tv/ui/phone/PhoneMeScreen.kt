package dev.margbug.mydouyin.tv.ui.phone

import android.graphics.BitmapFactory
import androidx.activity.compose.BackHandler
import androidx.activity.compose.rememberLauncherForActivityResult
import androidx.activity.result.PickVisualMediaRequest
import androidx.activity.result.contract.ActivityResultContracts
import androidx.compose.foundation.Image
import androidx.compose.foundation.background
import androidx.compose.foundation.clickable
import androidx.compose.foundation.horizontalScroll
import androidx.compose.foundation.layout.Arrangement
import androidx.compose.foundation.layout.Box
import androidx.compose.foundation.layout.BoxWithConstraints
import androidx.compose.foundation.layout.Column
import androidx.compose.foundation.layout.PaddingValues
import androidx.compose.foundation.layout.Row
import androidx.compose.foundation.layout.Spacer
import androidx.compose.foundation.layout.fillMaxSize
import androidx.compose.foundation.layout.fillMaxWidth
import androidx.compose.foundation.layout.imePadding
import androidx.compose.foundation.layout.offset
import androidx.compose.foundation.layout.padding
import androidx.compose.foundation.layout.size
import androidx.compose.foundation.lazy.grid.GridCells
import androidx.compose.foundation.lazy.grid.GridItemSpan
import androidx.compose.foundation.lazy.grid.LazyVerticalGrid
import androidx.compose.foundation.lazy.grid.itemsIndexed
import androidx.compose.foundation.lazy.grid.rememberLazyGridState
import androidx.compose.foundation.rememberScrollState
import androidx.compose.foundation.shape.CircleShape
import androidx.compose.foundation.verticalScroll
import androidx.compose.runtime.Composable
import androidx.compose.runtime.LaunchedEffect
import androidx.compose.runtime.getValue
import androidx.compose.runtime.mutableStateOf
import androidx.compose.runtime.remember
import androidx.compose.runtime.rememberCoroutineScope
import androidx.compose.runtime.saveable.rememberSaveable
import androidx.compose.runtime.setValue
import androidx.compose.runtime.snapshotFlow
import androidx.compose.ui.Alignment
import androidx.compose.ui.Modifier
import androidx.compose.ui.draw.alpha
import androidx.compose.ui.draw.clip
import androidx.compose.ui.graphics.asImageBitmap
import androidx.compose.ui.platform.LocalContext
import androidx.compose.ui.res.stringResource
import androidx.compose.ui.semantics.Role
import androidx.compose.ui.text.font.FontWeight
import androidx.compose.ui.text.style.TextAlign
import androidx.compose.ui.unit.dp
import androidx.compose.ui.unit.sp
import dev.margbug.mydouyin.tv.R
import dev.margbug.mydouyin.tv.core.Mode
import dev.margbug.mydouyin.tv.core.MyProfile
import dev.margbug.mydouyin.tv.core.ProfileEdit
import dev.margbug.mydouyin.tv.ui.AppViewModel
import dev.margbug.mydouyin.tv.ui.ErrorPane
import dev.margbug.mydouyin.tv.ui.Load
import dev.margbug.mydouyin.tv.ui.StatusMessage
import dev.margbug.mydouyin.tv.ui.designsystem.AvatarBadgeView
import dev.margbug.mydouyin.tv.ui.designsystem.MyDouyinColors
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneBottomSheet
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneCard
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneChip
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneHairlineDivider
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcon
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneIcons
import dev.margbug.mydouyin.tv.ui.designsystem.PhonePrimaryButton
import dev.margbug.mydouyin.tv.ui.designsystem.PhonePullToRefreshBox
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneSecondaryButton
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneSectionGroup
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneSegmentedControl
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneText
import dev.margbug.mydouyin.tv.ui.designsystem.PhoneTypography
import dev.margbug.mydouyin.tv.ui.nearGridEnd
import dev.margbug.mydouyin.tv.ui.theme.LocalAccent
import dev.margbug.mydouyin.tv.ui.valueOrNull
import kotlinx.coroutines.launch

/**
 * 我的 (#1702), of the platform being browsed (#2009): the user's own page on Douyin or TikTok, their lists and what they
 * may change there, and elsewhere [PlatformMe].
 */
@Composable
internal fun PhoneMeScreen(vm: AppViewModel) {
    val me = vm.myPage
    val mode = me.mode
    var privacyOpen by rememberSaveable { mutableStateOf(false) }
    if (privacyOpen) return PhonePrivacyPage(vm, mode) { privacyOpen = false }
    var people by rememberSaveable { mutableStateOf<MyPeople?>(null) }
    people?.let { return PhonePeoplePage(vm, mode, it) { people = null } }
    var praised by remember { mutableStateOf<MyProfile?>(null) }
    var editing by remember { mutableStateOf<MyProfile?>(null) }
    val signedIn = vm.isSignedIn(mode)
    val locked = vm.platformLocks.isLocked(mode)

    Column(Modifier.fillMaxSize().background(MyDouyinColors.current.canvas)) {
        Row(
            Modifier.fillMaxWidth().padding(start = 16.dp, end = 16.dp, top = 8.dp, bottom = 12.dp),
            verticalAlignment = Alignment.CenterVertically,
        ) {
            PhoneText(stringResource(R.string.me_title), style = PhoneTypography.pageTitle.copy(fontSize = 24.sp, fontWeight = FontWeight.Bold), maxLines = 1)
            val modes = vm.myPageModes
            Row(
                Modifier.weight(1f).padding(start = 16.dp).horizontalScroll(rememberScrollState()),
                horizontalArrangement = Arrangement.spacedBy(8.dp, Alignment.End),
            ) {
                if (modes.size > 1) modes.forEach { PhoneChip(vm.modeInfo(it).label, selected = it == mode, onClick = { me.mode = it }) }
            }
        }
        if (locked) return@Column PlatformLockPane(vm, mode)
        if (mode !in MyPageModes) return@Column PlatformMe(vm, mode)
        if (mode == Mode.HONGGUO) return@Column HongguoMe(vm)
        if (!signedIn) return@Column SignInCard(vm, mode)

        val profile = me.profiles[mode]
        LaunchedEffect(mode, profile == null) { if (profile == null) me.load(mode) }
        LaunchedEffect(mode, me.list, vm.feeds[vm.feedKey(mode, me.list.channel)] == null) { vm.openMyList() }
        MyLists(vm, mode) {
            when (profile) {
                is Load.Ready -> MyHeader(vm, mode, profile.value, onLikes = { praised = profile.value }, onPeople = { people = it }, onEdit = { editing = profile.value }, onPrivacy = { privacyOpen = true })
                is Load.Failed -> ErrorPane(vm, profile.error, autoFocus = false, mode = mode) { me.load(mode) }
                else -> StatusMessage(stringResource(R.string.me_loading))
            }
        }
    }
    editing?.let { EditProfileSheet(vm, mode, it) { editing = null } }
    praised?.let { LikesSheet(it) { praised = null } }
}

@Composable
private fun SignInCard(vm: AppViewModel, mode: Mode) {
    PhoneCard(Modifier.fillMaxWidth().padding(horizontal = 16.dp)) {
        Column(Modifier.fillMaxWidth().padding(24.dp), horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(14.dp)) {
            PhoneText(
                stringResource(R.string.me_sign_in_hint, mode.fallbackLabel), style = PhoneTypography.body,
                color = MyDouyinColors.current.textSecondary, textAlign = TextAlign.Center,
            )
            PhonePrimaryButton(stringResource(R.string.me_sign_in), { vm.openAccount(mode) })
        }
    }
}

/** [header], then the works of the list chosen, three abreast (four on a tablet). */
@Composable
private fun MyLists(vm: AppViewModel, mode: Mode, header: @Composable () -> Unit) {
    val me = vm.myPage
    val key = vm.feedKey(mode, me.list.channel)
    val feed = vm.feeds[key]
    val page = feed?.load?.valueOrNull
    val works = page?.items.orEmpty()
    val grid = rememberLazyGridState()
    PhonePullToRefreshBox(refreshing = feed?.refreshing == true, onRefresh = vm::refreshMyPage, modifier = Modifier.fillMaxSize()) {
        BoxWithConstraints(Modifier.fillMaxSize()) {
            val columns = if (maxWidth >= 680.dp) 4 else 3
            if (page?.hasMore == true) LaunchedEffect(key, page.nextCursor, columns) {
                snapshotFlow { nearGridEnd(grid.layoutInfo.visibleItemsInfo.lastOrNull()?.index?.minus(HEADER_ITEMS), works.size, columns) }
                    .collect { near -> if (near) vm.loadMore(mode, me.list.channel) }
            }
            LazyVerticalGrid(
                GridCells.Fixed(columns),
                Modifier.fillMaxSize(),
                grid,
                PaddingValues(bottom = phoneListBottomPadding()),
                horizontalArrangement = Arrangement.spacedBy(1.5.dp),
                verticalArrangement = Arrangement.spacedBy(1.5.dp),
            ) {
                item("header", { GridItemSpan(maxLineSpan) }) { header() }
                item("lists", { GridItemSpan(maxLineSpan) }) {
                    val lists = MyList.of(mode)
                    val labels = lists.associateWith { stringResource(it.label) }
                    PhoneSegmentedControl(
                        lists, me.list, { labels.getValue(it) }, { me.list = it },
                        Modifier.fillMaxWidth().padding(start = 16.dp, end = 16.dp, top = 6.dp, bottom = 12.dp),
                    )
                }
                itemsIndexed(works, key = { i, c -> "${c.id}:$i" }) { i, card ->
                    DouyinWorkTile(card, playing = false, onClick = { vm.openCard(card, works, key) }, onLongClick = { vm.openCardMenu(card, "$key/$i", works, key) })
                }
                item("status", { GridItemSpan(maxLineSpan) }) {
                    when (val load = feed?.load) {
                        is Load.Failed -> ErrorPane(vm, load.error, autoFocus = false, mode = mode) { vm.refreshMyPage() }
                        is Load.Ready -> when {
                            works.isEmpty() -> StatusMessage(stringResource(R.string.me_empty))
                            feed.loadMoreError != null -> ErrorPane(vm, feed.loadMoreError, autoFocus = false, mode = mode) { vm.loadMore(mode, me.list.channel) }
                            page?.hasMore == true -> StatusMessage(stringResource(R.string.me_loading))
                            else -> Unit
                        }
                        else -> StatusMessage(stringResource(R.string.me_loading))
                    }
                }
            }
        }
    }
}

/** The rows above the works. */
private const val HEADER_ITEMS = 2

@Composable
private fun MyHeader(
    vm: AppViewModel, mode: Mode, p: MyProfile, onLikes: () -> Unit, onPeople: (MyPeople) -> Unit, onEdit: () -> Unit, onPrivacy: () -> Unit,
) {
    val tokens = MyDouyinColors.current
    Column(Modifier.fillMaxWidth().padding(horizontal = 16.dp, vertical = 6.dp), verticalArrangement = Arrangement.spacedBy(14.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically, horizontalArrangement = Arrangement.spacedBy(14.dp)) {
            AvatarBadgeView(name = p.name, url = p.avatar, size = 76.dp)
            Column(verticalArrangement = Arrangement.spacedBy(4.dp)) {
                PhoneText(p.name, style = PhoneTypography.pageTitle.copy(fontSize = 21.sp, lineHeight = 26.sp, fontWeight = FontWeight.Bold), maxLines = 2)
                val handle = if (mode == Mode.DOUYIN) stringResource(R.string.me_douyin_id, p.handle) else "@${p.handle}"
                val place = if (p.place.isEmpty()) "" else " · " + stringResource(R.string.me_place, p.place)
                PhoneText(handle + place, style = PhoneTypography.caption, color = tokens.textSecondary, maxLines = 1)
            }
        }
        Row(Modifier.offset(x = (-10).dp), verticalAlignment = Alignment.Bottom) {
            StatButton(p.likes, stringResource(R.string.me_stat_likes), onLikes)
            StatButton(p.following, stringResource(R.string.me_stat_following)) { onPeople(MyPeople.FOLLOWING) }
            StatButton(p.followers, stringResource(R.string.me_stat_followers)) { onPeople(MyPeople.FOLLOWERS) }
        }
        if (p.signature.isBlank()) {
            PhoneText(stringResource(R.string.me_no_bio), style = PhoneTypography.body.copy(fontSize = 14.sp), color = tokens.textTertiary)
        } else {
            ExpandableBio(p.signature, PhoneTypography.body.copy(fontSize = 14.sp, lineHeight = 21.sp), tokens.textPrimary, stringResource(R.string.me_more))
        }
        Row(Modifier.fillMaxWidth(), horizontalArrangement = Arrangement.spacedBy(8.dp)) {
            PhoneSecondaryButton(stringResource(R.string.me_edit), onEdit, Modifier.weight(1f))
            PhoneSecondaryButton(stringResource(R.string.me_privacy), onPrivacy, Modifier.weight(1f))
            PhoneSecondaryButton(stringResource(R.string.me_accounts), { vm.openAccount(mode) }, Modifier.weight(1f))
        }
    }
}

@Composable
private fun StatButton(count: Long, caption: String, onClick: () -> Unit) {
    Box(Modifier.clip(CircleShape).clickable(role = Role.Button, onClick = onClick).padding(horizontal = 10.dp, vertical = 8.dp)) {
        InlineStat(formatCreatorCount(count), caption)
    }
}

/** What Douyin's own page says of 获赞: the total, which has no list behind it. */
@Composable
private fun LikesSheet(p: MyProfile, onDismiss: () -> Unit) {
    PhoneRootSheet {
        PhoneBottomSheet(onDismiss = onDismiss) {
            val sheet = this
            Column(
                Modifier.fillMaxWidth().padding(start = 24.dp, end = 24.dp, top = 8.dp, bottom = 24.dp),
                horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(14.dp),
            ) {
                PhoneIcon(PhoneIcons.HeartFilled, null, Modifier.size(44.dp), tint = LocalAccent.current)
                PhoneText(stringResource(R.string.me_likes_total, p.name, formatCreatorCount(p.likes)), style = PhoneTypography.sheetTitle, textAlign = TextAlign.Center)
                PhonePrimaryButton(stringResource(R.string.me_got_it), { sheet.dismiss() }, Modifier.fillMaxWidth())
            }
        }
    }
}

@Composable
private fun EditProfileSheet(vm: AppViewModel, mode: Mode, p: MyProfile, onDismiss: () -> Unit) {
    val me = vm.myPage
    val tokens = MyDouyinColors.current
    val context = LocalContext.current
    val scope = rememberCoroutineScope()
    var name by rememberSaveable { mutableStateOf(p.name) }
    var bio by rememberSaveable { mutableStateOf(p.signature) }
    var avatar by remember { mutableStateOf<ByteArray?>(null) }
    val notPicture = stringResource(R.string.me_not_picture)
    val saved = stringResource(R.string.me_saved)
    val pick = rememberLauncherForActivityResult(ActivityResultContracts.PickVisualMedia()) { uri ->
        if (uri != null) scope.launch { avatarJpeg(context, uri)?.let { avatar = it } ?: vm.showToast(notPicture) }
    }
    PhoneRootSheet {
        PhoneBottomSheet(onDismiss = onDismiss) {
            val sheet = this
            Column(
                Modifier.fillMaxWidth().imePadding().verticalScroll(rememberScrollState()).padding(start = 20.dp, end = 20.dp, top = 4.dp, bottom = 20.dp),
                verticalArrangement = Arrangement.spacedBy(12.dp),
            ) {
                PhoneText(stringResource(R.string.me_edit), style = PhoneTypography.sheetTitle)
                Column(
                    Modifier.align(Alignment.CenterHorizontally).clickable(role = Role.Button) {
                        pick.launch(PickVisualMediaRequest(ActivityResultContracts.PickVisualMedia.ImageOnly))
                    },
                    horizontalAlignment = Alignment.CenterHorizontally, verticalArrangement = Arrangement.spacedBy(8.dp),
                ) {
                    val picked = remember(avatar) { avatar?.let { BitmapFactory.decodeByteArray(it, 0, it.size).asImageBitmap() } }
                    if (picked != null) Image(picked, null, Modifier.size(84.dp).clip(CircleShape)) else AvatarBadgeView(name = p.name, url = p.avatar, size = 84.dp)
                    PhoneText(stringResource(R.string.me_change_avatar), style = PhoneTypography.caption, color = tokens.textSecondary)
                }
                EditField(stringResource(R.string.me_name), name, p.maxName) { name = it }
                EditField(stringResource(R.string.me_bio), bio, p.maxSignature, singleLine = false) { bio = it }
                PhoneText(stringResource(R.string.me_edit_hint), style = PhoneTypography.meta, color = tokens.textTertiary)
                val text = ProfileEdit(name.trim().takeIf { it != p.name }, bio.trim().takeIf { it != p.signature }).takeIf { it != ProfileEdit() }
                val ready = !me.saving && name.isNotBlank() && (text != null || avatar != null)
                PhonePrimaryButton(
                    stringResource(if (me.saving) R.string.me_saving else R.string.me_save),
                    { if (ready) me.save(mode, text, avatar, saved) { sheet.dismiss() } },
                    Modifier.fillMaxWidth().alpha(if (ready) 1f else 0.5f),
                )
            }
        }
    }
}

@Composable
private fun EditField(label: String, value: String, max: Int, singleLine: Boolean = true, onChange: (String) -> Unit) {
    val tokens = MyDouyinColors.current
    Column(verticalArrangement = Arrangement.spacedBy(6.dp)) {
        Row(verticalAlignment = Alignment.CenterVertically) {
            PhoneText(label, style = PhoneTypography.caption, color = tokens.textSecondary)
            Spacer(Modifier.weight(1f))
            PhoneText("${value.length}/$max", style = PhoneTypography.meta, color = tokens.textTertiary)
        }
        SettingsTextField(value, { onChange(it.take(max)) }, label, onDone = {}, Modifier.fillMaxWidth(), singleLine = singleLine)
    }
}

/** The settings the platform lets this account change here; the rest are only in its own app, and are not shown. */
@Composable
private fun PhonePrivacyPage(vm: AppViewModel, mode: Mode, onBack: () -> Unit) {
    BackHandler(onBack = onBack)
    val me = vm.myPage
    val load = me.privacy[mode]
    var picker by remember { mutableStateOf<SettingsPicker?>(null) }
    LaunchedEffect(mode) { me.loadPrivacy(mode) }
    SubpageScaffold(stringResource(R.string.me_privacy_title, mode.fallbackLabel), onBack) {
        when (load) {
            is Load.Failed -> item { ErrorPane(vm, load.error, autoFocus = false, mode = mode) { me.loadPrivacy(mode) } }
            is Load.Ready -> item {
                Column {
                    val rows = load.value.mapNotNull { s -> PrivacyText.of(s.key)?.let { it to s } }
                    if (rows.isEmpty()) StatusMessage(stringResource(R.string.me_privacy_none)) else PhoneSectionGroup {
                        rows.forEachIndexed { i, (text, setting) ->
                            if (i > 0) PhoneHairlineDivider()
                            val title = stringResource(text.title)
                            val hint = stringResource(text.hint)
                            val options = setting.options.mapNotNull { v -> text.values[v]?.let { PickerOption(v.toString(), stringResource(it)) } }
                            SettingsValueRow(null, title, stringResource(text.values[setting.value] ?: R.string.me_value_other), hint) {
                                picker = SettingsPicker(title, hint, options, setting.value.toString()) { me.setPrivacy(mode, setting.key, it.toInt()) }
                            }
                        }
                    }
                    SectionFooter(stringResource(if (mode == Mode.DOUYIN) R.string.me_privacy_douyin_note else R.string.me_privacy_tiktok_note))
                }
            }
            else -> item { StatusMessage(stringResource(R.string.me_loading)) }
        }
    }
    picker?.let { PhoneOptionPickerSheet(it) { picker = null } }
}
