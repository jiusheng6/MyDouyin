"""Build the application's actual prompt and tokenize via a private local process."""
from contextlib import closing, contextmanager
import hashlib
from http.client import HTTPConnection
import json
import os
from pathlib import Path
import secrets
import shutil
import socket
import subprocess
import time


HERE = Path(__file__).resolve().parent
AISUB = HERE.parents[1] / 'internal' / 'aisub'
PROMPT_SOURCES = (AISUB / 'hymt_korean.go', AISUB / 'hymt_spoken.go', AISUB / 'korean_broadcast.go')
# Match internal/aisub/hy_mt_model.go, tencent/Hy-MT3-7B-GGUF revision 4447cb3.
MODEL = 'Hy-MT3-7B-Q8_0.gguf'
MODEL_SHA256 = 'f116ef733c802630375183ba5f6c8f92506f2d354ed708f5b2b9efb7cf621849'
SERVER = 'llama-server.exe'
LOOPBACK = '127.0.0.1'
HIDDEN = getattr(subprocess, 'CREATE_NO_WINDOW', 0)


def digest(path):
    with path.open('rb') as stream:
        return hashlib.file_digest(stream, 'sha256').hexdigest()


def verified_model(runtime):
    server, model = runtime / SERVER, runtime / MODEL
    if not server.is_file() or not server.stat().st_size or server.resolve().parent != runtime:
        raise ValueError(f'Expected a trusted local {SERVER} in --runtime')
    if (not model.is_file() or model.resolve().parent != runtime
            or model.stat().st_size != 8725748608 or digest(model) != MODEL_SHA256):
        raise ValueError(f'Official {MODEL} size or SHA-256 mismatch')
    return model


def child_env(work):
    # Avoid inherited cloud credentials, proxies, Go settings and LLAMA_ARG_* overrides.
    env = {k: os.environ[k] for k in ('SYSTEMROOT', 'WINDIR', 'PATH', 'GOROOT', 'PATHEXT',
                                     'PROCESSOR_ARCHITECTURE', 'NUMBER_OF_PROCESSORS')
           if k in os.environ}
    for key in ('TMP', 'TEMP', 'HOME', 'USERPROFILE', 'APPDATA', 'LOCALAPPDATA'):
        env[key] = str(work)
    env.update(GOCACHE=str(work / 'go-cache'), GOPATH=str(work / 'go-path'), CGO_ENABLED='0',
               GOENV='off', GOWORK='off', GOPROXY='off', GOTOOLCHAIN='local', HF_HUB_OFFLINE='1')
    return env


def make_prompts(rows, work):
    go = shutil.which('go')
    if not go:
        raise ValueError('Local Go SDK required on PATH')
    # Build only the player's pure prompt code, without the desktop module or network.
    sources = (*PROMPT_SOURCES, HERE / 'prompt_main.go')
    fingerprint = hashlib.sha256()
    for source in sources:
        code = source.read_bytes().replace(b'\r\n', b'\n')
        if source in PROMPT_SOURCES:
            if not code.startswith(b'package aisub\n'):
                raise ValueError(f'Unexpected package in {source.name}')
            code = code.replace(b'package aisub', b'package main', 1)
        (work / source.name).write_bytes(code)
        fingerprint.update(source.name.encode() + b'\0' + code + b'\0')
    opts = dict(cwd=work, env=child_env(work), creationflags=HIDDEN, check=True, timeout=120)
    exe = work / 'prompt.exe'
    subprocess.run([go, 'build', '-trimpath', '-o', exe, *(s.name for s in sources)], **opts)
    data = ''.join(json.dumps({'ko': r['ko'], 'history': r.get('history', []),
                               'panda_live': r.get('panda_live', False)}) + '\n' for r in rows)
    result = subprocess.run([exe], input=data, stdout=subprocess.PIPE, encoding='utf-8', **opts)
    prompts = [json.loads(line) for line in result.stdout.split('\n') if line]
    if len(prompts) != len(rows):
        raise ValueError('Prompt count mismatch')
    return prompts, fingerprint.hexdigest()


@contextmanager
def tokenizer(model, work):
    with socket.socket() as sock:
        sock.bind((LOOPBACK, 0))
        port = sock.getsockname()[1]
    key = secrets.token_hex(24)
    auth = work / 'tokenizer.key'
    auth.write_text(key + '\n', encoding='ascii')
    alias = secrets.token_hex(16)
    args = [model.parent / SERVER, '--model', model, '--alias', alias,
            '--host', LOOPBACK, '--port', str(port), '--api-key-file', auth,
            '--offline', '--no-webui', '--no-slots', '--jinja', '--no-warmup',
            '--parallel', '1', '--ctx-size', '2048', '--gpu-layers', '0', '--device', 'none']
    proc = subprocess.Popen(args, env=child_env(work), cwd=work, creationflags=HIDDEN,
                            stdin=subprocess.DEVNULL, stdout=subprocess.DEVNULL,
                            stderr=subprocess.DEVNULL)
    try:
        # A direct HTTPConnection does not use proxies, redirects or netrc credentials.
        with closing(HTTPConnection(LOOPBACK, port, timeout=15)) as http:
            def request(path, body=None):
                headers = {'Authorization': 'Bearer ' + key, 'Content-Type': 'application/json'}
                payload = None if body is None else json.dumps(body).encode()
                http.request('GET' if body is None else 'POST', path, payload, headers)
                response = http.getresponse()
                raw = response.read()
                if response.status != 200:
                    if response.status == 503 and path == '/health':
                        return None
                    raise RuntimeError(f'Local tokenizer {path} HTTP {response.status}')
                return json.loads(raw)

            start = time.monotonic()
            while time.monotonic() - start < 90:
                if proc.poll() is not None:
                    raise RuntimeError(f'Local tokenizer exited with status {proc.returncode}')
                try:
                    if request('/health'):
                        break
                except OSError:
                    http.close()
                time.sleep(0.2)
            else:
                raise TimeoutError('Local tokenizer did not start')
            if [m['id'] for m in request('/v1/models')['data']] != [alias]:
                raise RuntimeError('Unexpected local tokenizer identity')
            yield request
    finally:
        if proc.poll() is None:
            proc.terminate()
        proc.wait(timeout=15)


def token_pairs(rows, prompts, request):
    for i, (row, prompt) in enumerate(zip(rows, prompts, strict=True), 1):
        messages = [{'role': 'user', 'content': prompt}]
        prefix = request('/apply-template', {'messages': messages})['prompt']
        if prefix != '<|startoftext|>' + prompt + '<|extra_0|>':
            raise ValueError('Unexpected Hy-MT3 chat template')
        ids = request('/tokenize', {'content': prefix, 'parse_special': True, 'add_special': False})['tokens']
        tgt = request('/tokenize', {'content': row['zh'], 'parse_special': False, 'add_special': False})['tokens']
        if not ids or ids[0] != 127958 or ids[-1] != 127962 or not tgt:
            raise ValueError(f'Unexpected tokenization at row {i}')
        if len(ids) + len(tgt) > 2048:
            raise ValueError(f'Row {i} exceeds the 2048 token training limit')
        yield ids, tgt + [127960]
