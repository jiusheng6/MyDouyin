"""Offline regression cases for low-confidence Korean captions over music."""
from types import SimpleNamespace
import unittest
from unittest.mock import Mock, patch

import numpy as np

if __package__:
    from . import whisper_korean as ko
else:
    import whisper_korean as ko


def segment(start, end, prob, silence):
    return SimpleNamespace(start=start, end=end, text="이야기", words=None,
                           avg_logprob=prob, compression_ratio=1., no_speech_prob=silence)


class BackingTest(unittest.TestCase):
    def setUp(self):
        self.live = ko.KoreanLive.__new__(ko.KoreanLive)
        self.live.model = Mock()
        self.live.separator = Mock()
        self.live.separator.enhance.side_effect = np.copy
        self.live.speaker = None
        self.live.yamnet = Mock()
        self.scores = np.zeros((8, 521))
        self.scores[:3, 132] = .9
        self.scores[1, 24] = .06
        self.scores[-1, 0] = .92  # rap can score as speech
        self.live.yamnet.run.return_value = [self.scores]
        self.speech = np.linspace(.25, .93, 125)
        self.audio = np.full(ko.RATE * 4, .075, dtype=np.float32)

    def recognize(self, *segments, overlap=False, retry=None):
        self.live.model.transcribe.side_effect = [(segments, None), (retry or [], None)]
        samples, left = self.audio, 0
        if overlap:
            left = ko.RATE // 2
            samples = np.r_[self.audio[:left], self.audio]
        with patch.object(ko, "_speech", side_effect=[self.speech, np.ones(16)]):
            return self.live.recognize(samples, left)

    def test_flat_rap_bed_needs_weak_asr_or_consistent_no_speech(self):
        weak = segment(0, 4, -1.1, .2)
        self.assertTrue(self.recognize(weak)["mylive"]["backing_fragment"])
        self.assertTrue(self.recognize(segment(0, 4, -.18, .14))["text"])
        split = [segment(0, 2, -.3, .68), segment(2, 4, -.3, .68)]
        self.assertTrue(self.recognize(*split)["mylive"]["music_filtered"])
        split[1].no_speech_prob = .11
        self.assertEqual(len(self.recognize(*split)["segments"]), 2)
        self.assertTrue(self.recognize(weak, retry=[segment(0, 4, -.32, .08)])["text"])

    def test_exclude_previous_tail_only_with_overlap_and_no_new_speaker(self):
        self.scores[1, 24] = 0
        self.scores[:, 132] = .4
        self.scores[1, 132] = .88
        self.speech[:] = .2
        self.speech[:8] = .87
        self.audio[:4000] *= 3
        weak = segment(0, 2, -1.3, .16)
        self.assertTrue(self.recognize(weak, overlap=True)["mylive"]["backing_fragment"])
        self.assertTrue(self.recognize(weak)["text"])
        self.speech[74:88] = .86
        self.assertTrue(self.recognize(weak, overlap=True)["text"])

    def test_late_caption_in_music_needs_two_classifiers_and_uncertain_asr(self):
        self.scores[:] = 0
        self.scores[0, 0] = .40
        self.scores[1:, 132] = .95
        self.speech[:20] = .98
        self.speech[20:] = .10
        late = segment(2.6, 3.2, -.9, .65)
        self.assertTrue(self.recognize(late)["mylive"]["music_filtered"])
        self.assertTrue(self.recognize(segment(.1, .9, -.9, .65))["text"])
        self.assertTrue(self.recognize(segment(2.6, 3.2, -.25, .65))["text"])
        self.speech[74:80] = .46
        self.assertTrue(self.recognize(late)["text"])
        self.speech[74:80] = .10
        self.scores[5, 0] = .08
        self.assertTrue(self.recognize(late)["text"])

    def test_short_replies_and_audible_interruptions_survive(self):
        weak = segment(0, 2, -1.2, .63)
        self.audio[20000:29600] *= 2.5
        self.assertTrue(self.recognize(weak)["text"])
        self.audio[:] = .075
        self.speech[77:92] = .99
        self.assertTrue(self.recognize(weak)["text"])
        self.speech[:] = .8
        self.audio = self.audio[:2 * ko.RATE]
        self.assertTrue(self.recognize(weak)["text"])

    def test_missing_classifier_and_speech_without_a_song_are_preserved(self):
        weak = segment(0, 2, -1.2, .63)
        self.scores[:, 132] = .01
        self.assertTrue(self.recognize(weak)["text"])
        self.live.yamnet = None
        self.assertTrue(self.recognize(weak)["text"])


if __name__ == "__main__":
    unittest.main()
