"""Small, inference-compatible Hy-MT3-7B trainer. Only adapter A/B matrices require gradients."""
import math

import gguf
import numpy as np
import torch
import torch.nn.functional as F


DTYPE = torch.bfloat16
DEVICE = 'cuda:0'
RANK, ALPHA = 8, 16.0


def gpu_stats():
    return dict(max_allocated_MiB=int(torch.cuda.max_memory_allocated() / 2**20),
                max_reserved_MiB=int(torch.cuda.max_memory_reserved() / 2**20))


class Base:
    def __init__(self, model):
        self.file = gguf.GGUFReader(str(model))
        self.tensors = {t.name: t for t in self.file.tensors}
        # train.py pins the complete official Q8_0 file by SHA-256 before loading.
        def info(field):
            return self.file.fields['hunyuan-dense.' + field].contents()

        self.eps = info('attention.layer_norm_rms_epsilon')
        base = info('rope.freq_base')
        index = torch.arange(64, device=DEVICE, dtype=torch.float32)
        theta = base ** (-index / 64)
        t = torch.outer(torch.arange(2048, device=DEVICE), theta)
        self.c, self.s = t.cos()[None, None], t.sin()[None, None]
        self.embedding = self.weight('token_embd.weight')
        self.output_norm = self.weight('output_norm.weight')

    def weight(self, name):
        t = self.tensors[name]
        # The GGUF mapping is read-only. Copy only the current tensor to CUDA.
        x = torch.from_numpy(np.array(t.data, copy=True)).to(DEVICE)
        if t.tensor_type == gguf.GGMLQuantizationType.F32:
            return x
        if t.tensor_type == gguf.GGMLQuantizationType.BF16:
            return x.view(torch.bfloat16)
        if t.tensor_type == gguf.GGMLQuantizationType.Q8_0:
            chunks = x.reshape(-1, 34)
            scale = chunks[:, :2].view(torch.float16)
            values = chunks[:, 2:].view(torch.int8)
            return (scale * values).to(DTYPE).reshape(x.shape[0], -1)
        raise ValueError((name, t.tensor_type))

    def rms(self, x, w):
        z = x.float()
        return (z * torch.rsqrt(z.square().mean(-1, keepdim=True) + self.eps) * w).to(DTYPE)

    def rotary(self, x):
        u, v = x.float().chunk(2, dim=-1)
        n = x.shape[2]
        c, s = self.c[:, :, :n], self.s[:, :, :n]
        return torch.cat((u*c - v*s, v*c + u*s), dim=-1)

    def final_logits(self, x):
        return F.linear(self.rms(x, self.output_norm), self.embedding).float()


class Block:
    NAMES = ('attn_k', 'attn_k_norm', 'attn_norm', 'attn_output', 'attn_q', 'attn_q_norm',
             'attn_v', 'ffn_down', 'ffn_gate', 'ffn_norm', 'ffn_up')

    def __init__(self, base, layer, train=False):
        self.base = base
        self.layer = layer
        self.weights = {k: base.weight(f'blk.{layer}.{k}.weight') for k in self.NAMES}
        self.adapters = {}
        self.training = False
        if train:
            for k in ('attn_q', 'attn_v', 'attn_output', 'ffn_down'):
                no, ni = self.weights[k].shape
                a = torch.empty(RANK, ni, dtype=torch.float32, device=DEVICE)
                torch.nn.init.kaiming_uniform_(a, a=math.sqrt(5))
                b = torch.zeros(no, RANK, dtype=torch.float32, device=DEVICE)
                self.adapters[k] = a.requires_grad_(), b.requires_grad_()

    def linear(self, name, x):
        z = F.linear(x, self.weights[name])
        if name not in self.adapters:
            return z
        a, b = self.adapters[name]
        x = F.dropout(x, p=0.05, training=self.training)
        delta = F.linear(F.linear(x, a.to(DTYPE)), b.to(DTYPE))
        return z + delta * (ALPHA / RANK)

    def __call__(self, x):
        bsz, length, dim = x.shape
        rms = self.base.rms
        z = rms(x, self.weights['attn_norm'])

        def head(name):
            return self.linear(name, z).view(bsz, length, -1, 128).transpose(1, 2)

        # Hy-MT3 applies QK RMS normalization *after* NEOX rotary embedding.
        q = rms(self.base.rotary(head('attn_q')), self.weights['attn_q_norm'])
        k = rms(self.base.rotary(head('attn_k')), self.weights['attn_k_norm'])
        v = head('attn_v')
        attn = F.scaled_dot_product_attention(q, k.repeat_interleave(4, 1),
                                             v.repeat_interleave(4, 1), is_causal=True)
        attn = attn.transpose(1, 2).reshape(bsz, length, dim)
        x = x + self.linear('attn_output', attn).float()
        z = rms(x, self.weights['ffn_norm'])
        h = F.silu(self.linear('ffn_gate', z)) * self.linear('ffn_up', z)
        return x + self.linear('ffn_down', h).float()


