"""Stateless Korean live decoding for the optional Whisper Live extension.

Only the current request owns its short lookback. Never use a previous room's
samples, prompt or decoder state, even if two players share a CUDA worker.
"""
import hashlib
import importlib.util
import logging
from pathlib import Path
import time

import numpy as np
from faster_whisper.vad import get_vad_model


RATE = 16000
# Google YAMNet (Apache-2.0), tf2onnx export by zeropointnine.
# https://huggingface.co/zeropointnine/yamnet-onnx/tree/ac2ca3bd45d12ec1f19f1144205ea529b4e9dedf
_YAMNET_SHA256 = "1510041dce24a2e9e84ec546807ac408ae496da6d1ed41bc3ccba649623f8e19"
_YAMNET_TWO_FRAMES = 15600 + 7680  # 975 ms of audio, 480 ms hop


def _load_yamnet(path: Path):
    if not path.is_file():
        return None
    data = path.read_bytes()
    if hashlib.sha256(data).hexdigest() != _YAMNET_SHA256:
        raise ValueError("YAMNet model SHA-256 mismatch")
    import onnxruntime as ort
    options = ort.SessionOptions()
    options.intra_op_num_threads = 1
    options.inter_op_num_threads = 1
    return ort.InferenceSession(data, sess_options=options, providers=["CPUExecutionProvider"])


def _music_only(scores):
    # Indices from Google's 521-class yamnet_class_map.csv. One brief spoken
    # answer can have a very low mean under loud music. Protect its peak,
    # including the final partial frame. Singing scores alone can be weak.
    if (scores.ndim != 2 or scores.shape[1] != 521 or len(scores) < 2
            or not np.isfinite(scores).all()):
        raise ValueError("Unexpected YAMNet scores")
    speech = scores[:, [0, 1, 2, 3, 6, 12]]  # speech, conversation, narration, shout, whisper
    if speech.max() >= 0.025:
        return False
    music = scores[:, 132].mean()
    singing = scores[:, 24:33].max(axis=1)  # singing through humming
    return bool(music >= 0.80 or (music >= 0.60 and np.count_nonzero(singing >= 0.05) >= 2))


def _energy(audio):
    return float(np.sqrt(np.mean(audio * audio))) if len(audio) else 0.0


def _speech(audio):
    # Silero expects complete 32 ms frames. Do not let a model edit its input.
    padded = np.pad(audio, (0, -len(audio) % 512))
    return get_vad_model()(padded).reshape(-1)


def _music_onset(speech, scores, end):
    # Song vocals can trigger weak, intermittent VAD far before the speaker.
    # Require an independent change from a musical intro to speech. YAMNet
    # frames overlap by ~0.5s, so take the fine timing only from Silero.
    if scores is None or len(scores) < 2:
        return None
    voice = scores[:, [0, 1, 2, 3, 6, 12]].max(axis=1)
    if voice[0] > 0.06 or scores[0, 132] < 0.45 or voice.max() < 0.22:
        return None
    frames = speech[:int(end * RATE / 512)]
    if len(frames) < 16:
        return None
    stable = np.flatnonzero(np.convolve(frames >= .70, np.ones(8), "valid") >= 6)
    if not len(stable):
        return None
    # Ignore early vocal runs only when the independent classifier found
    # pure backing there. Each score spans 975 ms at a 480 ms hop.
    first_voice = int(np.flatnonzero(voice >= .22)[0])
    border = max(0, int((first_voice * .48 - .16) / .032))
    if first_voice >= 2 and np.max(voice[:first_voice]) < .10:
        stable = stable[stable >= border]
        if not len(stable):
            return None
    start = int(stable[0])
    onset = start + int(np.argmax(frames[start:start+8] >= .70))
    if onset < 12 or frames[start:start+16].max() < .90:
        return None
    # A genuine soft-spoken lead or earlier YAMNet detection wins.
    if start >= 10 and np.any(np.convolve(frames[:start] >= .30, np.ones(10), "valid") >= 8):
        # Rap can look like sustained speech to Silero. Require several
        # consecutive music-only frames and a clean, strong new attack.
        intro = scores[:first_voice, 132]
        if (first_voice < 3 or intro.min() < .8 or voice[:first_voice].max() > .05
                or voice[first_voice:].max() < .35 or frames[:start].max() >= .90
                or np.mean(frames[onset:onset+8] >= .8) < .75):
            return None
    if np.any(voice[np.arange(len(voice))*0.48 + .975 < onset*.032 - .12] > .12):
        return None
    return onset


