"""Offline tests. Set MYDOUYIN_GTCRN_TEST_MODEL to include real enhancement."""

import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
from unittest.mock import patch
import wave

import av
import numpy as np

if __package__:
    from . import separate_live_audio as app
else:
    import separate_live_audio as app


class SeparateLiveAudioTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name)
        self.source = self.root / "recording.wav"
        self.output = self.root / "tracks"
        self.pcm = np.random.default_rng(42).integers(-32768, 32768, 34 * app.RATE, dtype="<i2")
        with wave.open(str(self.source), "wb") as writer:
            writer.setparams((1, 2, app.RATE, 0, "NONE", ""))
            writer.writeframes(self.pcm.tobytes())

    def tracks(self, count):
        tracks = []
        for name in ("mix.wav", "speech.wav", "background.wav"):
            with wave.open(str(self.output / name)) as reader:
                self.assertEqual(reader.getparams()[:4], (1, 2, 16000, count))
                tracks.append(np.frombuffer(reader.readframes(count), "<i2").astype(np.int32))
        np.testing.assert_array_equal(tracks[0], tracks[1] + tracks[2])
        return tracks

    def test_exact_interval_across_multiple_bounded_model_calls(self):
        with patch.object(app, "SpeechSeparator") as model:
            enhance = model.return_value.enhance
            enhance.side_effect = lambda audio: audio * 0.5
            count = app.separate(self.source, self.output, start=0.125, end=33.375, model=self.source)
        self.assertEqual(count, 532000)
        mix, speech, _ = self.tracks(count)
        np.testing.assert_array_equal(mix, self.pcm[2000:534000])
        np.testing.assert_array_equal(speech, np.rint(mix / 2))
        self.assertGreater(enhance.call_count, 1)
        for call in enhance.call_args_list:
            audio = call.args[0]
            self.assertEqual(audio.dtype, np.float32)
            self.assertLessEqual(audio.size, app._HISTORY + app._BLOCK + app._LOOKAHEAD)

    def test_stereo_flac_resampled_through_eof(self):
        recording = self.root / "recording.flac"
        with av.open(str(recording), "w") as media:
            stream = media.add_stream("flac", rate=48000)
            stream.layout = "stereo"
            data = np.full((1, 2 * 48000), 1000, dtype=np.int16)
            frame = av.AudioFrame.from_ndarray(data, format="s16", layout="stereo")
            frame.sample_rate = 48000
            for packet in stream.encode(frame) + stream.encode(None):
                media.mux(packet)
        with patch.object(app, "SpeechSeparator") as model:
            model.return_value.enhance.side_effect = lambda audio: audio
            count = app.separate(recording, self.output, start=0.25, model=self.source)
        self.assertEqual(count, 12000)
        mix, speech, background = self.tracks(count)
        np.testing.assert_allclose(mix, 1000, atol=1)
        np.testing.assert_array_equal(mix, speech)
        np.testing.assert_array_equal(background, 0)

    def test_no_wraparound_at_full_scale(self):
        mix, speech, residual = app._tracks(
            np.array([-32768, 32767], np.int16), np.array([1.2, -1.5], np.float32))
        np.testing.assert_array_equal(mix, speech + residual)
        for track in (speech, residual):
            np.testing.assert_array_equal(track, track.astype("<i2"))

    def test_invalid_paths_and_times_rejected_before_opening(self):
        with patch.object(app.av, "open") as open_media:
            for source in ("https://example.invalid/x", "file:///tmp/x", "//host/share/x"):
                with self.assertRaisesRegex(ValueError, "local path"):
                    app.separate(source, self.output, model=self.source)
            for a, b in ((-1, 2), (1, 1), (0, 1e-9), (0, float("inf")), (float("nan"), 2)):
                with self.assertRaises(ValueError):
                    app.separate(self.source, self.output, start=a, end=b, model=self.source)
            open_media.assert_not_called()

    def test_playlist_cannot_open_a_second_file(self):
        playlist = self.root / "recordings.ffconcat"
        playlist.write_text("ffconcat version 1.0\nfile recording.wav\n", encoding="ascii")
        with self.assertRaises(av.FFmpegError):
            list(app._samples(playlist, 0, app.RATE))

    def test_failure_and_empty_interval_leave_no_partial_outputs(self):
        with patch.object(app, "SpeechSeparator") as model:
            with self.assertRaisesRegex(ValueError, "No audio samples"):
                app.separate(self.source, self.output, start=35, model=self.source)
            model.return_value.enhance.side_effect = [
                np.zeros(app._BLOCK + app._LOOKAHEAD), FloatingPointError("failed")]
            with self.assertRaises(FloatingPointError):
                app.separate(self.source, self.output, model=self.source)
        self.assertEqual(list(self.output.iterdir()), [])

    def test_existing_track_preserved(self):
        self.output.mkdir()
        existing = self.output / "background.wav"
        existing.write_bytes(b"preserve")
        with patch.object(app, "SpeechSeparator"), self.assertRaises(FileExistsError):
            app.separate(self.source, self.output, model=self.source)
        self.assertEqual(list(self.output.iterdir()), [existing])
        self.assertEqual(existing.read_bytes(), b"preserve")

    @unittest.skipUnless(os.environ.get("MYDOUYIN_GTCRN_TEST_MODEL"), "no local model")
    def test_cli_real_model_with_flv_video_and_aac(self):
        recording = self.root / "recording.flv"
        with av.open(str(recording), "w") as media:
            video = media.add_stream("flv", rate=25)
            video.width = video.height = 32
            audio = media.add_stream("aac", rate=48000)
            audio.layout = "mono"
            frame = av.VideoFrame.from_ndarray(np.zeros((32, 32, 3), np.uint8), format="rgb24")
            data = self.pcm[:48000].astype(np.float32)[None, :] / 32768
            sound = av.AudioFrame.from_ndarray(data, format="fltp", layout="mono")
            sound.sample_rate = 48000
            for packet in video.encode(frame) + video.encode() + audio.encode(sound) + audio.encode():
                media.mux(packet)
        # Isolate the CLI so a native FLV stream-probing failure cannot kill the test runner.
        subprocess.run([sys.executable, "-B", app.__file__, str(recording), "-o", str(self.output),
                        "--start", "0.1", "--end", "0.9", "--model", os.environ["MYDOUYIN_GTCRN_TEST_MODEL"]],
                       check=True, capture_output=True)
        mix, speech, _ = self.tracks(12800)
        self.assertFalse(np.array_equal(speech, mix))


if __name__ == "__main__":
    unittest.main()
