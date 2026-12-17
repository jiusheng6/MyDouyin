"""Extract aligned 16 kHz mono WAVs from a local recording for subtitle review.

The first decoded audio sample is time zero. speech.wav is GTCRN-enhanced
speech. background.wav is mix.wav minus speech.wav and may still contain
speech or singing. It is not an isolated instrumental track.
"""

import argparse
from contextlib import ExitStack
from itertools import chain
import math
from pathlib import Path
import wave

import av
import numpy as np

if __package__:
    from .whisper_gtcrn import SpeechSeparator
else:
    from whisper_gtcrn import SpeechSeparator


RATE = 16000
DEFAULT_MODEL = Path(__file__).resolve().parents[2] / "whisper-live/models/gtcrn_simple.onnx"
_BLOCK = 16 * RATE
_HISTORY = 2 * RATE
_LOOKAHEAD = 256  # One GTCRN hop for the final centered analysis window.


def _local(value):
    path = Path(value)
    raw = str(value).replace("\\", "/")
    if raw.startswith("//") or "://" in raw or ":" in raw[len(path.drive):]:
        raise ValueError(f"Expected a local path, got {value}")
    return path


def _samples(source, first, stop):
    # Pass an open file and disable FFmpeg protocols, including nested playlist URLs.
    # Keep this option on the container only. Passing it to stream probing as
    # well can crash PyAV 16 when a demuxer such as FLV discovers new streams.
    with source.open("rb") as f, av.open(f, container_options={"protocol_whitelist": "none"}) as media:
        if not media.streams.audio:
            raise ValueError("Recording has no audio stream")
        resampler = av.AudioResampler(format="s16", layout="mono", rate=RATE)
        position = 0
        # Count decoded samples instead of relying on a seek index or continuous
        # live timestamps. The final None drains the resampler at EOF.
        for frame in chain(media.decode(audio=0), (None,)):
            for out in resampler.resample(frame):
                left = max(first - position, 0)
                right = min(stop - position, out.samples)
                if right > left:
                    yield out.to_ndarray()[0, left:right]
                position += out.samples
                if position >= stop:
                    return


def _windows(samples):
    # enhance() starts with fresh recurrent state. Supply real audio on both
    # sides of each cut, then write only the non-overlapping middle.
    parts = []
    history = pending = 0
    for chunk in samples:
        parts.append(chunk)
        pending += chunk.size
        while pending >= _BLOCK + _LOOKAHEAD:
            audio = np.concatenate(parts)
            cut = history + _BLOCK
            yield audio[:cut + _LOOKAHEAD], slice(history, cut)
            parts = [audio[cut - _HISTORY:]]
            history = _HISTORY
            pending -= _BLOCK
    if pending:
        yield np.concatenate(parts), slice(history, None)


def _tracks(mix, speech):
    # Leave room for the residual at full scale so the two PCM tracks always
    # add back to the exact mix, even when enhancement overshoots.
    mix = mix.astype(np.int32)
    speech = np.clip(np.rint(speech * 32768), np.maximum(-32768, mix - 32767),
                     np.minimum(32767, mix + 32768)).astype(np.int32)
    return mix, speech, mix - speech


def separate(source, output_dir, *, start=0.0, end=None, model=DEFAULT_MODEL):
    source, output_dir, model = map(_local, (source, output_dir, model))
    if end is None:
        end = start + 60
    if not (0 <= start < end and math.isfinite(end)):
        raise ValueError("Expected finite seconds with 0 <= start < end")
    first, stop = round(start * RATE), round(end * RATE)
    if not 0 < stop - first <= (2**32 - 37) // 2:
        raise ValueError("Interval must fit a 16-bit WAV and contain at least one sample")
    if not source.is_file() or not model.is_file():
        raise ValueError("Recording and GTCRN model must be existing local files")

    separator = SpeechSeparator(model)
    output_dir.mkdir(parents=True, exist_ok=True)
    count = 0
    with ExitStack() as cleanup, ExitStack() as files:
        writers = []
        for name in ("mix.wav", "speech.wav", "background.wav"):
            path = output_dir / name
            raw = files.enter_context(path.open("xb"))
            cleanup.callback(path.unlink, missing_ok=True)
            writer = files.enter_context(wave.open(raw, "wb"))
            writer.setparams((1, 2, RATE, 0, "NONE", ""))
            writers.append(writer)
        for audio, keep in _windows(_samples(source, first, stop)):
            mix = audio[keep]
            speech = separator.enhance(audio.astype(np.float32) / 32768)[keep]
            for writer, track in zip(writers, _tracks(mix, speech)):
                writer.writeframesraw(track.astype("<i2").tobytes())
            count += mix.size
        if not count:
            raise ValueError("No audio samples in the requested interval")
        files.close()  # Finalize all WAV headers before disarming cleanup.
        cleanup.pop_all()
    return count


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("source", help="local audio or video file, first audio stream")
    parser.add_argument("-o", "--output-dir", required=True, help="existing tracks are never overwritten")
    parser.add_argument("--start", type=float, default=0, help="start in seconds (default 0)")
    parser.add_argument("--end", type=float, help="exclusive end in seconds (default start + 60 or EOF)")
    parser.add_argument("--model", default=DEFAULT_MODEL, help=f"local GTCRN weights (default {DEFAULT_MODEL})")
    args = parser.parse_args()
    try:
        count = separate(**vars(args))
    except (OSError, ValueError, ArithmeticError, av.FFmpegError) as exc:
        parser.error(str(exc))
    print(f"Wrote {count} samples per track ({count / RATE:.4f} s) in {args.output_dir}")


if __name__ == "__main__":
    main()
