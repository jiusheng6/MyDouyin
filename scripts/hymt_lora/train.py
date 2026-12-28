"""Train a Korean live-subtitle LoRA offline from explicitly supplied JSONL files."""
import argparse
import ctypes
import json
import math
import os
from pathlib import Path
import random
import re
import subprocess
import tempfile
import time

from local_runtime import MODEL_SHA256, digest, make_prompts, token_pairs, tokenizer, verified_model


def local_path(raw):
    if raw.startswith(('//', '\\\\')):
        raise argparse.ArgumentTypeError('Use a local disk path')
    path = Path(raw).resolve()
    if os.name == 'nt' and ctypes.windll.kernel32.GetDriveTypeW(path.anchor) != 3:
        raise argparse.ArgumentTypeError('Use a fixed local disk')
    return path


def parse_args(argv=None):
    parser = argparse.ArgumentParser(description=__doc__, allow_abbrev=False)
    parser.add_argument('--runtime', required=True, type=local_path, help='Trusted llama-server and Hy-MT3 directory')
    parser.add_argument('--train', required=True, type=local_path, help='UTF-8 JSONL training pool')
    parser.add_argument('--prior', type=local_path, help='Optional JSONL used for fitting only')
    parser.add_argument('--out', required=True, type=local_path, help='New .gguf file (also writes .json)')
    parser.add_argument('--epochs', type=int, default=4)
    parser.add_argument('--batch', type=int, default=4)
    parser.add_argument('--layers', type=int, default=8)
    parser.add_argument('--lr', type=float, default=0.00025)
    parser.add_argument('--seed', type=int, default=20261217)
    args = parser.parse_args(argv)
    if args.out.suffix.lower() != '.gguf':
        parser.error('--out must end in .gguf')
    if args.out.exists() or args.out.with_suffix('.json').exists():
        parser.error('Output already exists. Choose a new --out name.')
    if args.epochs < 1 or args.batch < 1 or not 1 <= args.layers <= 32:
        parser.error('Use positive --epochs, --batch and 1 to 32 --layers')
    if not math.isfinite(args.lr) or args.lr <= 0 or not 0 <= args.seed < 2**63:
        parser.error('Use a positive finite --lr and a nonnegative 63-bit --seed')
    return args


def read_rows(path):
    def valid(s):
        return isinstance(s, str) and s.strip() and not re.search(r'<\||[〖〗\r\n\x00]', s)

    with path.open(encoding='utf-8-sig') as stream:
        for i, line in enumerate(stream, 1):
            if not line.strip():
                continue
            label = f'{path.name}:{i}'
            try:
                row = json.loads(line)
            except json.JSONDecodeError:
                raise ValueError(f'{label} invalid JSON') from None
            if not isinstance(row, dict) or not all(valid(row.get(k)) for k in ('ko', 'zh')):
                raise ValueError(f'{label} expected ko and zh text')
            history = row.get('history', [])
            if not isinstance(history, list) or not all(map(valid, history)):
                raise ValueError(f'{label} invalid history')
            panda = row.get('panda_live', False)
            if not isinstance(panda, bool):
                raise ValueError(f'{label} expected a boolean panda_live')
            yield dict(ko=row['ko'].strip(), zh=row['zh'].strip(), history=history, panda_live=panda)


