/*
 * JNI side of FfmpegAudioRenderer: decodes one compressed audio packet to
 * interleaved 16-bit stereo with FFmpeg's libavcodec (LGPL 2.1 or later).
 * scripts/build-android-tv-audio.sh builds it as libmydouyin_audio.so.
 */
#include <jni.h>
#include <math.h>
#include <stdlib.h>
#include <string.h>

#include <libavcodec/avcodec.h>
#include <libavutil/channel_layout.h>
#include <libavutil/mem.h>

#define JNI(ret, name) JNIEXPORT ret JNICALL Java_dev_margbug_mydouyin_tv_player_FfmpegAudio_##name

typedef struct {
	AVCodecContext *codec;
	AVPacket *packet;
	AVFrame *frame;
	int16_t *pcm;
	size_t frames, capacity; /* stereo frames */
} Decoder;

static void destroy(Decoder *d) {
	if (!d) return;
	avcodec_free_context(&d->codec);
	av_packet_free(&d->packet);
	av_frame_free(&d->frame);
	free(d->pcm);
	free(d);
}

JNI(jlong, open)(JNIEnv *env, jclass cls, jstring name, jint rate, jint channels, jbyteArray extra) {
	const char *n = (*env)->GetStringUTFChars(env, name, NULL);
	if (!n) return 0;
	const AVCodec *codec = avcodec_find_decoder_by_name(n);
	(*env)->ReleaseStringUTFChars(env, name, n);
	Decoder *d = calloc(1, sizeof *d);
	if (!codec || !d) goto fail;
	d->codec = avcodec_alloc_context3(codec);
	d->packet = av_packet_alloc();
	d->frame = av_frame_alloc();
	if (!d->codec || !d->packet || !d->frame) goto fail;
	d->codec->sample_rate = rate;
	av_channel_layout_default(&d->codec->ch_layout, channels);
	jsize size = extra ? (*env)->GetArrayLength(env, extra) : 0;
	if (size > 0) {
		d->codec->extradata = av_mallocz(size + AV_INPUT_BUFFER_PADDING_SIZE);
		if (!d->codec->extradata) goto fail;
		d->codec->extradata_size = size;
		(*env)->GetByteArrayRegion(env, extra, 0, size, (jbyte *)d->codec->extradata);
	}
	if (avcodec_open2(d->codec, codec, NULL) < 0) goto fail;
	return (jlong)(intptr_t)d;
fail:
	destroy(d);
	return 0;
}

static float sample(const AVFrame *f, int ch, int i) {
	int planar = av_sample_fmt_is_planar(f->format);
	const uint8_t *p = f->extended_data[planar ? ch : 0];
	int at = planar ? i : i * f->ch_layout.nb_channels + ch;
	switch (av_get_packed_sample_fmt(f->format)) {
	case AV_SAMPLE_FMT_S16: return ((const int16_t *)p)[at] / 32768.0f;
	case AV_SAMPLE_FMT_S32: return ((const int32_t *)p)[at] / 2147483648.0f;
	case AV_SAMPLE_FMT_FLT: return ((const float *)p)[at];
	default: return 0;
	}
}

/* The usual fold-down (ITU-R BS.775): the centre and the surrounds at -3 dB,
 * no LFE, scaled so that no input can clip. */