def _music_to_speech(speech, scores, end):
    # A rapper can hold VAD high through a cut to a spoken reply. Require a
    # sustained change in *both* classes, not just a momentary music dip.
    if scores is None or len(scores) < 6:
        return None
    voice = scores[:, [0, 1, 2, 3, 6, 12]].max(axis=1)
    music = scores[:, 132]
    clear = np.flatnonzero((voice >= .70) & (music < .08))
    if len(clear) < 2 or clear[1] != clear[0] + 1:
        return None
    i = int(clear[0])
    if (i < 4 or voice[:i-1].max() >= .10 or voice[i-1] >= .40
            or music[:i-1].mean() < .50 or music[:i-1].min() < .30):
        return None
    # YAMNet uses overlapping 975 ms frames. The last mixed frame and the
    # first clear frame overlap for ~495 ms. Keep a small consonant lead.
    start = i * .48 + .32
    attack = speech[int(start / .032):int(min(end, start + .64) / .032)]
    if (end - start < .55 or len(attack) < 12 or np.mean(attack >= .70) < .50
            or attack.max() < .90):
        return None
    return round(start, 3)


def _align_first_start(first, speech, scores=None):
    # Whisper can put the first line at zero even after a long musical intro.
    # Stop at the first hint of voice. Never skip a soft opening to find a
    # stronger syllable later, or borrow evidence from the next segment.
    if not np.isfinite(speech).all():
        return
    # Ignore isolated low-level spikes from a music bed. A sustained weak
    # onset still protects the beginning of a soft-spoken phrase.
    if len(speech) < 12:
        return
    transition = _music_to_speech(speech, scores, first["end"])
    if transition is not None and transition > first["start"]:
        first["start"] = transition
        return
    if first["start"] > 0.20:
        return
    onset = _music_onset(speech, scores, first["end"])
    if onset is not None:
        # Keep the early audio in the decoder, moving only the visible cue.
        start = min((onset - 5) * 512 / RATE, first["end"] - .42)
        if start - first["start"] >= .15:
            first["start"] = round(start, 3)
        return
    sustained = np.convolve(speech >= 0.12, np.ones(5, dtype=np.int8), mode="valid")
    voice = np.flatnonzero((speech >= 0.35) |
                           ((speech >= 0.12) & (np.pad(sustained, (0, 4)) >= 4)))
    if not len(voice) or voice[0] < 12:
        return
    onset = int(voice[0])
    frame = 512 / RATE
    # A soft attack after a long quiet interval can stay under .90. Check
    # for sustained speech within this line, keeping the soft opening.
    if onset >= 22 and scores is not None and max(speech[:onset]) < .15:
        window = speech[onset:min(onset + 20, int(first["end"] / frame))]
        if (len(window) >= 15 and np.count_nonzero(window >= .70) >= 9
                and scores[:, 0].max() >= .80 and scores[:, 132].mean() < .10):
            first["start"] = round((onset - 4) * frame, 3)
            return
    attack = speech[onset:min(onset + 8, int(first["end"] / frame))]
    if np.count_nonzero(attack >= 0.70) < 5 or attack.max() < 0.90:
        # A hesitant attack can briefly rise, dip, then become clear. Only
        # extend through a short, weak lead, never past sustained soft speech.
        if np.max(attack, initial=0) >= 0.50 or len(attack) < 8:
            return
        high = np.flatnonzero(speech[onset:onset + 12] >= 0.50)
        if not len(high) or high[0] < 8 or np.count_nonzero(attack >= 0.12) > 4:
            return
        onset += int(high[0])
        attack = speech[onset:min(onset + 8, int(first["end"] / frame))]
        if np.count_nonzero(attack >= 0.70) < 5 or attack.max() < 0.90:
            return
    # Allow 160 ms for quiet consonants and VAD latency. Keep short answers
    # readable even if a confident attack comes near the end of the line.
    start = min((onset - 5) * frame, first["end"] - 0.60)
    if start - first["start"] >= 0.15:
        first["start"] = round(start, 3)


