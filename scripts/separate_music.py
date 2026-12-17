"""Split a short local mix into instrumental.wav and vocals.wav for review.

Input is a 16 kHz mono 16-bit PCM WAV up to 120 seconds, such as mix.wav
from separate_live_audio.py. UVR estimates the instrumental track. Vocals
can include both speech and singing. Some leakage between tracks is normal.
Both files keep the original sample count and sum to the original PCM.

Supply UVR-MDX-NET-Inst_HQ_3.onnx from the UVR public release locally.
This script does not download files or use a GPU.
https://github.com/TRvlvr/model_repo/releases/tag/all_public_uvr_models
"""

import argparse
from contextlib import ExitStack
import hashlib
import wave

import numpy as np
import onnxruntime as ort

RATE = 16000
_MODEL_SHA256 = "317554b07fe1ea5279a77f2b1520a41ea4b93432560c4ffd08792c30fddf9adc"
_MODEL_SIZE = 66_759_214
_MAX_SECONDS = 120

# UVR preset 55657dd70583b0fedfba5f67df11d711 (MD5 of the last 10,000 KiB).
# https://raw.githubusercontent.com/TRvlvr/application_data/main/mdx_model_data/model_data_new.json
_MODEL_RATE = 44100
_FFT = 6144
_HOP = 1024
_FRAMES = 256
_OVERLAP = 64
_GAIN = 1.022
_WINDOW = np.hanning(_FFT + 1)[:-1].astype(np.float32)


def _load_model(path, *, realtime=False):
    # Check the same bytes passed to ORT and bound reads of unrelated files.
    with path.open("rb") as file:
        weights = file.read(_MODEL_SIZE + 1)
    if hashlib.sha256(weights).hexdigest() != _MODEL_SHA256:
        raise ValueError("UVR-MDX-NET-Inst_HQ_3.onnx SHA-256 mismatch")
    options = ort.SessionOptions()
    options.intra_op_num_threads = options.inter_op_num_threads = 1
    if realtime:
        if "DmlExecutionProvider" not in ort.get_available_providers():
            raise RuntimeError("DirectML unavailable")
        options.enable_mem_pattern = False
        options.execution_mode = ort.ExecutionMode.ORT_SEQUENTIAL
        provider = "DmlExecutionProvider"
    else:
        provider = "CPUExecutionProvider"
    session = ort.InferenceSession(weights, sess_options=options, providers=[provider])
    if realtime:
        if session.get_providers()[0] != provider:
            raise RuntimeError("DirectML initialization failed")
        session.disable_fallback()
    return session


def _read_mix(source):
    with source.open("rb") as file, wave.open(file, "rb") as reader:
        if reader.getparams()[:3] != (1, 2, RATE) or reader.getcomptype() != "NONE":
            raise ValueError("Expected a 16 kHz mono 16-bit PCM WAV")
        count = reader.getnframes()
        if not 0 < count <= _MAX_SECONDS * RATE:
            raise ValueError(f"Expected a nonempty WAV of at most {_MAX_SECONDS} seconds")
        data = reader.readframes(count)
        if len(data) != 2 * count:
            raise ValueError("Truncated WAV data")
        return np.frombuffer(data, "<i2")


