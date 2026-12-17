"""Offline tests. Set MYDOUYIN_MDX_TEST_MODEL to include a real UVR CLI run."""

import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch
import wave

import numpy as np

if __package__:
    from . import separate_music as app
else:
    import separate_music as app


class SeparateMusicTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        self.source = self.root / "mix.wav"
        self.output = self.root / "tracks"
        self.model = self.root / "test.onnx"
        self.model.write_bytes(b"not real weights")
        # Odd length and a tone spanning a prediction boundary.
        t = np.arange(5 * app.RATE + 103)
        tone = np.sin(2 * np.pi * 440 * t / app.RATE) * np.hanning(t.size)
        self.pcm = np.rint(20000 * tone).astype("<i2")
        self.write_mix(self.pcm.tobytes())

    def write_mix(self, data, channels=1, width=2, rate=16000):
        with wave.open(str(self.source), "wb") as writer:
            writer.setparams((channels, width, rate, 0, "NONE", ""))
            writer.writeframes(data)

    def separate(self):
        return app.separate(self.source, self.output, model=self.model)

    def tracks(self):
        tracks = []
        for name in ("instrumental.wav", "vocals.wav"):
            with wave.open(str(self.output / name)) as reader:
                self.assertEqual(reader.getparams()[:4], (1, 2, 16000, self.pcm.size))
                pcm = np.frombuffer(reader.readframes(self.pcm.size), "<i2")
                tracks.append(pcm.astype(np.int32))
        np.testing.assert_array_equal(tracks[0] + tracks[1], self.pcm)
        return tracks

    def test_spectrum_layout_overlap_and_sample_alignment(self):
        def predict(names, inputs):
            planes = inputs["input"]
            self.assertEqual(planes.shape, (1, 4, 3072, 256))
            self.assertEqual(planes.dtype, np.float32)
            np.testing.assert_array_equal(planes[:, :2], planes[:, 2:])
            np.testing.assert_array_equal(planes[:, :, :3, :], 0)
            return [planes * (0.25 / 1.022)]

        with patch.object(app, "_load_model") as model:
            model.return_value.run.side_effect = predict
            self.assertEqual(self.separate(), self.pcm.size)
            self.assertEqual(model.return_value.run.call_count, 2)
        instrumental, vocals = self.tracks()
        np.testing.assert_allclose(instrumental, self.pcm * 0.25, atol=1)
        np.testing.assert_allclose(vocals, self.pcm * 0.75, atol=1)

    def test_resample_preserves_nyquist_and_impulses(self):
        x = np.tile(np.array([-0.4, 0.4], np.float32), 800)
        x[0] += 0.3
        x[-1] -= 0.2
        up = app._resample(x, 4410)
        np.testing.assert_allclose(app._resample(up, x.size), x, atol=1e-6)

    def test_wrong_model_rejected_before_onnx(self):
        with patch.object(app.ort, "InferenceSession") as load:
            with self.assertRaisesRegex(ValueError, "SHA-256"):
                self.separate()
            load.assert_not_called()
        self.assertEqual(list(self.output.iterdir()), [])

    def test_remote_paths_blocked(self):
        args = dict(source=self.source, output_dir=self.output, model=self.model)
        for key, path in (("source", "https://example.invalid/mix.wav"),
                          ("output_dir", "//host/share/tracks"), ("model", "file:///tmp/model")):
            with self.subTest(key=key), self.assertRaisesRegex(ValueError, "local path"):
                app.separate(**{**args, key: path})

    def test_invalid_or_oversized_wav_rejected_before_model(self):
        with patch.object(app, "_load_model") as load:
            for props in ({"channels": 2}, {"width": 1}, {"rate": 44100}):
                self.write_mix(bytes(100), **props)
                with self.subTest(props=props), self.assertRaisesRegex(ValueError, "PCM WAV"):
                    self.separate()
            for count in (0, 120 * app.RATE + 1):
                self.write_mix(bytes(2 * count))
                with self.subTest(count=count), self.assertRaisesRegex(ValueError, "120 seconds"):
                    self.separate()
            self.write_mix(bytes(100))
            self.source.write_bytes(self.source.read_bytes()[:-2])
            with self.assertRaisesRegex(ValueError, "Truncated"):
                self.separate()
            load.assert_not_called()
        self.assertFalse(self.output.exists())

    def test_existing_track_preserved_without_partial_files(self):
        self.output.mkdir()
        existing = self.output / "vocals.wav"
        existing.write_bytes(b"original")
        with patch.object(app, "_load_model") as load, self.assertRaises(FileExistsError):
            self.separate()
        load.assert_not_called()
        self.assertEqual(list(self.output.iterdir()), [existing])
        self.assertEqual(existing.read_bytes(), b"original")

    def test_failed_inference_leaves_no_partial_files(self):
        with patch.object(app, "_load_model") as load:
            load.return_value.run.return_value = [np.array([[np.nan]])]
            with self.assertRaisesRegex(FloatingPointError, "Non-finite"):
                self.separate()
        self.assertEqual(list(self.output.iterdir()), [])

    @unittest.skipUnless(os.environ.get("MYDOUYIN_MDX_TEST_MODEL"), "no local model")
    def test_cli_real_model(self):
        self.pcm = self.pcm[:app.RATE + 1]
        self.write_mix(self.pcm.tobytes())
        subprocess.run([sys.executable, "-B", app.__file__, str(self.source), "-o", str(self.output),
                        "--model", os.environ["MYDOUYIN_MDX_TEST_MODEL"]], check=True, capture_output=True)
        instrumental, _ = self.tracks()
        self.assertTrue(np.any(instrumental))


if __name__ == "__main__":
    unittest.main()
