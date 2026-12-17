"""Offline tests with synthetic speech and a deterministic decoder."""
from types import SimpleNamespace
import unittest
from unittest.mock import Mock, patch

import numpy as np

if __package__:
    from . import whisper_korean as ko
else:
    import whisper_korean as ko


def segment(text, prob=-0.3, words=None, end=1.0):
    return SimpleNamespace(start=0, end=end, text=text, no_speech_prob=0.01,
                           compression_ratio=1.0, avg_logprob=prob, words=words)


def decode(*items):
    return list(items), None


class KoreanLiveTest(unittest.TestCase):
    def setUp(self):
        self.live = ko.KoreanLive.__new__(ko.KoreanLive)
        self.live.model = Mock()
        self.live.separator = Mock()
        self.live.separator.enhance.return_value = np.full(ko.RATE, 0.05, dtype=np.float32)
        self.speech = patch.object(ko, "_speech", return_value=np.ones(32))
        self.vad = self.speech.start()
        self.addCleanup(self.speech.stop)
        self.raw = np.full(ko.RATE, 0.1, dtype=np.float32)

    def test_no_speech_or_nonfinite(self):
        self.vad.return_value = np.zeros(32)
        for samples in (self.raw, self.raw[:120], self.raw * np.nan):
            self.assertEqual(self.live.recognize(samples, 0)["text"], "")
        self.live.model.transcribe.assert_not_called()
        self.live.separator.enhance.assert_not_called()

    def test_music_gate_and_unchanged_waveform(self):
        self.vad.return_value = np.array([1.] * 4 + [0.] * 28)
        self.live.separator.enhance.return_value = self.raw * 0.05
        out = self.live.recognize(self.raw, 0)
        self.assertTrue(out["mylive"]["enhanced"])
        self.live.model.transcribe.assert_not_called()
        self.live.separator.enhance.return_value = self.raw * 0.8
        self.live.model.transcribe.return_value = decode(segment("여기"))
        out = self.live.recognize(self.raw, 0)
        self.assertEqual(out["text"], "여기")
        self.assertTrue(np.all(self.raw == np.float32(0.1)))
        self.assertFalse(out["mylive"]["retry"])

    def test_short_context_remapped_and_silence_breaks_chain(self):
        self.live.model.transcribe.return_value = decode(segment("지금", end=1.1))
        both = np.tile(self.raw, 2)
        out = self.live.recognize(both, ko.RATE)
        self.assertEqual(out["duration"], 1)
        self.assertEqual(out["segments"][0]["end"], 1)
        self.assertTrue(out["mylive"]["overlap"])
        self.assertEqual(len(self.live.model.transcribe.call_args.args[0]), 17600)
        self.vad.side_effect = [np.ones(32), np.zeros(32)]
        out = self.live.recognize(both, ko.RATE)
        self.assertFalse(out["mylive"]["overlap"])
        self.assertEqual(len(self.live.model.transcribe.call_args.args[0]), ko.RATE)

    def test_retry_crops_history_by_word_and_keeps_new_timestamps(self):
        words = [SimpleNamespace(start=0.1, end=0.8, word="아까"),
                 SimpleNamespace(start=0.95, end=1.75, word=" 지금")]
        self.live.model.transcribe.side_effect = [
            decode(segment("지금?", -1.2)),
            decode(segment("아까 지금", -0.2, words, 1.75))]
        out = self.live.recognize(np.tile(self.raw, 2), ko.RATE)
        self.assertEqual(out["text"], "지금")
        self.assertTrue(out["mylive"]["replaced"])
        self.assertEqual(out["segments"][0]["start"], 0)
        self.assertEqual(out["segments"][0]["end"], 0.75)
        self.assertEqual(self.live.model.transcribe.call_count, 2)

    def test_retry_does_not_replace_with_weaker_or_failed_alternative(self):
        for candidate in (decode(), decode(segment("다음", -1.0)), RuntimeError()):
            self.live.model.transcribe.reset_mock()
            self.live.model.transcribe.side_effect = [decode(segment("맞아", -0.9)), candidate]
            out = self.live.recognize(self.raw, 0)
            self.assertTrue(out["mylive"]["retry"])
            self.assertTrue(out["mylive"]["enhanced"])
            self.assertFalse(out["mylive"]["replaced"])
            self.assertEqual(out["text"], "맞아")
            self.assertEqual(self.live.model.transcribe.call_count, 2)

    def test_busy_decoder_skips_retry(self):
        self.live.model.transcribe.return_value = decode(segment("안녕", -0.9))
        with patch.object(ko.time, "monotonic", side_effect=[0, 0.61]):
            out = self.live.recognize(self.raw, 0)
        self.assertFalse(out["mylive"]["retry"])
        self.live.model.transcribe.assert_called_once()


if __name__ == "__main__":
    unittest.main()
