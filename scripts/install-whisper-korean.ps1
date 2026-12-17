#requires -Version 7.2
# Run once while Whisper Live is idle. The service only reloads on its next start.
# Optional -YamnetModelPath accepts a local Google YAMNet ONNX export (Apache-2.0).
# https://huggingface.co/zeropointnine/yamnet-onnx/resolve/ac2ca3bd45d12ec1f19f1144205ea529b4e9dedf/yamnet.onnx
# Optional -SpeakerModelPath accepts a local 3D-Speaker CAM++ export (Apache-2.0).
# https://github.com/k2-fsa/sherpa-onnx/releases/download/speaker-recongition-models/3dspeaker_speech_campplus_sv_zh_en_16k-common_advanced.onnx
# Optional -MdxModelPath accepts UVR-MDX-NET-Inst_HQ_3.onnx. Install DirectML
# separately in the service's mdx-runtime folder (see whisper-mdx.md).
[CmdletBinding()]
param(
    [Parameter(Mandatory)][string]$Directory,
    [string]$ModelPath,
    [string]$YamnetModelPath,
    [string]$SpeakerModelPath,
    [string]$MdxModelPath
)
Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $false
$root = (Get-Item -LiteralPath $Directory).FullName
$server = Join-Path $root 'server.py'
$weights = 'models/gtcrn_simple.onnx'
$sha = 'B4718DF6228E7BDF1A8A435CF98F838636EB2FD331ACABF86BA87C5192EBCB87'
$yamnetWeights = 'models/yamnet.onnx'
$yamnetSha = '1510041DCE24A2E9E84EC546807AC408AE496DA6D1ED41BC3CCBA649623F8E19'
$speakerWeights = 'models/speaker.onnx'
$speakerSha = '53CAB20BA8F2EB2F6E2D89ECC18E88EF3222169B61B4419CBC13666744A4574B'
$mdxWeights = 'models/UVR-MDX-NET-Inst_HQ_3.onnx'
$mdxSha = '317554B07FE1EA5279A77F2B1520A41EA4B93432560C4FFD08792C30FDDF9ADC'
$stamp = [guid]::NewGuid().ToString('N')
$stage = Join-Path ([IO.Path]::GetTempPath()) "mylive-ko-$stamp"
[void][IO.Directory]::CreateDirectory($stage)
try {
    # Patch a private LF copy for both Git checkout styles, then restore original line endings.
    $before = (Get-FileHash -LiteralPath $server).Hash
    $source = [IO.File]::ReadAllText($server, [Text.UTF8Encoding]::new($false, $true))
    $candidate = Join-Path $stage 'server.py'
    $patch = Join-Path $stage 'update.patch'
    [IO.File]::WriteAllText($candidate, $source.Replace("`r`n", "`n"))
    [IO.File]::WriteAllText($patch, [IO.File]::ReadAllText((Join-Path $PSScriptRoot 'whisper-live-korean.patch')).Replace("`r`n", "`n"))
    $apply = @('-C', $stage, '-c', 'core.autocrlf=false', 'apply')
    & git @apply --check $patch 2>$null
    $updateServer = $LASTEXITCODE -eq 0
    if ($updateServer) {
        & git @apply $patch
        if ($LASTEXITCODE) { throw 'Failed to patch server.py.' }
        if ($source.Contains("`r`n")) {
            [IO.File]::WriteAllText($candidate, [IO.File]::ReadAllText($candidate).Replace("`n", "`r`n"))
        }
    } else {
        & git @apply --reverse --check $patch 2>$null
        if ($LASTEXITCODE) { throw 'Incompatible server.py. Check the large-v3 service version and local edits. Nothing installed.' }
    }

    $files = [ordered]@{}
    # Optional local file only. An ordinary upgrade keeps the existing choice.
    if ($YamnetModelPath) {
        $yamnet = (Get-Item -LiteralPath $YamnetModelPath).FullName
        if ((Get-FileHash -LiteralPath $yamnet).Hash -ne $yamnetSha) {
            throw 'Invalid YAMNet SHA-256. Nothing installed.'
        }
        $files[$yamnetWeights] = $yamnet
    }
    if ($SpeakerModelPath) {
        $speaker = (Get-Item -LiteralPath $SpeakerModelPath).FullName
        if ((Get-FileHash -LiteralPath $speaker).Hash -ne $speakerSha) {
            throw 'Invalid CAM++ SHA-256. Nothing installed.'
        }
        $files[$speakerWeights] = $speaker
    }
    if ($MdxModelPath) {
        $mdx = (Get-Item -LiteralPath $MdxModelPath).FullName
        if ((Get-FileHash -LiteralPath $mdx).Hash -ne $mdxSha) {
            throw 'Invalid MDX SHA-256. Nothing installed.'
        }
        $files[$mdxWeights] = $mdx
    }
    foreach ($name in 'whisper_gtcrn.py','whisper_speaker.py','separate_music.py','whisper_mdx.py','whisper_korean.py','gtcrn-LICENSE.txt') {
        $files[$name] = (Get-Item -LiteralPath (Join-Path $PSScriptRoot $name)).FullName
    }
    $existing = Join-Path $root $weights
    if ($ModelPath) {
        $model = (Get-Item -LiteralPath $ModelPath).FullName
    } elseif ([IO.File]::Exists($existing) -and (Get-FileHash -LiteralPath $existing).Hash -eq $sha) {
        $model = $existing
    } else {
        $model = Join-Path $stage 'gtcrn_simple.onnx'
        Invoke-WebRequest -Uri 'https://raw.githubusercontent.com/Xiaobin-Rong/gtcrn/main/stream/onnx_models/gtcrn_simple.onnx' -OutFile $model -TimeoutSec 60
    }
    if ((Get-FileHash -LiteralPath $model).Hash -ne $sha) { throw 'Invalid GTCRN SHA-256. Nothing installed.' }
    $files[$weights] = $model
    if ($updateServer) { $files['server.py'] = $candidate }

    # Install the entry point last. Never write into a running process or restart a service.
    [void][IO.Directory]::CreateDirectory((Join-Path $root 'models'))
    foreach ($name in $files.Keys) {
        $target = Join-Path $root $name
        $hash = (Get-FileHash -LiteralPath $files[$name]).Hash
        if ($name -eq $weights -and $hash -ne $sha) { throw 'GTCRN file changed during installation.' }
        if ($name -eq $yamnetWeights -and $hash -ne $yamnetSha) { throw 'YAMNet file changed during installation.' }
        if ($name -eq $speakerWeights -and $hash -ne $speakerSha) { throw 'CAM++ file changed during installation.' }
        if ($name -eq $mdxWeights -and $hash -ne $mdxSha) { throw 'MDX file changed during installation.' }
        if ([IO.File]::Exists($target) -and (Get-FileHash -LiteralPath $target).Hash -eq $hash) { continue }
        $temp = "$target.$stamp.tmp"
        try {
            [IO.File]::Copy($files[$name], $temp)
            if ((Get-FileHash -LiteralPath $temp).Hash -ne $hash) { throw "Copy verification failed for $name" }
            if ($name -eq 'server.py' -and (Get-FileHash -LiteralPath $server).Hash -ne $before) {
                throw 'server.py changed during installation. It was not replaced.'
            }
            if ([IO.File]::Exists($target)) {
                [IO.File]::Replace($temp, $target, "$target.$stamp.bak")
                Write-Output "Backup $target.$stamp.bak"
            } else {
                [IO.File]::Move($temp, $target)
            }
            Write-Output "Installed $name"
        } finally {
            [IO.File]::Delete($temp)
        }
    }
    Write-Output 'Korean live support is installed. It will load on the next Whisper Live start.'
} finally {
    foreach ($name in 'server.py','update.patch','gtcrn_simple.onnx') {
        [IO.File]::Delete((Join-Path $stage $name))
    }
    [IO.Directory]::Delete($stage)
}