def _word_onset(start, end, word_end, speech):
    # Whisper may stretch the first word all the way back through a quiet
    # lead-in. Restrict the search to that word, with a short allowance for
    # Silero's latency. Never skip a sustained earlier voice or jump to the
    # next speaker just because they are louder.
    if speech is None or word_end - start < .64:
        return start
    frame = 512 / RATE
    base = max(0, int(start / frame))
    vad = speech[base:int(min(end, word_end + .16) / frame)]
    if len(vad) < 16 or not np.isfinite(vad).all():
        return start
    stable = np.flatnonzero(np.convolve(vad >= .66, np.ones(6), "valid") >= 4)
    if not len(stable):
        return start
    i = int(stable[0])
    if (i < 12 or np.max(vad[i:i+8]) < .75 or
            np.count_nonzero(vad[:i] >= .48) > 3 or np.mean(vad[:i] >= .35) > .22):
        return start
    return max(start, min((base + i - 4) * frame, end - .42))


def _word_groups(words):
    # Use the decoder's word boundaries for a complete question and reply
    # in one segment. Never estimate a split by character count.
    left = 0
    for i in range(1, len(words)):
        last, following = words[i-1], words[i]
        if (last.word.rstrip().endswith(("?", "!", ".", "？", "！", "。"))
                and following.start >= last.end + .08
                and last.end - words[left].start >= .42
                and words[-1].end - following.start >= .42):
            yield words[left:i]
            left = i
    yield words[left:]


def _decode(model, audio, left, beam, *, edge=0, speech=None, clear_speech=False):
    segments, _ = model.transcribe(
        audio, language="ko", task="transcribe", beam_size=beam, best_of=1,
        temperature=0.0, condition_on_previous_text=False, vad_filter=False,
        word_timestamps=left > 0 or len(audio) - edge >= RATE * 8 // 5, max_new_tokens=64,
    )
    cut = (left + edge) / RATE
    result = []
    for s in segments:
        # The silence token belongs to the window, not each decoded word.
        # Never discard a high-confidence phrase in a short, clean burst
        # supported independently by both YAMNet and Silero.
        if s.no_speech_prob >= 0.8 and not (
                clear_speech and s.no_speech_prob < .95 and s.avg_logprob > -.45
                and s.compression_ratio < 1.8):
            continue
        words = s.words or ()
        if left:
            # The overlap is acoustic context only. A word crossing the join
            # belongs to the side containing its midpoint, never to both.
            words = [w for w in words if w.start + w.end > 2 * cut]
            if not words:
                continue
        elif words and "".join(w.word for w in words).strip() != s.text.strip():
            # A partial alignment must never delete a word from a full pass.
            words = ()
        for group in _word_groups(words):
            text = ("".join(w.word for w in group) if group else s.text).strip()
            # Keep a first syllable straddling the 100ms acoustic lead.
            # Midpoint cropping only applies to the longer retry history.
            start = max(0, (group[0].start if group else s.start) - cut)
            if not left:
                start = max(start, s.start - cut)
            end = min(len(audio) / RATE, group[-1].end if group else s.end) - cut
            if not text or end <= start:
                continue
            if group:
                start = _word_onset(start, end, group[0].end - cut, speech)
            result.append(dict(id=len(result), start=round(start, 3), end=round(end, 3), text=text,
                               avg_logprob=s.avg_logprob, compression_ratio=s.compression_ratio,
                               no_speech_prob=s.no_speech_prob))
    return result


