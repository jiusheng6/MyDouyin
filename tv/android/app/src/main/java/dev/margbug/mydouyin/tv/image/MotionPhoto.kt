package dev.margbug.mydouyin.tv.image

import android.content.Context
import android.media.MediaMetadataRetriever
import android.net.Uri
import androidx.annotation.OptIn
import androidx.core.content.ContextCompat
import androidx.media3.common.MediaItem
import androidx.media3.common.MimeTypes
import androidx.media3.common.util.UnstableApi
import androidx.media3.transformer.Composition
import androidx.media3.transformer.EditedMediaItem
import androidx.media3.transformer.EditedMediaItemSequence
import androidx.media3.transformer.ExportException
import androidx.media3.transformer.ExportResult
import androidx.media3.transformer.Transformer
import java.io.File
import kotlin.coroutines.resume
import kotlin.coroutines.resumeWithException
import kotlinx.coroutines.Dispatchers
import kotlinx.coroutines.suspendCancellableCoroutine
import kotlinx.coroutines.withContext
import okio.ByteString.Companion.decodeHex

/**
 * The picture half of an Android Motion Photo (https://developer.android.com/media/platform/motion-photo-format): [jpeg]
 * told, in the marks each maker's album looks for, that a clip of [clipBytes] follows it to the end of the file.
 */
internal fun motionPhotoHead(jpeg: ByteArray, clipBytes: Long): ByteArray {
    val xmp = """
        <x:xmpmeta xmlns:x="adobe:ns:meta/"><rdf:RDF xmlns:rdf="http://www.w3.org/1999/02/22-rdf-syntax-ns#"><rdf:Description rdf:about=""
        xmlns:GCamera="http://ns.google.com/photos/1.0/camera/" xmlns:OpCamera="http://ns.oplus.com/photos/1.0/camera/"
        xmlns:VCamera="http://ns.vivo.com/photos/1.0/camera/"
        xmlns:Container="http://ns.google.com/photos/1.0/container/" xmlns:Item="http://ns.google.com/photos/1.0/container/item/"
        GCamera:MotionPhoto="1" GCamera:MotionPhotoVersion="1" GCamera:MotionPhotoPresentationTimestampUs="0"
        GCamera:MicroVideo="1" GCamera:MicroVideoVersion="1" GCamera:MicroVideoOffset="$clipBytes" GCamera:MicroVideoPresentationTimestampUs="0"
        OpCamera:MotionPhotoOwner="oplus" OpCamera:OLivePhotoVersion="2" OpCamera:VideoLength="$clipBytes" OpCamera:MotionPhotoPrimaryPresentationTimestampUs="0"
        VCamera:VMotionPhotoVersion="1" VCamera:VMotionPhotoSource="1">
        <Container:Directory><rdf:Seq>
        <rdf:li rdf:parseType="Resource"><Container:Item Item:Mime="image/jpeg" Item:Semantic="Primary" Item:Length="0" Item:Padding="0"/></rdf:li>
        <rdf:li rdf:parseType="Resource"><Container:Item Item:Mime="video/mp4" Item:Semantic="MotionPhoto" Item:Length="$clipBytes"/></rdf:li>
        </rdf:Seq></Container:Directory></rdf:Description></rdf:RDF></x:xmpmeta>
    """.trimIndent()
    return jpeg.copyOf(2) + app1(MAKER_EXIF) + app1("http://ns.adobe.com/xap/1.0/\u0000$xmp".toByteArray()) + jpeg.copyOfRange(2, jpeg.size)
}

/** Exif whose sub-IFD holds 0x8897 = 1, without which 小米's album never reads the XMP, and UserComment "oplus_8388608", which OPPO's asks for. */
private val MAKER_EXIF = (
    "457869660000" + "4d4d002a00000008" + // "Exif", big-endian TIFF
        "0001" + "87690004000000010000001a" + "00000000" +
        "0002" + "889700010000000101000000" + "928600070000001500000038" + "00000000" +
        "4153434949000000" + "6f706c75735f38333838363038"
    ).decodeHex().toByteArray()

private fun app1(body: ByteArray): ByteArray {
    val size = body.size + 2
    return byteArrayOf(0xFF.toByte(), 0xE1.toByte(), (size shr 8).toByte(), size.toByte()) + body
}

/** Writes [clip]'s picture to [out] with [music] under it: the clip's own track is silent, the post's music is what it sounds like. */
@OptIn(UnstableApi::class)
internal suspend fun putMusicUnder(context: Context, clip: File, music: File, out: File) {
    val lengthMs = MediaMetadataRetriever().run {
        setDataSource(clip.path)
        checkNotNull(extractMetadata(MediaMetadataRetriever.METADATA_KEY_DURATION)).toLong().also { release() }
    }
    val picture = EditedMediaItem.Builder(MediaItem.fromUri(Uri.fromFile(clip))).setRemoveAudio(true).build()
    val sound = MediaItem.Builder().setUri(Uri.fromFile(music))
        .setClippingConfiguration(MediaItem.ClippingConfiguration.Builder().setEndPositionMs(lengthMs).build()).build()
    val both = Composition.Builder(
        EditedMediaItemSequence.Builder(picture).build(),
        EditedMediaItemSequence.Builder(EditedMediaItem.Builder(sound).setRemoveVideo(true).build()).build(),
    ).setTransmuxVideo(true).build()
    withContext(Dispatchers.Main) {
        suspendCancellableCoroutine { cont ->
            val transformer = Transformer.Builder(context).setAudioMimeType(MimeTypes.AUDIO_AAC).addListener(object : Transformer.Listener {
                override fun onCompleted(composition: Composition, result: ExportResult) = cont.resume(Unit)
                override fun onError(composition: Composition, result: ExportResult, e: ExportException) = cont.resumeWithException(e)
            }).build()
            transformer.start(both, out.path)
            cont.invokeOnCancellation { ContextCompat.getMainExecutor(context).execute(transformer::cancel) }
        }
    }
}
