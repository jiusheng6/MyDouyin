"""Offline tests. Set MYDOUYIN_YAMNET_TEST_MODEL to check the real CPU model."""
import os
from pathlib import Path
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
        self.live.speaker = None
        self.live.yamnet = None
        self.live.separator.enhance.return_value = np.full(ko.RATE, 0.05, dtype=np.float32)
        self.speech = patch.object(ko, "_speech", return_value=np.ones(32))
        self.vad = self.speech.start()
        self.addCleanup(self.speech.stop)
        self.raw = np.full(ko.RATE, 0.1, dtype=np.float32)

    def test_clear_onset_moves_only_first_timestamp_after_full_decode(self):
        audio = np.tile(self.raw, 3)
        self.vad.return_value = np.array([0.01] * 46 + [0.98] * 48)
        self.live.separator.enhance.return_value = audio.copy()
        second = segment("반가워요", end=3)
        second.start = 2.3
        self.live.model.transcribe.return_value = decode(segment("안녕하세요", end=2.2), second)
        out = self.live.recognize(audio, 0)
        self.assertEqual(out["text"], "안녕하세요 반가워요")
        self.assertEqual([(s["start"], s["end"]) for s in out["segments"]],
                         [(1.312, 2.2), (2.3, 3.0)])
        self.assertEqual(len(self.live.model.transcribe.call_args.args[0]), len(audio))
        self.vad.assert_called_once()

    def test_onset_preserves_soft_voice_short_gaps_and_uncertain_attacks(self):
        for levels in ([.02] * 15 + [.22] * 12 + [.99] * 20,
                       [.02] * 10 + [.99] * 20,
                       [.02] * 20 + [.99] * 3 + [.01] * 20,
                       [.02] * 20 + [.75] * 15,
                       [.02] * 32 + [.99] * 15):
            with self.subTest(levels=levels):
                first = dict(start=0.0, end=1.0)
                ko._align_first_start(first, np.array(levels))
                self.assertEqual(first["start"], 0.0)

    def test_song_bed_needs_both_music_and_an_independent_speech_onset(self):
        scores = np.zeros((4, 521))
        scores[0, 132], scores[2, 0] = .85, .45
        vad = np.array([.01] * 48 + [.98] * 22)
        vad[11:13] = .42
        first = dict(start=0, end=2.2)
        ko._align_first_start(first, vad, scores)
        self.assertEqual(first["start"], 1.376)
        self.assertIsNone(ko._music_onset(vad, scores, 1.5))
        vad[10:24] = .4
        self.assertIsNone(ko._music_onset(vad, scores, 2.2))
        scores[0, 0] = .42
        self.assertIsNone(ko._music_onset(vad, scores, 2.2))

    def test_rap_intro_needs_sustained_music_and_a_distinct_new_attack(self):
        scores = np.zeros((6, 521))
        scores[:3, 132], scores[3:, 0] = .94, .8
        vad = np.array([.4] * 46 + [.01] * 12 + [.98] * 20)
        self.assertEqual(ko._music_onset(vad, scores, 2.5), 58)
        vad[12] = .98
        self.assertIsNone(ko._music_onset(vad, scores, 2.5))
        vad[12], scores[1, 132] = .4, .23
        self.assertIsNone(ko._music_onset(vad, scores, 2.5))

    def test_song_caption_preserves_clear_signoffs_and_short_replies(self):
        stats = dict(yamnet_frames=5, speech_score=.18, music_score=.30)
        seg = dict(text="다음 영상에서 만나요.", no_speech_prob=.76)
        self.assertTrue(ko._stock_music_caption(seg, stats))
        self.assertFalse(ko._stock_music_caption(seg, {}))
        self.assertFalse(ko._stock_music_caption(seg, dict(stats, speech_score=.68)))
        self.assertFalse(ko._stock_music_caption(dict(seg, no_speech_prob=.19), stats))
        self.assertFalse(ko._stock_music_caption(dict(seg, text="감사합니다."), stats))

    def test_rap_cut_to_clear_voice_requires_independent_evidence(self):
        scores = np.zeros((8, 521))
        scores[:4, 132], scores[4, 0], scores[5:, 0] = .78, .25, .94
        speech = np.full(124, .98)
        first = dict(start=0., end=3.95)
        ko._align_first_start(first, speech, scores)
        self.assertAlmostEqual(first["start"], 2.72)
        # Never move into the next line or through a spoken lead-in.
        self.assertIsNone(ko._music_to_speech(speech, scores, 2.9))
        self.assertIsNone(ko._music_to_speech(speech * .4, scores, 3.95))
        scores[1, 0] = .23
        self.assertIsNone(ko._music_to_speech(speech, scores, 3.95))
        scores[1, 0], scores[6, 132] = 0, .6
        self.assertIsNone(ko._music_to_speech(speech, scores, 3.95))

    def test_gradual_start_after_silence_needs_clear_speech_and_no_music(self):
        scores = np.zeros((4, 521))
        scores[1, 0] = .94
        vad = np.r_[np.full(30, .02), np.full(6, .25), np.full(20, .82)]
        first = dict(start=0., end=1.75)
        ko._align_first_start(first, vad, scores)
        self.assertAlmostEqual(first["start"], .832)
        first["start"] = 0.
        scores[:, 132] = .75
        ko._align_first_start(first, vad, scores)
        self.assertEqual(first["start"], 0.)

    def test_dip_before_confirmed_onset(self):
        first = dict(start=0, end=2.0)
        scores = np.array([.01]*21 + [.4, .22] + [.04]*7 + [.97]*22)
        ko._align_first_start(first, scores)
        self.assertEqual(first["start"], .8)

    def test_isolated_music_spikes_do_not_anchor_the_line(self):
        first = dict(start=0.0, end=2.0)
        scores = np.array([.02] * 32 + [.98] * 30)
        scores[0:2] = .14
        scores[12] = .22
        ko._align_first_start(first, scores)
        self.assertEqual(first["start"], .864)

    def test_onset_respects_decoder_alignment_and_reading_time(self):
        speech = np.array([.01] * 40 + [.96] * 20)
        first = dict(start=0.02, end=1.5)
        ko._align_first_start(first, speech)
        self.assertEqual(first, dict(start=0.9, end=1.5))
        aligned = dict(start=0.65, end=1.9)
        ko._align_first_start(aligned, speech)
        self.assertEqual(aligned["start"], 0.65)

    def test_continuous_speech_aligns_history_but_embeds_only_current(self):
        words = [SimpleNamespace(start=0.2, end=1.3, word="우리"),
                 SimpleNamespace(start=1.48, end=2.65, word=" 가자")]
        self.live.model.transcribe.side_effect = [decode(segment("가요", -.72)),
                                                  decode(segment("우리 가자", words=words))]
        self.live.speaker = Mock()
        self.live.speaker.encode.return_value = ([1.] + [0.] * 191, .8)
        result = self.live.recognize(np.tile(self.raw, 5), 3 * ko.RATE)
        self.assertEqual(result["text"], "가자")
        self.assertEqual(result["segments"][0]["end"], 1.15)
        self.assertTrue(result["mylive"]["rolling"])
        self.assertEqual(len(self.live.model.transcribe.call_args.args[0]), ko.RATE * 7 // 2)
        self.assertEqual(len(self.live.speaker.encode.call_args.args[0]), 2 * ko.RATE)
        self.assertEqual(result["mylive"]["speaker_quality"], .8)
        self.live.model.transcribe.side_effect = [decode(segment("가자"))]
        self.live.speaker.encode.side_effect = RuntimeError()
        result = self.live.recognize(np.tile(self.raw, 5), 3 * ko.RATE)
        self.assertNotIn("speaker", result["mylive"])
        self.assertEqual(result["text"], "가자")

    def test_bad_alignment_keeps_first_pass(self):
        self.live.model.transcribe.side_effect = [decode(segment("맞아", -.7)), decode()]
        result = self.live.recognize(np.tile(self.raw, 4), 2 * ko.RATE)
        self.assertEqual(result["text"], "맞아")
        self.assertTrue(self.live.model.transcribe.call_args.kwargs["word_timestamps"])
        self.assertFalse(result["mylive"]["replaced"])

    def test_song_bed_rescues_only_isolated_short_interruption(self):
        self.live.yamnet = Mock()
        self.vad.return_value = np.array([0.] * 40 + [.98] * 20)
        scores = np.zeros((4, 521), dtype=np.float32)
        scores[:, 132] = .91
        self.live.yamnet.run.return_value = [scores]
        self.live.model.transcribe.return_value = decode(segment("여덟 개"))
        audio = np.tile(self.raw, 2)
        self.live.separator.enhance.return_value = audio * .7
        self.assertEqual(self.live.recognize(audio, 0)["text"], "여덟 개")
        self.live.separator.enhance.return_value = audio * .2
        self.assertFalse(self.live.recognize(audio, 0)["text"])
        self.assertEqual(self.live.model.transcribe.call_count, 1)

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

    def test_yamnet_rejects_music_or_song_before_enhancement_and_decode(self):
        self.live.yamnet = Mock()
        current = np.tile(self.raw, 2)
        audio = np.concatenate((self.raw * 2, current))
        scores = np.zeros((4, 521), dtype=np.float32)
        self.live.yamnet.run.return_value = [scores]
        for music, singing in ((0.92, 0.0), (0.67, 0.08)):
            scores[:, 132], scores[:, 24] = music, singing
            out = self.live.recognize(audio, ko.RATE)
            self.assertEqual(out["text"], "")
            self.assertEqual(out["segments"], [])
            self.assertTrue(out["mylive"]["music_filtered"])
            self.assertEqual(out["mylive"]["yamnet_frames"], 4)
            outputs, inputs = self.live.yamnet.run.call_args.args
            self.assertEqual(outputs, ["output_0"])
            np.testing.assert_array_equal(inputs["waveform"], current)
        self.live.model.transcribe.assert_not_called()
        self.live.separator.enhance.assert_not_called()

    def test_yamnet_preserves_brief_speech_over_song_and_ambiguous_audio(self):
        self.live.yamnet = Mock()
        self.live.model.transcribe.return_value = decode(segment("맞아"))
        scores = np.zeros((4, 521), dtype=np.float32)
        self.live.yamnet.run.return_value = [scores]
        for index in (0, 2, 3, 12):
            scores.fill(0)
            scores[:, 132], scores[:, 24] = 0.99, 0.6
            scores[-1, index] = 0.031  # one short reply, very low mean
            out = self.live.recognize(np.tile(self.raw, 2), 0)
            self.assertEqual(out["text"], "맞아")
            self.assertFalse(out["mylive"]["music_filtered"])
        scores.fill(0)
        scores[:, 132], scores[0, 24] = 0.67, 0.4
        self.assertFalse(ko._music_only(scores))  # only one singing frame
        scores[:, 132], scores[:, 24] = 0.1, 0.1
        self.assertFalse(ko._music_only(scores))

    def test_singing_over_speech_blends_only_when_voice_survives(self):
        self.live.yamnet = Mock()
        scores = np.zeros((4, 521))
        scores[:, 132], scores[1, 0] = .70, .36
        self.live.yamnet.run.return_value = [scores]
        self.live.model.transcribe.return_value = decode(segment("안녕"))
        raw = np.tile(self.raw, 2)
        for ratio, expected in ((.6, .74), (.02, 1.0)):
            self.live.separator.enhance.return_value = raw * ratio
            out = self.live.recognize(raw, 0)
            self.assertEqual(out["text"], "안녕")
            self.assertEqual(out["mylive"]["enhanced"], expected < 1)
            np.testing.assert_allclose(self.live.model.transcribe.call_args.args[0], raw * expected, atol=1e-6)
        scores[:, 132] = 0
        self.live.separator.enhance.reset_mock()
        self.live.recognize(raw, 0)
        self.live.separator.enhance.assert_not_called()

    def test_yamnet_short_audio_and_inference_failures_keep_original_path(self):
        self.live.yamnet = Mock()
        self.live.model.transcribe.return_value = decode(segment("아"))
        out = self.live.recognize(self.raw, 0)
        self.assertEqual(out["text"], "아")
        self.live.yamnet.run.assert_not_called()
        self.live.yamnet.run.side_effect = [
            RuntimeError(), [np.full((4, 521), np.nan)], [np.zeros((4, 527))]]
        for _ in range(3):
            out = self.live.recognize(np.tile(self.raw, 2), 0)
            self.assertEqual(out["text"], "아")
            self.assertTrue(out["mylive"]["yamnet_failed"])
            self.assertFalse(out["mylive"]["music_filtered"])

    def test_yamnet_missing_or_wrong_model_does_not_disable_korean(self):
        path = Mock(spec=Path)
        path.is_file.return_value = False
        self.assertIsNone(ko._load_yamnet(path))
        path.read_bytes.assert_not_called()
        path.is_file.return_value = True
        path.read_bytes.return_value = b"not YAMNet"
        with self.assertRaisesRegex(ValueError, "SHA-256"):
            ko._load_yamnet(path)
        with patch.object(ko.importlib.util, "module_from_spec", return_value=Mock()), \
                patch.object(ko.importlib.util, "spec_from_file_location", return_value=Mock()), \
                patch.object(ko, "_load_yamnet", side_effect=ValueError("SHA-256")), \
                self.assertLogs("uvicorn.error", level="WARNING"):
            live = ko.KoreanLive(self.live.model, Path("."))
        self.live.model.transcribe.return_value = decode(segment("지금"))
        self.assertEqual(live.recognize(np.tile(self.raw, 2), 0)["text"], "지금")

    @unittest.skipUnless(os.environ.get("MYDOUYIN_YAMNET_TEST_MODEL"), "no local model")
    def test_real_yamnet_cpu_frames_and_silence(self):
        session = ko._load_yamnet(Path(os.environ["MYDOUYIN_YAMNET_TEST_MODEL"]))
        self.assertEqual(session.get_providers(), ["CPUExecutionProvider"])
        for length, frames in ((ko._YAMNET_TWO_FRAMES, 2), (2 * ko.RATE, 4)):
            scores = session.run(["output_0"], {"waveform": np.zeros(length, np.float32)})[0]
            self.assertEqual(scores.shape, (frames, 521))
            self.assertFalse(ko._music_only(scores))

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

    def test_vad_recovers_continuation_only_across_a_live_cut(self):
        self.live.yamnet = Mock()
        scores = np.zeros((4, 521))
        scores[:, 132] = .08
        self.live.yamnet.run.return_value = [scores]
        self.live.model.transcribe.return_value = decode(segment("그렇죠"))
        raw = np.tile(self.raw, 3)
        # One second is not an integral number of 32 ms frames.
        self.vad.side_effect = [np.full(63, .18), np.ones(31 + 63), np.ones(32)]
        out = self.live.recognize(raw, ko.RATE)
        self.assertEqual(out["text"], "그렇죠")
        self.assertTrue(out["mylive"]["continued"])
        self.assertEqual(len(self.vad.call_args_list[1].args[0]), 2*ko.RATE + 31*512)
        self.assertEqual(len(self.live.model.transcribe.call_args.args[0]), 2*ko.RATE + 1600)
        for joined in (np.r_[np.ones(31), np.zeros(63)],
                       np.r_[np.zeros(31), np.ones(63)]):
            self.vad.side_effect = [np.full(63, .18), joined]
            self.assertFalse(self.live.recognize(raw, ko.RATE)["text"])
        scores[:, 132] = .50
        self.vad.side_effect = [np.full(63, .18)]
        self.assertFalse(self.live.recognize(raw, ko.RATE)["text"])

    def test_clean_voice_can_override_silence_only_for_strong_decodes(self):
        raw = self.setup_mix(music=.001, speech=.99)
        part = segment("내일 봐요", -.25)
        part.no_speech_prob = .86
        self.live.model.transcribe.return_value = decode(part)
        self.assertEqual(self.live.recognize(raw, 0)["text"], "내일 봐요")
        for attr, bad in (("no_speech_prob", .98), ("avg_logprob", -.60),
                          ("compression_ratio", 2.)):
            with patch.object(part, attr, bad):
                self.assertFalse(ko._decode(self.live.model, raw, 0, 1, clear_speech=True))
        self.assertFalse(ko._decode(self.live.model, raw, 0, 1))
        self.vad.return_value = np.r_[np.ones(16), np.zeros(16)]
        self.assertFalse(self.live.recognize(raw, 0)["text"])

    def test_beam_is_wider_only_for_sustained_clean_voice_without_history(self):
        raw = self.setup_mix(music=.001, speech=.99)
        for left, vad, beam in ((0, np.ones(63), 3),
                                (ko.RATE, np.ones(63), 1),
                                (0, np.r_[np.ones(56), np.zeros(7)], 1),
                                (0, np.r_[np.zeros(15), np.ones(48)], 1)):
            self.vad.return_value = vad
            self.live.recognize(np.r_[raw[:left], raw], left)
            self.assertEqual(self.live.model.transcribe.call_args.kwargs["beam_size"], beam)
        self.assertEqual(self.live.model.transcribe.call_count, 4)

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

    def setup_mix(self, frames=4, music=.20, speech=.88):
        self.live.mdx = Mock(failed=False)
        self.live.mdx.ready.is_set.return_value = True
        self.live.yamnet = Mock()
        scores = np.zeros((frames, 521), dtype=np.float32)
        scores[:, 132], scores[:, 0] = music, speech
        self.live.yamnet.run.return_value = [scores]
        self.live.model.transcribe.return_value = decode(segment("지금"))
        return np.tile(self.raw, 2)

    def test_mdx_retains_mix_and_edge_but_excludes_older_history(self):
        raw = self.setup_mix()
        left = ko.RATE // 2
        primary = raw[left - ko.RATE // 10:]
        self.live.mdx.separate.return_value = primary * .50
        out = self.live.recognize(raw, left)
        self.assertTrue(out["mylive"]["mdx_used"])
        self.live.separator.enhance.assert_not_called()
        np.testing.assert_array_equal(self.live.mdx.separate.call_args.args[0], primary)
        np.testing.assert_allclose(self.live.model.transcribe.call_args.args[0], primary * .65, atol=1e-6)
        self.assertEqual(out["segments"][0]["end"], .9)

    def test_mdx_short_reply_with_padded_yamnet_frame(self):
        for length, frames in ((15600, 1), (15601, 2), (23279, 2)):
            raw = self.setup_mix(frames=frames)[:length]
            self.live.mdx.separate.return_value = raw
            out = self.live.recognize(raw, 0)
            self.assertEqual(out["mylive"]["yamnet_frames"], frames)
            self.assertTrue(out["mylive"]["mdx_used"])
            self.assertFalse(out["mylive"]["music_filtered"])

    def test_clear_speech_and_songs_skip_mdx(self):
        raw = self.setup_mix(music=.01)
        self.vad.return_value = np.r_[np.ones(12), np.zeros(50)]
        out = self.live.recognize(raw, 0)
        self.assertEqual(out["text"], "지금")
        self.live.mdx.separate.assert_not_called()
        self.live.separator.enhance.assert_not_called()
        self.vad.return_value = np.ones(62)
        raw = self.setup_mix(music=.95, speech=.005)
        self.assertTrue(self.live.recognize(raw, 0)["mylive"]["music_filtered"])
        self.live.mdx.separate.assert_not_called()

    def test_invalid_or_unavailable_mdx_keeps_raw_speech(self):
        raw = self.setup_mix()
        for result in (None, raw * .001, raw * 3, raw[:-1], raw * np.nan, OSError()):
            self.live.mdx.separate.side_effect = [result]
            out = self.live.recognize(raw, 0)
            self.assertFalse(out["mylive"].get("mdx_used"))
            np.testing.assert_array_equal(self.live.model.transcribe.call_args.args[0], raw)
            self.assertEqual(out["text"], "지금")

    def test_uncertain_mdx_transcript_can_recover_from_original_audio(self):
        raw = self.setup_mix()
        self.live.mdx.separate.return_value = raw * .75
        self.live.model.transcribe.side_effect = [decode(segment("다시", -.73)), decode(segment("같이"))]
        out = self.live.recognize(raw, 0)
        self.assertTrue(out["mylive"]["replaced"])
        self.assertEqual(out["text"], "같이")
        self.assertEqual(self.live.model.transcribe.call_count, 2)
        np.testing.assert_array_equal(self.live.model.transcribe.call_args.args[0], raw)

    def test_busy_decoder_skips_retry(self):
        self.live.model.transcribe.return_value = decode(segment("안녕", -0.9))
        with patch.object(ko.time, "monotonic", side_effect=[0, 0.61]):
            out = self.live.recognize(self.raw, 0)
        self.assertFalse(out["mylive"]["retry"])
        self.live.model.transcribe.assert_called_once()


if __name__ == "__main__":
    unittest.main()