def _stock_music_caption(seg, stats):
    # Subtitle boilerplate is a common Whisper failure on instrumental
    # passages. Do not suppress ordinary thanks or clear spoken sign-offs.
    if (seg["no_speech_prob"] < .60 or stats.get("yamnet_frames", 0) < 2
            or stats.get("music_score", 0) < .23 or stats.get("speech_score", 1) > .20):
        return False
    return "".join(seg["text"].rstrip(".!~… ").split()) in {
        "다음영상에서만나요", "다음영상에서뵙겠습니다", "시청해주셔서감사합니다",
        "시청해주셔서고맙습니다", "구독과좋아요부탁드립니다",
    }


def _after_speech_music(seg, speech, scores):
    # One voice near the left edge can keep a whole music window open.
    # Only veto an uncertain cue well *after* that voice, when both raw
    # classifiers agree there is no subsequent speech. Include a lead so a
    # brief reply just before a slightly late timestamp is not discarded.
    if (scores is None or seg["start"] < 1.5 or seg["no_speech_prob"] < .60
            or seg["avg_logprob"] > -.60):
        return False
    start = seg["start"] - .32
    tail = speech[int(start / .032):]
    frames = scores[int(start / .48):]
    return bool(len(tail) >= 12 and len(frames) >= 2 and tail.max() < .30
                and frames[:, 132].min() >= .75
                and frames[:, [0, 1, 2, 3, 6, 12]].max() < .025)


def _quality(segments):
    if not segments:
        return -float("inf")
    return min(s["avg_logprob"] - 0.6 * s["no_speech_prob"]
               - max(0.0, s["compression_ratio"] - 1.8) for s in segments)


def _backing_fragment(audio, speech, scores, overlap):
    # Rap can score high on both speech classifiers. Look for a nearly
    # constant-level backing track through the apparent switch to speech.
    # Use only the original mix, never a gain-normalized or isolated stem.
    if scores is None or len(scores) < 5 or np.max(speech) >= .96:
        return False
    # When a phrase straddles a cut, the previous speaker's tail can
    # anchor a new hallucination. Exclude the first 480 ms only if VAD
    # confirms that the voice runs in from the left and never recovers.
    hop = 7680  # one YAMNet hop, 15 Silero frames
    tail = (overlap and len(speech) > 15 and np.max(speech[:12]) >= .6
            and np.max(speech[15:]) < .80)
    if tail:
        audio = audio[hop:]
        music = scores[1:, 132]
        if music.max() < .80 or music.mean() < .35:
            return False
    elif (np.max(scores[:, 24:33]) < .025
          or np.count_nonzero(scores[:, 132] >= .55) < 2):
        return False
    # Require four overlapping 960 ms windows, including a full one ending
    # at the cut. Preserve any substantial change in foreground level.
    window = 2 * hop
    if len(audio) < window + 3 * hop:
        return False
    levels = [_energy(audio[i:i + window]) for i in range(0, len(audio) - window, hop)]
    levels.append(_energy(audio[-window:]))
    return min(levels) > 0 and max(levels) < 1.30 * min(levels)


def _live_vocals(mdx, audio, edge, stats):
    # MDX removes accompaniment but also retains singers. Never use the
    # isolated track as proof that someone spoke, or to override a song gate.
    if (mdx is None or stats.get("speech_score", 0) < .16
            or stats.get("music_score", 0) < .05):
        return None
    try:
        vocals = mdx.separate(audio, stats)
        if vocals is None:
            return None
        if (vocals.shape != audio.shape or vocals.dtype != np.float32
                or not np.isfinite(vocals).all()):
            raise ValueError("invalid vocal estimate")
        ratio = _energy(vocals[edge:]) / max(_energy(audio[edge:]), 1e-6)
        if not .30 <= ratio <= 1.25:
            stats["mdx_rejected"] = True
            return None
        stats["mdx_used"] = True
        return np.clip(vocals, -1, 1)
    except Exception:
        stats["mdx_failed"] = True
        return None


