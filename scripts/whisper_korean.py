"""Stateless Korean live decoding for the optional Whisper Live extension.

Only the current request owns its short lookback. Never use a previous room's
samples, prompt or decoder state, even if two players share a CUDA worker.
"""
import importlib.util
from pathlib import Path
import time

import numpy as np
from faster_whisper.vad import get_vad_model


RATE = 16000


def _energy(audio):
    return float(np.sqrt(np.mean(audio * audio))) if len(audio) else 0.0


def _speech(audio):
    # Silero expects complete 32 ms frames. Do not let a model edit its input.
    padded = np.pad(audio, (0, -len(audio) % 512))
    return get_vad_model()(padded).reshape(-1)


def _decode(model, audio, left, beam):
    segments, _ = model.transcribe(
        audio, language="ko", task="transcribe", beam_size=beam, best_of=1,
        temperature=0.0, condition_on_previous_text=False, vad_filter=False,
        word_timestamps=left > 0, max_new_tokens=64,
    )
    cut = left / RATE
    result = []
    for s in segments:
        if s.no_speech_prob >= 0.8:
            continue
        text = s.text.strip()
        start, end = s.start, s.end
        if left:
            # The overlap is acoustic context only. A word crossing the join
            # belongs to the side containing its midpoint, never to both.
            words = [w for w in (s.words or ()) if w.start + w.end > 2 * cut]
            if not words:
                continue
            text = "".join(w.word for w in words).strip()
            start, end = words[0].start, words[-1].end
        start = round(max(0, start - cut), 3)
        end = round(min(len(audio) / RATE, end) - cut, 3)
        if not text or end <= start:
            continue
        result.append(dict(id=len(result), start=start, end=end, text=text,
                           avg_logprob=s.avg_logprob, compression_ratio=s.compression_ratio,
                           no_speech_prob=s.no_speech_prob))
    return result


def _quality(segments):
    if not segments:
        return -float("inf")
    return min(s["avg_logprob"] - 0.6 * s["no_speech_prob"]
               - max(0.0, s["compression_ratio"] - 1.8) for s in segments)


class KoreanLive:
    def __init__(self, model, root):
        self.model = model
        spec = importlib.util.spec_from_file_location(
            "whisper_gtcrn", Path(__file__).with_name("whisper_gtcrn.py"))
        module = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(module)
        self.separator = module.SpeechSeparator(root / "models/gtcrn_simple.onnx")

    def recognize(self, audio, left):
        started = time.monotonic()
        current = audio[left:]
        seconds = len(current) / RATE
        stats = dict(enhanced=False, overlap=False, retry=False, replaced=False)
        result = dict(task="transcribe", language="ko", duration=seconds,
                      text="", segments=[], mylive=stats)
        if seconds < 0.08 or not np.isfinite(audio).all():
            return result
        speech = _speech(current)
        # A music bed can look more speech-like after isolating its vocals.
        # Evaluate the unmodified mix first, before any automatic gain.
        if np.count_nonzero(speech >= 0.35) < 3:
            return result
        if left and (np.max(speech[:12]) < 0.45 or
                     np.max(_speech(audio[:left])[-10:]) < 0.45):
            audio, left = current, 0
        # Keep a sliver of the preceding syllable in the first pass. A full
        # overlapping decode with word alignment is reserved for uncertain
        # lines, since forced alignment adds considerable GPU latency.
        edge = min(left, RATE // 10)
        primary = audio[left - edge:]
        stats["overlap"] = bool(edge)
        coverage = np.mean(speech > 0.6)
        if coverage < 0.70:
            enhanced = self.separator.enhance(primary)
            stats["enhanced"] = True
            ratio = _energy(enhanced[edge:]) / max(1e-6, _energy(current))
            # Weak residual voice over a much louder mix is often a backing
            # track. Require stronger VAD support before accepting it.
            if ratio < 0.32 and (ratio < 0.18 or coverage < 0.45):
                return result
            primary = 0.85 * enhanced + 0.15 * primary

        segments = _decode(self.model, primary, 0, 1)
        for s in segments:
            s["start"] = round(max(0.0, s["start"] - edge / RATE), 3)
            s["end"] = round(s["end"] - edge / RATE, 3)
        segments = [s for s in segments if s["end"] > s["start"]]
        # A busy GPU must not create a queue of stale live captions. Spend at
        # most one extra decode on ambiguous speech. Compare like-for-like
        # probabilities and require a margin to change an existing line.
        quality = _quality(segments)
        if (quality < -0.84 and np.max(speech) > 0.70
                and time.monotonic() - started < 0.60):
            stats["retry"] = True
            try:
                # With no acoustic context and no enhancement, a second raw
                # pass can repeat the first mistake. Try the isolated voice.
                alternate_audio = audio
                if not left and not stats["enhanced"]:
                    alternate_audio = 0.85 * self.separator.enhance(audio) + 0.15 * audio
                    stats["enhanced"] = True
                alternative = _decode(self.model, alternate_audio, left, 3)
            except Exception:
                # Never discard a usable first pass or trigger a third
                # transcription through the server's compatibility fallback.
                alternative = []
                stats["retry_failed"] = True
            score = _quality(alternative)
            if score > max(quality + 0.08, -0.90):
                segments = alternative
                stats["replaced"] = True

        segments = [s for s in segments if s["compression_ratio"] < 2.4 and s["avg_logprob"] > -1.55]
        result.update(segments=segments, text=" ".join(s["text"] for s in segments))
        return result
