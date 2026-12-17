"""Word alignment regression tests, with no model files or GPU required."""
from types import SimpleNamespace
import unittest
from unittest.mock import Mock, patch

import numpy as np

if __package__:
    from . import whisper_korean as ko
else:
    import whisper_korean as ko


def word(start, end, text):
    return SimpleNamespace(start=start, end=end, word=text)


def segment(text, words=None, score=-.2, end=3.5):
    return SimpleNamespace(start=0, end=end, text=text, words=words,
                           no_speech_prob=.01, avg_logprob=score, compression_ratio=1.)


class WordTimingTest(unittest.TestCase):
    def setUp(self):
        self.model = Mock()
        self.audio = np.full(4 * ko.RATE, .1, dtype=np.float32)

    def test_stretched_word_after_quiet_lead(self):
        # VAD picks up a reply late in a short word that Whisper stretched
        # back to zero. Preserve the word, without inventing another segment.
        words = [word(0., 2.78, "됐다!")]
        self.model.transcribe.return_value = [segment("됐다!", words)], None
        speech = np.r_[np.full(72, .06), np.full(15, .94), np.zeros(38)]
        out = ko._decode(self.model, self.audio, 0, 1, speech=speech)
        self.assertEqual(len(out), 1)
        self.assertEqual(out[0]["text"], "됐다!")
        self.assertTrue(2.0 < out[0]["start"] < 2.3)
        self.assertEqual(out[0]["end"], 2.78)
        self.assertTrue(self.model.transcribe.call_args.kwargs["word_timestamps"])
        self.assertEqual(self.model.transcribe.call_count, 1)

    def test_do_not_walk_past_soft_words_or_take_the_next_attack(self):
        for speech in (np.r_[np.full(25, .49), np.zeros(20), np.ones(16)],
                       np.r_[np.zeros(55), np.ones(20)],
                       np.r_[np.zeros(30), np.ones(3), np.zeros(30)],
                       np.r_[np.zeros(30), np.nan, np.ones(20)]):
            self.assertEqual(ko._word_onset(0, 2.0, 1.5, speech), 0)

    def test_split_complete_turns_at_their_actual_words(self):
        words = [word(.1, .78, " 어디야?"), word(1.28, 1.84, " 나"),
                 word(1.84, 2.14, " 여기.")]
        self.model.transcribe.return_value = [segment("어디야? 나 여기.", words)], None
        out = ko._decode(self.model, self.audio, 0, 1)
        self.assertEqual([(s["id"], s["start"], s["end"], s["text"]) for s in out],
                         [(0, .1, .78, "어디야?"), (1, 1.28, 2.14, "나 여기.")])
        words[0].word = " 그럼"
        self.model.transcribe.return_value = [segment("그럼 나 여기.", words)], None
        self.assertEqual(len(ko._decode(self.model, self.audio, 0, 1)), 1)

    def test_keep_partial_transcript_and_short_edge_syllable(self):
        words = [word(0., .12, " 나"), word(.12, 1.1, " 여기야")]
        for aligned in (words, words[:1]):
            self.model.transcribe.return_value = [segment("나 여기야", aligned)], None
            out = ko._decode(self.model, self.audio, 0, 1, edge=ko.RATE // 10)
            self.assertEqual(out[0]["text"], "나 여기야")
            self.assertEqual(out[0]["start"], 0.)

    def test_skip_expensive_retry_when_primary_is_usable(self):
        engine = ko.KoreanLive.__new__(ko.KoreanLive)
        engine.model, engine.yamnet, engine.speaker = self.model, None, None
        self.model.transcribe.return_value = [segment("여기야", score=-.90)], None
        with patch.object(ko, "_speech", return_value=np.ones(125)), \
                patch.object(ko.time, "monotonic", side_effect=[0, .45]):
            out = engine.recognize(self.audio, 0)
        self.assertFalse(out["mylive"]["retry"])
        self.assertEqual(out["text"], "여기야")
        self.model.transcribe.assert_called_once()

    def test_interrupted_turn_limits_retry_history(self):
        engine = ko.KoreanLive.__new__(ko.KoreanLive)
        engine.model, engine.yamnet, engine.speaker = self.model, None, None
        self.model.transcribe.side_effect = [
            ([segment("여기야", score=-1.3)], None),
            ([segment("우리 여기", [word(.22, .45, "우리"), word(1.2, 1.9, " 여기")])], None),
        ]
        with patch.object(ko, "_speech", side_effect=[np.ones(32), np.r_[np.zeros(92), np.ones(2)]]):
            out = engine.recognize(self.audio, 3 * ko.RATE)
        self.assertTrue(out["mylive"]["replaced"])
        self.assertEqual(len(self.model.transcribe.call_args.args[0]), 2 * ko.RATE)
        self.assertEqual(out["segments"][0]["start"], .2)
        self.assertEqual(out["text"], "여기")


if __name__ == "__main__":
    unittest.main()
