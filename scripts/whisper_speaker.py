"""Stateless per-window speaker features for the local Korean live decoder.

The caller owns any short-lived playback history. No samples, feature vectors,
speaker labels or matching state are kept here.
"""
import hashlib
from pathlib import Path

import numpy as np
import onnxruntime as ort


# 3D-Speaker CAM++ Chinese-English advanced, Apache-2.0, sherpa-onnx export.
# https://modelscope.cn/models/iic/speech_campplus_sv_zh_en_16k-common_advanced
_MODEL_SHA256 = "53cab20ba8f2eb2f6e2d89ecc18e88ef3222169b61b4419cbc13666744a4574b"
_RATE = 16000
_WINDOW = (np.hanning(400) ** 0.85).astype(np.float32)


def _mel_filters():
    # Triangles in Kaldi's mel scale. Its constant multiplier cancels.
    bins = np.log1p(np.fft.rfftfreq(512, 1 / _RATE) / 700)
    edges = np.linspace(np.log1p(20 / 700), np.log1p(8000 / 700), 82)
    distance = np.abs(bins[:, None] - edges[1:-1]) / (edges[1] - edges[0])
    return np.maximum(1 - distance, 0).astype(np.float32)


_FILTERS = _mel_filters()


def _fbank(audio):
    # 25 ms Povey window, 10 ms hop, no dither. Center each feature over
    # the current slice, as required by the model's global-mean metadata.
    frames = np.lib.stride_tricks.sliding_window_view(audio, 400)[::160]
    frames = frames - frames.mean(axis=1, keepdims=True)
    frames[:, 1:] -= 0.97 * frames[:, :-1]
    frames[:, 0] *= 0.03
    power = np.abs(np.fft.rfft(frames * _WINDOW, n=512)) ** 2
    mel = np.log(np.maximum(power @ _FILTERS, np.finfo(np.float32).eps))
    return (mel - mel.mean(axis=0)).astype(np.float32, copy=False)


class SpeakerEncoder:
    def __init__(self, model_path: Path):
        model = model_path.read_bytes()
        if hashlib.sha256(model).hexdigest() != _MODEL_SHA256:
            raise ValueError("CAM++ model SHA-256 mismatch")
        options = ort.SessionOptions()
        options.intra_op_num_threads = 1
        options.inter_op_num_threads = 1
        self._session = ort.InferenceSession(
            model, sess_options=options, providers=["CPUExecutionProvider"])

    def encode(self, audio: np.ndarray, speech=None) -> tuple[list[float], float]:
        """Return a unit vector and a reliability weight, or ([], 0.0).

        Use only the current 16 kHz mono slice. Optional speech scores are
        its Silero probabilities at 32 ms intervals. A low weight means the
        caller should keep the line and avoid updating its speaker history.
        """
        if (audio.ndim != 1 or audio.dtype != np.float32 or len(audio) < _RATE
                or not np.isfinite(audio).all() or np.std(audio) < 0.001):
            return [], 0.0
        if speech is None:
            from faster_whisper.vad import get_vad_model
            padded = np.pad(audio, (0, -len(audio) % 512))
            speech = get_vad_model()(padded).reshape(-1)
        speech = np.asarray(speech)
        if (speech.shape != ((len(audio) + 511) // 512,) or not np.isfinite(speech).all()
                or not np.all((0 <= speech) & (speech <= 1))):
            return [], 0.0
        voiced = speech >= 0.5
        voiced_seconds = float(np.count_nonzero(voiced)) * 0.032
        if voiced_seconds < 0.5:
            return [], 0.0

        # Two non-overlapping views let us downweight a change of speaker or
        # a voice confined to one end. A single short view is only a hint.
        half = len(audio) // 2
        slices = (audio[:half], audio[-half:]) if half >= 12000 else (audio,)
        features = np.stack([_fbank(part) for part in slices])
        vectors = self._session.run(["embedding"], {"x": features})[0]
        if vectors.shape != (len(slices), 192) or not np.isfinite(vectors).all():
            return [], 0.0
        norms = np.linalg.norm(vectors, axis=1, keepdims=True)
        if np.any(norms < 1e-6) or not np.isfinite(norms).all():
            return [], 0.0
        vectors = vectors / norms
        quality = min(1.0, voiced_seconds / 1.25)
        if len(slices) == 2:
            agreement = float(vectors[0] @ vectors[1])
            coverage = min(float(part.mean()) for part in np.array_split(voiced, 2))
            quality = min(quality, (agreement - 0.1) / 0.3, coverage / 0.3)
            if quality <= 0:
                return [], 0.0
        else:
            quality = min(quality, 0.5)
        vector = vectors.sum(axis=0)
        return (vector / np.linalg.norm(vector)).tolist(), quality
