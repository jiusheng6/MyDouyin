"""Optional DirectML vocal separation for Korean live subtitles on Windows.

The offline splitter uses the normal CPU runtime. This helper uses a private
DirectML runtime in a child process so it cannot replace Whisper's CPU Ort DLLs.
One worker per service, no sockets, no shared audio history or files.
"""
import atexit
from concurrent.futures import Future, TimeoutError
import importlib.util
from pathlib import Path
from queue import Queue
import struct
import subprocess
import sys
import threading
import time

import numpy as np


_MODEL = "UVR-MDX-NET-Inst_HQ_3.onnx"
_LIMIT = 4 * 16000 + 1600  # current window plus at most 100 ms of context
_BUDGET = .150


def _serve(root):
    sys.path.insert(0, str(root / "mdx-runtime"))
    spec = importlib.util.spec_from_file_location(
        "separate_music", Path(__file__).with_name("separate_music.py"))
    mdx = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(mdx)
    session = mdx._load_model(root / "models" / _MODEL, realtime=True)
    mdx._instrumental(session, np.zeros(16000, dtype="<i2"))
    source, sink = sys.stdin.buffer, sys.stdout.buffer
    sink.write(b"MDX1")
    sink.flush()
    while header := source.read(4):
        count, = struct.unpack("<I", header)
        if not 0 < count <= _LIMIT:
            return
        samples = np.frombuffer(source.read(2 * count), dtype="<i2", count=count)
        vocals = samples.astype(np.float32) / 32768 - mdx._instrumental(session, samples)
        sink.write(vocals.astype("<f4", copy=False).tobytes())
        sink.flush()


class LiveMDX:
    """Drop work while warming or busy. A late reply belongs only to its request."""

    @classmethod
    def optional(cls, root):
        if (sys.platform != "win32" or not (root / "models" / _MODEL).is_file()
                or not (root / "mdx-runtime/onnxruntime/__init__.py").is_file()):
            return None
        return cls(root)

    def __init__(self, root):
        self.ready = threading.Event()
        self.failed = False
        self._jobs = Queue()
        self._stop = threading.Event()
        self._process = subprocess.Popen(
            [sys.executable, "-I", "-B", "-u", str(Path(__file__).resolve()), str(root.resolve())],
            stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL,
            creationflags=subprocess.CREATE_NO_WINDOW)
        self._thread = threading.Thread(target=self._run, daemon=True, name="mdx-voice")
        self._thread.start()
        atexit.register(self.close)

    def close(self):
        self._stop.set()
        self.ready.clear()
        self._jobs.put(None)
        self._thread.join(.35)
        if self._thread.is_alive():
            self._process.kill()
            self._thread.join(.5)
        atexit.unregister(self.close)

    def _run(self):
        active = None
        try:
            with self._process as proc:
                if proc.stdout.read(4) != b"MDX1":
                    raise OSError("MDX initialization failed")
                while not self._stop.is_set():
                    self.ready.set()
                    job = self._jobs.get()
                    if job is None:
                        break
                    samples, active = job
                    proc.stdin.write(struct.pack("<I", samples.size))
                    proc.stdin.write(samples.tobytes())
                    proc.stdin.flush()
                    data = proc.stdout.read(samples.size * 4)
                    active.set_result(np.frombuffer(data, dtype="<f4", count=samples.size))
                    active = job = samples = data = None
        except Exception:
            self.failed = True
            if active is not None and not active.done():
                active.set_result(None)
        finally:
            self.ready.clear()

    def separate(self, audio, stats):
        # The Whisper server serializes recognition with its inference gate.
        stats["mdx_ready"] = self.ready.is_set()
        if self.failed:
            stats["mdx_failed"] = True
        if not stats["mdx_ready"] or not 0 < audio.size <= _LIMIT:
            return None
        started = time.monotonic()
        self.ready.clear()
        result = Future()
        pcm = np.rint(np.clip(audio * 32768, -32768, 32767)).astype("<i2")
        self._jobs.put((pcm, result))
        try:
            return result.result(timeout=_BUDGET)
        except TimeoutError:
            stats["mdx_timeout"] = True
            return None
        finally:
            stats["mdx_ms"] = round((time.monotonic() - started) * 1000, 1)


if __name__ == "__main__":
    _serve(Path(sys.argv[1]))