def _resample(signal, size):
    """FFT resampling between two even lengths, with their Nyquist bins split or joined."""
    spectrum = np.fft.rfft(signal)
    if size > signal.size:
        spectrum[-1] *= 0.5
    elif size < signal.size:
        spectrum[size // 2] = 2 * spectrum[size // 2].real
    return (np.fft.irfft(spectrum, n=size) * (size / signal.size)).astype(np.float32)


def _predict(session, frames):
    # The model expects [batch, L-real/L-imag/R-real/R-imag, frequency, time].
    # Duplicate the mono spectrum, omit Nyquist and suppress the lowest 3 bins.
    spectrum = np.fft.rfft(frames * _WINDOW)[:, :-1].T
    planes = np.stack([spectrum.real, spectrum.imag] * 2)
    planes[:, :3, :] = 0
    inputs = {"input": np.ascontiguousarray(planes[None], dtype=np.float32)}
    output = session.run(None, inputs)[0][0]
    if not np.isfinite(output).all():
        raise FloatingPointError("Non-finite UVR model output")
    mono = ((output[0] + output[2]) + 1j * (output[1] + output[3])) * 0.5
    return np.fft.irfft(mono.T, n=_FFT) * _WINDOW


def _estimate(session, signal):
    """Crossfade 256-frame predictions, with context at both ends of the clip."""
    step = _FRAMES - _OVERLAP
    block = step * _HOP
    count = (signal.size + block - 1) // block
    start = (_OVERLAP // 2) * _HOP + _FFT // 2
    size = (count - 1) * block + (_FRAMES - 1) * _HOP + _FFT
    padded = np.pad(signal, (start, size - start - signal.size))
    frames = np.lib.stride_tricks.sliding_window_view(padded, _FFT)[::_HOP]
    result = np.zeros_like(padded)
    weight = np.zeros_like(padded)
    fade = np.ones(_FRAMES, dtype=np.float32)
    fade[:_OVERLAP] = np.hanning(2 * _OVERLAP)[:_OVERLAP]
    fade[-_OVERLAP:] = fade[:_OVERLAP][::-1]
    window_squared = _WINDOW ** 2
    for offset in range(0, count * step, step):
        prediction = _predict(session, frames[offset:offset + _FRAMES])
        for j, frame in enumerate(prediction):
            pos = (offset + j) * _HOP
            result[pos:pos + _FFT] += frame * fade[j]
            weight[pos:pos + _FFT] += window_squared * fade[j]
    center = slice(start, start + signal.size)
    return _GAIN * result[center] / weight[center]


def _instrumental(session, mix):
    # A 100 ms multiple gives even lengths at both rates. Pad each end with
    # silence so periodic FFT resampling does not wrap the clip boundaries.
    pad = RATE // 10
    signal = np.pad(mix.astype(np.float32) / 32768, (pad, pad + (-mix.size) % pad))
    up = _resample(signal, signal.size * _MODEL_RATE // RATE)
    estimate = _resample(_estimate(session, up), signal.size)[pad:pad + mix.size]
    if not np.isfinite(estimate).all():
        raise FloatingPointError("Non-finite instrumental estimate")
    return estimate


def separate(source, output_dir, *, model):
    if __package__:
        from .separate_live_audio import _local, _tracks
    else:
        from separate_live_audio import _local, _tracks

    source, output_dir, model = map(_local, (source, output_dir, model))
    if not source.is_file() or not model.is_file():
        raise ValueError("Mix WAV and UVR model must be existing local files")
    mix = _read_mix(source)
    output_dir.mkdir(parents=True, exist_ok=True)
    with ExitStack() as cleanup, ExitStack() as files:
        writers = []
        for name in ("instrumental.wav", "vocals.wav"):
            path = output_dir / name
            raw = files.enter_context(path.open("xb"))
            cleanup.callback(path.unlink, missing_ok=True)
            writer = files.enter_context(wave.open(raw, "wb"))
            writer.setparams((1, 2, RATE, mix.size, "NONE", ""))
            writers.append(writer)
        estimate = _instrumental(_load_model(model), mix)
        _, instrumental, vocals = _tracks(mix, estimate)
        for writer, track in zip(writers, (instrumental, vocals)):
            writer.writeframes(track.astype("<i2").tobytes())
        files.close()
        cleanup.pop_all()
    return mix.size


def main():
    parser = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    parser.add_argument("source", help="local mix WAV")
    parser.add_argument("-o", "--output-dir", required=True, help="existing tracks are never overwritten")
    parser.add_argument("--model", required=True, help="local UVR-MDX-NET-Inst_HQ_3.onnx weights")
    args = parser.parse_args()
    try:
        count = separate(**vars(args))
    except (OSError, EOFError, ValueError, ArithmeticError, wave.Error) as exc:
        parser.error(str(exc) or "Invalid WAV file")
    print(f"Wrote {count} samples per track ({count / RATE:.4f} s) in {args.output_dir}")


if __name__ == "__main__":
    main()
