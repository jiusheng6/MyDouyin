"""Local GTCRN speech enhancement for mono 16 kHz Whisper input."""

import hashlib
from pathlib import Path

import numpy as np
import onnxruntime as ort


# Xiaobin-Rong/gtcrn, stream/onnx_models/gtcrn_simple.onnx
_MODEL_SHA256 = "b4718df6228e7bdf1a8a435cf98f838636eb2fd331acabf86ba87c5192ebcb87"
_HOP = 256
_FFT = 2 * _HOP
_WINDOW = np.sqrt(np.hanning(_FFT + 1)[:-1]).astype(np.float32)


class SpeechSeparator:
    """Share the CPU model, never the recurrent state of a room or request."""

    def __init__(self, model_path: Path):
        model = model_path.read_bytes()
        if hashlib.sha256(model).hexdigest() != _MODEL_SHA256:
            raise ValueError("GTCRN model SHA-256 mismatch")
        options = ort.SessionOptions()
        options.intra_op_num_threads = 1
        options.inter_op_num_threads = 1
        self._session = ort.InferenceSession(
            model, sess_options=options, providers=["CPUExecutionProvider"]
        )

    def enhance(self, audio: np.ndarray) -> np.ndarray:
        """Return a sample-aligned float32 waveform for one independent slice."""
        if audio.ndim != 1 or audio.dtype != np.float32 or not np.isfinite(audio).all():
            raise ValueError("Expected a finite mono float32 waveform")
        if not audio.size:
            return audio.copy()

        # Center each 32 ms frame on its hop. Include the final partial hop so
        # both edges have full overlap, including very short interjections.
        padded = np.pad(audio, (_HOP, _HOP + (-audio.size) % _HOP))
        frames = np.lib.stride_tricks.sliding_window_view(padded, _FFT)[::_HOP]
        spectra = np.fft.rfft(frames * _WINDOW)
        mix = np.stack((spectra.real, spectra.imag), axis=-1).astype(np.float32, copy=False)
        clean = np.empty_like(mix)
        conv = np.zeros((2, 1, 16, 16, 33), dtype=np.float32)
        tra = np.zeros((2, 3, 1, 1, 16), dtype=np.float32)
        inter = np.zeros((2, 1, 33, 16), dtype=np.float32)
        for i, frame in enumerate(mix):
            out, conv, tra, inter = self._session.run(None, {
                "mix": frame[None, :, None, :],
                "conv_cache": conv,
                "tra_cache": tra,
                "inter_cache": inter,
            })
            clean[i] = out[0, :, 0, :]

        # At 50% overlap the squared square-root Hann windows sum to one.
        # Only add the overlapping halves, dropping the centering pads.
        decoded = np.fft.irfft(clean[..., 0] + 1j * clean[..., 1]) * _WINDOW
        joined = decoded[:-1, _HOP:] + decoded[1:, :_HOP]
        result = joined.ravel()[:audio.size].astype(np.float32, copy=False)
        if not np.isfinite(result).all():
            raise FloatingPointError("Non-finite GTCRN output")
        return result
