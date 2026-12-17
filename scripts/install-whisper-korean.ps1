#requires -Version 7.2
# Run once while Whisper Live is idle. The service only reloads on its next start.
[CmdletBinding()]
param(
    [Parameter(Mandatory)][string]$Directory,
    [string]$ModelPath
)
Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'
$PSNativeCommandUseErrorActionPreference = $false
$root = (Get-Item -LiteralPath $Directory).FullName
$server = Join-Path $root 'server.py'
$weights = 'models/gtcrn_simple.onnx'
$sha = 'B4718DF6228E7BDF1A8A435CF98F838636EB2FD331ACABF86BA87C5192EBCB87'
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
    foreach ($name in 'whisper_gtcrn.py','whisper_korean.py','gtcrn-LICENSE.txt') {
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
