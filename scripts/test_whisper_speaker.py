"""Offline tests. Set MYDOUYIN_SPEAKER_TEST_MODEL to check the real CAM++ export."""
import json
import os
from pathlib import Path
import unittest
from unittest.mock import Mock, patch

import numpy as np

if __package__:
    from . import whisper_speaker as speaker
else:
    import whisper_speaker as speaker


class SpeakerEncoderTest(unittest.TestCase):
    def setUp(self):
        self.encoder = speaker.SpeakerEncoder.__new__(speaker.SpeakerEncoder)
        self.encoder._session = Mock()
        self.audio = np.random.default_rng(42).normal(0, 0.06, 32000).astype(np.float32)
        self.speech = np.ones(63, dtype=np.float32)
        self.vectors = np.zeros((2, 192), dtype=np.float32)
        self.vectors[:, 0] = [2.0, 3.0]
        self.encoder._session.run.return_value = [self.vectors]

    def test_untrusted_model_rejected_before_loading(self):
        model = Mock(spec=Path)
        model.read_bytes.return_value = b"not CAM++"
        with patch.object(speaker.ort, "InferenceSession") as session:
            with self.assertRaisesRegex(ValueError, "SHA-256"):
                speaker.SpeakerEncoder(model)
            session.assert_not_called()

    def test_raw_features_and_output_are_normalized_and_do_not_edit_input(self):
        original = self.audio.copy()
        vector, weight = self.encoder.encode(self.audio, self.speech)
        np.testing.assert_array_equal(original, self.audio)
        outputs, inputs = self.encoder._session.run.call_args.args
        self.assertEqual(outputs, ["embedding"])
        self.assertEqual(inputs["x"].shape, (2, 98, 80))
        self.assertEqual(inputs["x"].dtype, np.float32)
        np.testing.assert_allclose(inputs["x"].mean(axis=1), 0, atol=1e-5)
        self.assertGreater(float(inputs["x"].std()), 0.1)
        self.assertEqual(len(vector), 192)
        self.assertAlmostEqual(float(np.linalg.norm(vector)), 1.0)
        self.assertEqual(weight, 1.0)
        json.dumps((vector, weight), allow_nan=False)

    def test_short_quiet_or_invalid_samples_do_not_reach_model(self):
        for audio in (self.audio[:10000], self.audio[None], self.audio.astype(np.int16),
                      self.audio * np.nan, np.zeros_like(self.audio), self.audio * 0.001):
            self.assertEqual(self.encoder.encode(audio), ([], 0.0))
        for vad in (self.speech[:15], self.speech * np.nan, self.speech * 2, self.speech * 0):
            self.assertEqual(self.encoder.encode(self.audio, vad), ([], 0.0))
        self.encoder._session.run.assert_not_called()

    def test_speaker_change_or_weak_evidence_does_not_get_high_weight(self):
        self.vectors[1, :2] = [0.0, 1.0]
        self.assertEqual(self.encoder.encode(self.audio, self.speech), ([], 0.0))
        self.vectors[1, :2] = [0.2, 1.0]
        self.assertLess(self.encoder.encode(self.audio, self.speech)[1], 0.5)
        self.vectors[1, :2] = [1.0, 0.0]
        self.speech[-31:] = 0
        self.assertEqual(self.encoder.encode(self.audio, self.speech), ([], 0.0))
        self.encoder._session.run.return_value = [self.vectors[:1]]
        self.assertEqual(self.encoder.encode(self.audio[:16000], self.speech[:32])[1], 0.5)

    def test_invalid_model_outputs_cannot_enter_history(self):
        for vectors in (self.vectors[:, :128], self.vectors * np.nan, self.vectors * 0):
            self.encoder._session.run.return_value = [vectors]
            self.assertEqual(self.encoder.encode(self.audio, self.speech), ([], 0.0))

    @unittest.skipUnless(os.environ.get("MYDOUYIN_SPEAKER_TEST_MODEL"), "no local model")
    def test_real_model_is_cpu_only_and_has_no_cross_request_history(self):
        encoder = speaker.SpeakerEncoder(Path(os.environ["MYDOUYIN_SPEAKER_TEST_MODEL"]))
        self.assertEqual(encoder._session.get_providers(), ["CPUExecutionProvider"])
        audio = np.tile(self.audio[:16000], 2)
        vector, weight = encoder.encode(audio, self.speech)
        self.assertEqual(len(vector), 192)
        self.assertAlmostEqual(float(np.linalg.norm(vector)), 1.0, places=6)
        self.assertEqual(weight, 1.0)
        encoder.encode(self.audio[::-1], self.speech)
        np.testing.assert_array_equal(vector, encoder.encode(audio, self.speech)[0])


if __name__ == "__main__":
    unittest.main()
