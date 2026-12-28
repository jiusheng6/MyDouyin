"""Standard-library checks. The prompt integration test runs when Go is on PATH."""
from contextlib import redirect_stderr
import io
import json
import os
from pathlib import Path
import random
import shutil
import tempfile
import unittest
from unittest.mock import patch

from local_runtime import MODEL, SERVER, child_env, make_prompts, token_pairs, verified_model
from train import dataset, parse_args, read_rows


class TrainTests(unittest.TestCase):
    def setUp(self):
        temp = tempfile.TemporaryDirectory()
        self.addCleanup(temp.cleanup)
        self.root = Path(temp.name).resolve()
        self.train = self.root / 'train.jsonl'
        self.out = self.root / 'adapter.gguf'
        self.argv = ['--runtime', str(self.root), '--train', str(self.train), '--out', str(self.out)]

    def test_cli(self):
        self.assertIsNone(parse_args(self.argv).prior)
        for bad in [[], self.argv[:-2], self.argv[:-1] + ['bad.bin'],
                    self.argv + ['--epochs', '0'], self.argv + ['--layers', '33'],
                    self.argv + ['--batch', '-1'], self.argv + ['--lr', 'nan'],
                    self.argv + ['--runtime', r'\\server\share']]:
            with self.subTest(argv=bad), redirect_stderr(io.StringIO()), self.assertRaises(SystemExit):
                parse_args(bad)

    def test_do_not_replace_existing_outputs(self):
        for path in (self.out, self.out.with_suffix('.json')):
            path.touch()
            with redirect_stderr(io.StringIO()), self.assertRaises(SystemExit):
                parse_args(self.argv)
            path.unlink()

    def test_format(self):
        self.train.write_text('\n{"ko":" 가 ","zh":"甲","history":["나"]}\n', encoding='utf-8-sig')
        self.assertEqual(list(read_rows(self.train)), [{'ko': '가', 'zh': '甲', 'history': ['나'], 'panda_live': False}])
        for bad in ('{', '[]', '{}', '{"ko":"","zh":"甲"}', '{"ko":"가","zh":null}',
                    '{"ko":"가","zh":"<|eos|>"}', '{"ko":"가","zh":"甲","history":"나"}'):
            self.train.write_text(bad, encoding='utf-8')
            with self.subTest(row=bad), self.assertRaises(ValueError):
                list(read_rows(self.train))

    def test_platform_flag_is_explicit(self):
        self.train.write_text('{"ko":"방송","zh":"直播","panda_live":"false"}', encoding='utf-8')
        with self.assertRaisesRegex(ValueError, 'panda_live'):
            list(read_rows(self.train))

    @unittest.skipUnless(shutil.which('go'), 'Go SDK required for real prompt generation')
    def test_live_prompts(self):
        rows = [
            {'ko': '스물두 표 차이로 이겼다.', 'zh': '赢了二十二票。'},
            {'ko': '떠나잡고 싶습니다', 'zh': '想要追上。', 'history': ['점수 차이가 커요'], 'panda_live': True},
            {'ko': '엑셀 방송을 하면서', 'zh': '在做直播时'},
        ]
        self.train.write_text(''.join(json.dumps(row) + '\n' for row in rows), encoding='utf-8')
        prompts, digest = make_prompts(list(read_rows(self.train)), self.root)
        self.assertRegex(digest, r'^[0-9a-f]{64}$')
        self.assertIn('22표 차이로 이겼다.', prompts[0])
        self.assertIn('前文：점수 차이가 커요', prompts[1])
        self.assertTrue(prompts[1].endswith('따라잡고 싶습니다'))
        self.assertTrue(prompts[2].endswith('엑셀 방송을 하면서'))

    def test_prior_stays_in_fit_and_split_is_repeatable(self):
        prior = self.root / 'prior.jsonl'
        prior.write_text('{"ko":"가","zh":"甲"}\n', encoding='utf-8')
        self.train.write_text('\n'.join(json.dumps(dict(ko=f'가{i}', zh='甲')) for i in range(24)))
        args = parse_args(self.argv + ['--prior', str(prior)])
        result = dataset(args, random.Random(args.seed))
        self.assertEqual(result, dataset(args, random.Random(args.seed)))
        _, fit, dev = result
        self.assertIn(0, fit)
        self.assertTrue(dev)
        self.assertEqual(sorted(fit + dev), list(range(25)))
        with self.train.open('a', encoding='utf-8') as stream:
            stream.write('\n{"ko":"가","zh":"乙"}\n')
        with self.assertRaisesRegex(ValueError, 'Duplicate'):
            dataset(args, random.Random(args.seed))

    def test_small_pool(self):
        args = parse_args(self.argv)
        self.train.write_text('{"ko":"가","zh":"甲"}', encoding='utf-8')
        with self.assertRaisesRegex(ValueError, 'at least two'):
            dataset(args, random.Random(args.seed))
        with self.train.open('a', encoding='utf-8') as stream:
            stream.write('\n{"ko":"나","zh":"乙"}')
        _, fit, dev = dataset(args, random.Random(args.seed))
        self.assertEqual((len(fit), len(dev)), (1, 1))

    def test_model_size(self):
        (self.root / SERVER).write_bytes(b'x')
        (self.root / MODEL).write_bytes(b'x')
        with self.assertRaisesRegex(ValueError, 'SHA-256'):
            verified_model(self.root)

    def test_child_environment(self):
        blocked = {'HTTPS_PROXY', 'LLAMA_ARG_HOST', 'HF_TOKEN', 'OPENAI_API_KEY', 'GOFLAGS'}
        with patch.dict(os.environ, dict.fromkeys(blocked, 'ignore')):
            env = child_env(self.root)
        self.assertTrue(blocked.isdisjoint(env))
        self.assertEqual(env['GOPROXY'], 'off')
        self.assertEqual(env['TMP'], str(self.root))

    def test_template_and_eos(self):
        def fake(path, payload):
            if path == '/apply-template':
                return {'prompt': '<|startoftext|>x<|extra_0|>'}
            self.assertEqual(path, '/tokenize')
            self.assertFalse(payload['add_special'])
            return {'tokens': [127958, 7, 127962] if payload['parse_special'] else [8]}

        rows = [{'zh': '甲'}]
        self.assertEqual(list(token_pairs(rows, ['x'], fake)), [([127958, 7, 127962], [8, 127960])])
        with self.assertRaisesRegex(ValueError, 'template'):
            list(token_pairs(rows, ['wrong'], fake))


if __name__ == '__main__':
    unittest.main()
