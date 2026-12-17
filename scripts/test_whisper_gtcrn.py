"""Set MYDOUYIN_GTCRN_TEST_MODEL to also exercise the real offline weights."""

import os
from pathlib import Path
import unittest
from unittest.mock import Mock

import numpy as np

if __package__:
    from .whisper_gtcrn import SpeechSeparator
else:
    from whisper_gtcrn import SpeechSeparator


class SpeechSeparatorTests(unittest.TestCase):
    def setUp(self):
        self.separator = SpeechSeparator.__new__(SpeechSeparator)
        self.separator._session = Mock()

    def test_bad_weights_rejected_before_loading(self):
        model = Mock(spec=Path)
        model.read_bytes.return_value = b"not a GTCRN model"
        with self.assertRaisesRegex(ValueError, "SHA-256"):
            SpeechSeparator(model)

    def test_identity_preserves_alignment_edges_and_resets_state(self):
        def identity(_, inputs):
            nonlocal frame_index
            self.assertEqual(inputs["mix"].shape, (1, 257, 1, 2))
            self.assertEqual(inputs["mix"].dtype, np.float32)
            self.assertEqual(inputs["conv_cache"].flat[0], frame_index)
            frame_index += 1
            return (inputs["mix"], np.array([frame_index]), inputs["tra_cache"],
                    inputs["inter_cache"])

        self.separator._session.run.side_effect = identity
        rng = np.random.default_rng(0)
        for length in (0, 1, 255, 256, 257, 16000, 32011):
            frame_index = 0
            original = rng.uniform(-1, 1, length).astype(np.float32)
            result = self.separator.enhance(original.copy())
            self.assertEqual(result.dtype, np.float32)
            np.testing.assert_allclose(result, original, atol=1e-6)

    def test_invalid_input_and_model_output(self):
        for audio in (np.zeros((2, 32), np.float32), np.zeros(32, np.int16),
                      np.array([np.nan], np.float32)):
            with self.assertRaises(ValueError):
                self.separator.enhance(audio)
        self.separator._session.run.assert_not_called()
        self.separator._session.run.return_value = (
            np.full((1, 257, 1, 2), np.nan, np.float32), None, None, None
        )
        with self.assertRaises(FloatingPointError):
            self.separator.enhance(np.zeros(150, np.float32))

    @unittest.skipUnless(os.environ.get("MYDOUYIN_GTCRN_TEST_MODEL"), "no local model")
    def test_real_model_is_cpu_only_and_independent_between_calls(self):
        separator = SpeechSeparator(Path(os.environ["MYDOUYIN_GTCRN_TEST_MODEL"]))
        self.assertEqual(separator._session.get_providers(), ["CPUExecutionProvider"])
        audio = np.random.default_rng(42).uniform(-0.1, 0.1, 16001).astype(np.float32)
        first = separator.enhance(audio)
        self.assertEqual(first.shape, audio.shape)
        self.assertEqual(first.dtype, np.float32)
        self.assertTrue(np.isfinite(first).all())
        self.assertFalse(np.array_equal(first, audio))
        separator.enhance(audio[::-1])
        np.testing.assert_array_equal(first, separator.enhance(audio))


if __name__ == "__main__":
    unittest.main()