class KoreanLive:
    mdx = None

    def __init__(self, model, root):
        self.model = model
        spec = importlib.util.spec_from_file_location(
            "whisper_gtcrn", Path(__file__).with_name("whisper_gtcrn.py"))
        module = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(module)
        self.separator = module.SpeechSeparator(root / "models/gtcrn_simple.onnx")
        self.speaker = None
        speaker_path = root / "models/speaker.onnx"
        if speaker_path.is_file():
            try:
                spec = importlib.util.spec_from_file_location(
                    "whisper_speaker", Path(__file__).with_name("whisper_speaker.py"))
                module = importlib.util.module_from_spec(spec)
                spec.loader.exec_module(module)
                self.speaker = module.SpeakerEncoder(speaker_path)
            except Exception as exc:
                logging.getLogger("uvicorn.error").warning(
                    "Speaker model unavailable (%s). Keeping all speakers.", type(exc).__name__)
        self.yamnet = None
        try:
            self.yamnet = _load_yamnet(root / "models/yamnet.onnx")
        except Exception as exc:
            logging.getLogger("uvicorn.error").warning(
                "YAMNet unavailable (%s). Continuing Korean live recognition without it.", exc)
        if self.yamnet is not None:
            try:
                spec = importlib.util.spec_from_file_location(
                    "whisper_mdx", Path(__file__).with_name("whisper_mdx.py"))
                module = importlib.util.module_from_spec(spec)
                spec.loader.exec_module(module)
                self.mdx = module.LiveMDX.optional(root)
            except Exception as exc:
                logging.getLogger("uvicorn.error").warning(
                    "Optional live MDX unavailable (%s).", type(exc).__name__)

    def recognize(self, audio, left):
        started = time.monotonic()
        current = audio[left:]
        seconds = len(current) / RATE
        stats = dict(enhanced=False, overlap=False, retry=False, replaced=False,
                     yamnet_frames=0, music_filtered=False)
        if self.mdx is not None:
            stats.update(mdx_ready=self.mdx.ready.is_set(), mdx_failed=self.mdx.failed)
        result = dict(task="transcribe", language="ko", duration=seconds,
                      text="", segments=[], mylive=stats)
        if seconds < 0.08 or not np.isfinite(audio).all():
            return result
        speech = _speech(current)
        # A music bed can look more speech-like after isolating its vocals.
        # Evaluate the unmodified mix first, before any automatic gain.
        weak = np.count_nonzero(speech >= 0.35) < 3
        if weak and (self.yamnet is None or len(current) < _YAMNET_TWO_FRAMES or speech.max() < 0.12):
            return result
        isolated = scores = None
        # Classify only the current raw mix. Lookback speech could otherwise
        # mask a transition to song, and enhancement can remove the backing.
        if self.yamnet is not None and (len(current) >= _YAMNET_TWO_FRAMES or
                                       (self.mdx is not None and len(current) >= 15600)):
            try:
                scores = self.yamnet.run(["output_0"], {"waveform": current})[0]
                if len(current) >= _YAMNET_TWO_FRAMES:
                    stats["music_filtered"] = _music_only(scores)
                # For <1.455 s, YAMNet may zero-pad a partial second frame.
                # It can inform separation, never the full-window song veto.
                elif scores.shape not in ((1, 521), (2, 521)) or not np.isfinite(scores).all():
                    raise ValueError("Unexpected YAMNet frame")
                stats["yamnet_frames"] = len(scores)
                stats["music_score"] = float(scores[:, 132].mean())
                stats["speech_score"] = float(scores[:, [0, 1, 2, 3, 6, 12]].max())
                stats["singing_score"] = float(scores[:, 24:33].max(axis=1).mean())
                stats["synthetic_score"] = float(scores[:, 5].mean())
            except Exception:
                # An optional classifier failure must never lose a line or
                # make the server fall back to the non-live decoder.
                scores = None
                stats["yamnet_failed"] = True
            # A short interruption can get buried in a song. Only reconsider
            # a block when raw VAD and the classifier disagree. Never use
            # isolated vocals alone as evidence of foreground speech.
            if stats["music_filtered"]:
                brief = (0.12 <= np.mean(speech >= 0.60) <= 0.45
                         and np.max(speech) >= 0.96 and stats["singing_score"] < 0.05)
                if not brief:
                    return result
                isolated = self.separator.enhance(current)
                if _energy(isolated) < 0.50 * _energy(current):
                    return result
                stats["music_filtered"] = False
        if weak and left and stats.get("music_score", 1) < .15:
            # A fresh VAD state can miss a syllable already underway at
            # the cut. Run Silero on the supplied overlap and inspect only
            # complete current frames, aligned at the sample boundary.
            keep = min(left, RATE * 3 // 2) // 512 * 512
            if keep >= 512 * 12:
                joined = _speech(audio[left - keep:])
                here = keep // 512
                if (np.mean(joined[here-8:here] > .6) >= .75
                        and np.mean(joined[here:here+12] > .6) >= .75
                        and np.max(joined[here:]) > .90):
                    speech, weak = joined[here:], False
                    stats["continued"] = True
        if weak:
            if (stats.get("speech_score", 0) < 0.22 or stats.get("music_score", 0) < 0.25):
                return result
            isolated = self.separator.enhance(current)
            speech = _speech(isolated)
            if np.max(speech) < 0.90 or np.count_nonzero(speech >= 0.6) < 5:
                return result
        if isolated is not None:
            audio, left = current, 0
        if left:
            tail = _speech(audio[:left])
            if np.max(speech[:12]) < 0.45 or np.max(tail[-10:]) < 0.45:
                audio, left = current, 0
        # Align across a moving 1.5 s boundary only during uninterrupted
        # speech. Keep short replies cheap and exclude pauses and song beds.
        rolling = (left >= RATE and seconds >= 1.3
                   and np.mean(tail[-12:] > 0.60) >= 0.75
                   and np.mean(speech[:12] > 0.60) >= 0.75
                   and stats.get("music_score", 0) < 0.50)
        edge = min(left, RATE // 10)
        stats["rolling"] = False
        primary = audio[left - edge:]
        stats["overlap"] = bool(edge)
        coverage = np.mean(speech > 0.6)
        vocals = _live_vocals(self.mdx, primary, edge, stats) if not weak else None
        clear = (isolated is None and stats.get("speech_score", 0) >= .80
                 and stats.get("music_score", 1) < .05)
        # Singing can saturate Silero, so high VAD coverage alone does not
        # exclude loud music. Only blend the separated stem when the speech
        # detector independently confirms a talker and energy is retained.
        if vocals is not None:
            # Preserve weak consonants the separator may assign to the backing.
            primary = .70 * vocals + .30 * primary
            stats["enhanced"] = True
        elif (coverage >= .70 and isolated is None and stats.get("music_score", 0) >= .42
                and stats.get("speech_score", 0) >= .16):
            clean = self.separator.enhance(primary)
            ratio = _energy(clean[edge:]) / max(1e-6, _energy(current))
            if .35 <= ratio <= 1.25:
                primary = .65 * clean + .35 * primary
                stats["enhanced"] = True
        elif not clear and (coverage < 0.70 or isolated is not None):
            enhanced = isolated if isolated is not None else self.separator.enhance(primary)
            stats["enhanced"] = True
            ratio = _energy(enhanced[edge:]) / max(1e-6, _energy(current))
            # Weak residual voice over a much louder mix is often a backing
            # track. Require stronger VAD support before accepting it.
            if ratio < 0.32 and (ratio < 0.18 or coverage < 0.45):
                if (ratio < 0.18 or stats.get("music_score", 0) < 0.25 or stats.get("speech_score", 0) < 0.10
                        or np.max(_speech(enhanced[edge:])) < 0.90):
                    return result
            if (stats.get("music_score", 0) > 0.70 and stats.get("speech_score", 1) < 0.04
                    and np.max(speech) < 0.90):
                stats["music_filtered"] = True
                return result
            primary = 0.85 * enhanced + 0.15 * primary

        # Decode the current words first. A long aligned window can lose the
        # first word after the boundary, especially in multi-speaker rooms.
        # Greedy search sometimes invents a fluent ending for an unfinished
        # phrase. Spend a small beam only on clean, sustained cut-ins without
        # history. Keep music, short replies and continuations on the fast path.
        clear_speech = clear and coverage >= .70 and np.max(speech) > .90
        cut_in = (clear_speech and coverage >= .80 and not left and len(current) >= _YAMNET_TWO_FRAMES
                  and np.mean(speech[-7:]) >= .70)
        segments = _decode(self.model, primary, 0, 3 if cut_in else 1,
                           edge=edge, speech=speech, clear_speech=clear_speech)
        # A busy GPU must not create a queue of stale live captions. Spend at
        # most one extra decode on ambiguous speech. Compare like-for-like
        # probabilities and require a margin to change an existing line.
        quality = _quality(segments)
        # Leave time for the second pass. A usable primary costs less to
        # keep than to displace with a stale retry on a saturated decoder.
        budget = .38 if quality > -1.1 else .60
        if (quality < (-0.62 if rolling or vocals is not None else -0.84) and np.max(speech) > 0.70
                and time.monotonic() - started < budget):
            stats["retry"] = True
            try:
                # With no acoustic context and no enhancement, a second raw
                # pass can repeat the first mistake. Try the isolated voice.
                alternate_audio = audio
                if left:
                    stats["rolling"] = bool(rolling)
                    # An interrupted turn only needs the final consonants.
                    # Never re-decode three seconds from the previous speaker.
                    keep = min(left, RATE * 3 // 2 if rolling else RATE)
                    alternate_audio, left = audio[left - keep:], keep
                elif not left and not stats["enhanced"]:
                    alternate_audio = 0.85 * self.separator.enhance(audio) + 0.15 * audio
                    stats["enhanced"] = True
                alternative = _decode(self.model, alternate_audio, left, 3, speech=speech)
            except Exception:
                # Never discard a usable first pass or trigger a third
                # transcription through the server's compatibility fallback.
                alternative = []
                stats["retry_failed"] = True
            score = _quality(alternative)
            # Do not replace a confident opening with a clipped suffix.
            clipped = (rolling and segments and alternative
                       and alternative[0]["start"] > segments[0]["start"] + 0.30
                       and quality > -0.9)
            if not clipped and score > max(quality + 0.08, -0.90):
                segments = alternative
                stats["replaced"] = True

        segments = [s for s in segments if s["compression_ratio"] < 2.4 and s["avg_logprob"] > -1.55]
        if len(segments) == 1 and (_stock_music_caption(segments[0], stats)
                                   or _after_speech_music(segments[0], speech, scores)):
            stats["music_filtered"] = True
            return result
        # Suppress an uncertain fragment only if the raw audio agrees. A
        # second decode can confidently transcribe actual lyrics, so also
        # check for consistent no-speech evidence across *all* segments.
        if (segments and not weak
                and (all(s["no_speech_prob"] >= .60 for s in segments)
                     or (len(segments) == 1 and not stats["replaced"] and _quality(segments) < -1.0))
                and _backing_fragment(current, speech, scores, bool(edge))):
            stats.update(music_filtered=True, backing_fragment=True)
            return result
        if segments and not weak:
            _align_first_start(segments[0], speech, scores)
        # The caller holds the running reference per player. Do not keep any
        # speaker or room state in this shared inference process.
        if segments and self.speaker is not None:
            try:
                vector, confidence = self.speaker.encode(primary[edge:], speech)
                if vector and confidence >= 0.65:
                    stats.update(speaker=vector, speaker_quality=confidence)
            except Exception:
                stats["speaker_failed"] = True
        result.update(segments=segments, text=" ".join(s["text"] for s in segments))
        return result