def dataset(args, rng):
    prior = list(read_rows(args.prior)) if args.prior else []
    pool = list(read_rows(args.train))
    rows = prior + pool
    if len(pool) < 2:
        raise ValueError('--train requires at least two distinct samples')
    if len({r['ko'] for r in rows}) != len(rows):
        raise ValueError('Duplicate Korean source across input rows')
    # Never load an external evaluation set for model selection.
    ndev = min(len(pool) - 1, 32, max(4, len(pool) // 8))
    dev = sorted(rng.sample(range(len(prior), len(rows)), ndev))
    fit = [i for i in range(len(rows)) if i not in dev]
    return rows, fit, dev


def measure(base, blocks, data, supervised):
    nll, ncorrect, count = 0., 0, 0
    for batch in data:
        loss, correct, size = supervised(base, blocks, batch, False)
        nll += loss.item() * size
        ncorrect += correct
        count += size
    return {'nll': round(nll / count, 6), 'tokens': count,
            'teacher_forced_accuracy': round(ncorrect / count, 6)}


def fit_model(args, model, pairs, fit, dev, rng, target, manifest):
    import torch
    from hunyuan import (ALPHA, Base, Block, DEVICE, RANK, batches, export,
                         frozen_prefix, gpu_stats, supervised)

    if not torch.cuda.is_available() or not torch.cuda.is_bf16_supported():
        raise ValueError('A CUDA GPU with BF16 support is required')
    torch.manual_seed(args.seed)
    torch.cuda.set_per_process_memory_fraction(0.25, device=DEVICE)
    torch.set_num_threads(4)
    manifest.update(torch_version=str(torch.__version__), cuda=torch.version.cuda,
                    device=torch.cuda.get_device_name(), rank=RANK, alpha=ALPHA, epochs=[])
    fit_batches = list(batches(pairs, fit, args.batch))
    dev_batches = list(batches(pairs, dev, args.batch))
    base = Base(model)
    depth = 32 - args.layers
    data = frozen_prefix(base, depth, fit_batches + dev_batches)
    fit_data, dev_data = data[:len(fit_batches)], data[len(fit_batches):]
    blocks = [Block(base, i, True) for i in range(depth, 32)]
    params = [p for b in blocks for pair in b.adapters.values() for p in pair]
    manifest['trainable'] = sum(p.numel() for p in params)
    evaluate = torch.no_grad()(measure)
    initial = evaluate(base, blocks, dev_data, supervised)
    manifest['base_dev'] = initial
    print('base dev', initial, 'params', manifest['trainable'], gpu_stats())
    if initial['nll'] > 6 or not math.isfinite(initial['nll']):
        raise RuntimeError('Unexpectedly weak base model. Check template and architecture.')
    optim = torch.optim.AdamW(params, lr=args.lr, betas=(0.9, 0.98), weight_decay=0.01, fused=True)
    best = math.inf
    total = args.epochs * len(fit_data)
    step = 0
    for epoch in range(args.epochs):
        rng.shuffle(fit_data)
        nll, ncorrect, tokens = 0., 0, 0
        for batch in fit_data:
            step += 1
            warm = max(1, int(0.06 * total))
            rate = min(step / warm, 1.0) * (0.4 + 0.6 * (1 + math.cos(math.pi*step/total))/2)
            optim.param_groups[0]['lr'] = args.lr * rate
            optim.zero_grad(set_to_none=True)
            loss, correct, n = supervised(base, blocks, batch, True)
            loss.backward()
            torch.nn.utils.clip_grad_norm_(params, 1., error_if_nonfinite=True)
            optim.step()
            nll += loss.item() * n
            ncorrect += correct
            tokens += n
        dev_metrics = evaluate(base, blocks, dev_data, supervised)
        if not math.isfinite(dev_metrics['nll']):
            raise RuntimeError('Non-finite development loss')
        metrics = dict(epoch=epoch + 1, fit_nll=round(nll/tokens, 6), tokens=tokens,
                       fit_accuracy=round(ncorrect/tokens, 6), dev=dev_metrics)
        manifest['epochs'].append(metrics)
        print(metrics, gpu_stats())
        if dev_metrics['nll'] < best:
            best = dev_metrics['nll']
            manifest['selected_epoch'] = epoch + 1
            export(target, blocks)
    manifest.update(gpu_stats())


def run(args):
    started = time.monotonic()
    rng = random.Random(args.seed)
    rows, fit, dev = dataset(args, rng)
    model = verified_model(args.runtime)
    inputs = ([args.prior] if args.prior else []) + [args.train]
    manifest = dict(model_sha256=MODEL_SHA256, n_fit=len(fit), n_dev=len(dev), dev_indices=dev,
                    train_sources=[dict(file=p.name, sha256=digest(p)) for p in inputs],
                    settings={k: v for k, v in vars(args).items() if isinstance(v, (int, float))})
    print('dataset', len(rows), 'fit', len(fit), 'dev', len(dev))
    args.out.parent.mkdir(parents=True, exist_ok=True)
    with tempfile.TemporaryDirectory(prefix='hymt-', dir=args.out.parent) as tmp:
        work = Path(tmp)
        prompts, manifest['prompt_sha256'] = make_prompts(rows, work)
        with tokenizer(model, work) as request:
            pairs = list(token_pairs(rows, prompts, request))
        target = work / 'best.gguf'
        fit_model(args, model, pairs, fit, dev, rng, target, manifest)
        manifest.update(seconds=round(time.monotonic() - started, 2), adapter_sha256=digest(target),
                        adapter_bytes=target.stat().st_size)
        report = target.with_suffix('.json')
        report.write_text(json.dumps(manifest, indent=2), encoding='utf-8')
        # Windows rename on the same drive fails if the destination already exists.
        target.rename(args.out)
        report.rename(args.out.with_suffix('.json'))
    print('selected epoch', manifest['selected_epoch'], 'time', manifest['seconds'], args.out)


if __name__ == '__main__':
    args = parse_args()
    if os.name != 'nt':
        raise SystemExit('This trainer requires the local Windows Hy-MT3 runtime.')
    try:
        run(args)
    except (ValueError, OSError, RuntimeError, ImportError, subprocess.SubprocessError) as exc:
        raise SystemExit(str(exc)) from exc
