"""Local checks for the optional live MDX worker and its timeout boundary."""
import os
from pathlib import Path
from queue import Queue
from tempfile import TemporaryDirectory
from threading import Event
import unittest
from unittest.mock import patch

import numpy as np

if __package__:
    from . import whisper_mdx as mdx
else:
    import whisper_mdx as mdx


class LiveMDXTest(unittest.TestCase):
    def test_missing_files_do_not_start_a_process(self):
        with TemporaryDirectory() as tmp, patch.object(mdx.subprocess, "Popen") as spawn:
            self.assertIsNone(mdx.LiveMDX.optional(Path(tmp)))
            spawn.assert_not_called()

    def test_late_result_cannot_enter_next_utterance(self):
        engine = mdx.LiveMDX.__new__(mdx.LiveMDX)
        engine.ready, engine.failed = Event(), False
        engine._jobs = Queue()
        audio = np.ones(16000, np.float32)
        self.assertIsNone(engine.separate(audio, {}))  # loading
        engine.ready.set()
        self.assertIsNone(engine.separate(np.zeros(mdx._LIMIT + 1), {}))
        self.assertTrue(engine._jobs.empty())
        stats = {}
        with patch.object(mdx, "_BUDGET", 0):
            self.assertIsNone(engine.separate(audio, stats))
            self.assertTrue(stats["mdx_timeout"])
            self.assertIsNone(engine.separate(audio, {}))  # still busy
            self.assertEqual(engine._jobs.qsize(), 1)
            pcm, first = engine._jobs.get_nowait()
            self.assertTrue(np.all(pcm == 32767))
            first.set_result(audio)
            engine.ready.set()
            self.assertIsNone(engine.separate(-audio, {}))
            pcm, second = engine._jobs.get_nowait()
            self.assertIsNot(first, second)
            self.assertTrue(np.all(pcm == -32768))

    @unittest.skipUnless(os.environ.get("MYDOUYIN_MDX_LIVE_ROOT"), "no DirectML runtime")
    def test_directml_pipe_and_shutdown(self):
        engine = mdx.LiveMDX.optional(Path(os.environ["MYDOUYIN_MDX_LIVE_ROOT"]))
        self.assertIsNotNone(engine)
        try:
            self.assertTrue(engine.ready.wait(15))
            with patch.object(mdx, "_BUDGET", 5):
                for count in (16000, mdx._LIMIT):
                    self.assertTrue(engine.ready.wait(2))
                    source = np.sin(np.arange(count) * .05).astype(np.float32) * .05
                    vocals = engine.separate(source, {})
                    self.assertIsNotNone(vocals)
                    self.assertEqual(vocals.shape, source.shape)
                    self.assertTrue(np.all(np.isfinite(vocals)))
        finally:
            engine.close()
        self.assertFalse(engine._thread.is_alive())
        self.assertIsNotNone(engine._process.poll())
        self.assertFalse(engine.ready.is_set())


if __name__ == "__main__":
    unittest.main()