def export(path, blocks):
    w = gguf.GGUFWriter(str(path), 'hunyuan-dense')
    w.add_type('adapter')
    w.add_name('Hy-MT3 Korean live subtitles ko-zh r8')
    w.add_string('adapter.type', 'lora')
    w.add_float32('adapter.lora.alpha', ALPHA)
    for block in blocks:
        for key, (a, b) in block.adapters.items():
            prefix = f'blk.{block.layer}.{key}.weight'
            if not (torch.isfinite(a.half()).all() and torch.isfinite(b.half()).all()
                    and b.detach().half().count_nonzero()):
                raise ValueError(f'Invalid adapter weights for {prefix}')
            w.add_tensor(prefix + '.lora_a', a.detach().half().cpu().numpy())
            w.add_tensor(prefix + '.lora_b', b.detach().half().cpu().numpy())
    w.write_header_to_file()
    w.write_kv_data_to_file()
    w.write_tensors_to_file()
    w.close()


def batches(pairs, indices, bsz):
    """Right padding never influences non-padding tokens under causal attention."""
    ranked = sorted(indices, key=lambda i: sum(map(len, pairs[i])))
    for start in range(0, len(ranked), bsz):
        chunk = ranked[start:start + bsz]
        width = max(sum(map(len, pairs[i])) - 1 for i in chunk)
        width = ((width + 7) // 8) * 8
        ids = torch.full((len(chunk), width), 127961, dtype=torch.long)
        selected = []
        labels = []
        for slot, i in enumerate(chunk):
            src, tgt = pairs[i]
            text = src + tgt[:-1]
            ids[slot, :len(text)] = torch.tensor(text)
            selected.extend(range(slot * width + len(src) - 1, slot * width + len(text)))
            labels.extend(tgt)
        yield ids, torch.tensor(selected, device=DEVICE), torch.tensor(labels, device=DEVICE)


@torch.no_grad()
def frozen_prefix(base, depth, groups):
    # Keep intermediate batches in host RAM and stream the frozen layers once.
    cache = [F.embedding(ids.to(DEVICE), base.embedding).float().cpu() for ids, _, _ in groups]
    for i in range(depth):
        block = Block(base, i)
        for j, states in enumerate(cache):
            cache[j] = block(states.to(DEVICE)).cpu()
        del block
        if (i + 1) % 8 == 0:
            print('frozen layers', i + 1, gpu_stats())
    torch.cuda.empty_cache()
    return [(x, selected, labels) for x, (_, selected, labels) in zip(cache, groups)]


def supervised(base, blocks, batch, train):
    x, select, labels = batch
    x = x.to(DEVICE)
    for block in blocks:
        block.training = train
        x = block(x)
    hidden = x.flatten(0, 1).index_select(0, select)
    logits = base.final_logits(hidden)
    loss = F.cross_entropy(logits, labels)
    return loss, (logits.argmax(dim=-1) == labels).sum().item(), labels.numel()