static void fold(const AVChannelLayout *layout, float gain[][2]) {
	float sum[2] = {0, 0};
	for (int ch = 0; ch < layout->nb_channels; ch++) {
		float l = 0, r = 0;
		switch (av_channel_layout_channel_from_index(layout, ch)) {
		case AV_CHAN_FRONT_LEFT: l = 1; break;
		case AV_CHAN_FRONT_RIGHT: r = 1; break;
		case AV_CHAN_LOW_FREQUENCY:
		case AV_CHAN_LOW_FREQUENCY_2: break;
		case AV_CHAN_SIDE_LEFT:
		case AV_CHAN_BACK_LEFT:
		case AV_CHAN_FRONT_LEFT_OF_CENTER:
		case AV_CHAN_WIDE_LEFT:
		case AV_CHAN_TOP_FRONT_LEFT:
		case AV_CHAN_TOP_BACK_LEFT: l = (float)M_SQRT1_2; break;
		case AV_CHAN_SIDE_RIGHT:
		case AV_CHAN_BACK_RIGHT:
		case AV_CHAN_FRONT_RIGHT_OF_CENTER:
		case AV_CHAN_WIDE_RIGHT:
		case AV_CHAN_TOP_FRONT_RIGHT:
		case AV_CHAN_TOP_BACK_RIGHT: r = (float)M_SQRT1_2; break;
		default: l = r = (float)M_SQRT1_2; /* centre, back centre, mono */
		}
		gain[ch][0] = l, gain[ch][1] = r;
		sum[0] += l, sum[1] += r;
	}
	float most = fmaxf(sum[0], sum[1]);
	if (layout->nb_channels == 1) most = (float)M_SQRT1_2; /* mono at full level on both sides */
	for (int ch = 0; most > 0 && ch < layout->nb_channels; ch++) gain[ch][0] /= most, gain[ch][1] /= most;
}

static int append(Decoder *d) {
	const AVFrame *f = d->frame;
	float gain[64][2];
	int channels = f->ch_layout.nb_channels;
	if (channels < 1 || channels > 64) return -1;
	if (d->frames + f->nb_samples > d->capacity) {
		size_t want = (d->frames + f->nb_samples) * 2;
		int16_t *grown = realloc(d->pcm, want * 2 * sizeof *grown);
		if (!grown) return -1;
		d->pcm = grown, d->capacity = want;
	}
	fold(&f->ch_layout, gain);
	int16_t *out = d->pcm + d->frames * 2;
	for (int i = 0; i < f->nb_samples; i++) {
		float side[2] = {0, 0};
		for (int ch = 0; ch < channels; ch++) {
			float s = sample(f, ch, i);
			side[0] += s * gain[ch][0], side[1] += s * gain[ch][1];
		}
		for (int k = 0; k < 2; k++) *out++ = (int16_t)lrintf(fmaxf(-32768, fminf(32767, side[k] * 32768)));
	}
	d->frames += f->nb_samples;
	return 0;
}

/* Decodes size bytes of the direct buffer in and returns the stereo frames it
 * made, which take() hands over; 0 for a damaged packet. */
JNI(jint, decode)(JNIEnv *env, jclass cls, jlong handle, jobject in, jint size) {
	Decoder *d = (Decoder *)(intptr_t)handle;
	const void *data = (*env)->GetDirectBufferAddress(env, in);
	d->frames = 0;
	/* A copy, for the zeroed padding libavcodec reads past the end. */
	if (!data || av_new_packet(d->packet, size) < 0) return 0;
	memcpy(d->packet->data, data, size);
	int err = avcodec_send_packet(d->codec, d->packet);
	av_packet_unref(d->packet);
	while (err >= 0 && (err = avcodec_receive_frame(d->codec, d->frame)) >= 0) {
		if (append(d) < 0) break;
	}
	return (jint)d->frames;
}

JNI(void, take)(JNIEnv *env, jclass cls, jlong handle, jobject out) {
	Decoder *d = (Decoder *)(intptr_t)handle;
	void *to = (*env)->GetDirectBufferAddress(env, out);
	if (to) memcpy(to, d->pcm, d->frames * 2 * sizeof *d->pcm);
}

JNI(jint, sampleRate)(JNIEnv *env, jclass cls, jlong handle) {
	return ((Decoder *)(intptr_t)handle)->codec->sample_rate;
}

JNI(void, reset)(JNIEnv *env, jclass cls, jlong handle) {
	avcodec_flush_buffers(((Decoder *)(intptr_t)handle)->codec);
}

JNI(void, close)(JNIEnv *env, jclass cls, jlong handle) {
	destroy((Decoder *)(intptr_t)handle);
}
