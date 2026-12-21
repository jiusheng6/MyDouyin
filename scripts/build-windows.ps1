#Requires -Version 7.0
param(
    [string]$OutDir,
    [ValidateSet('auto', 'amd64', 'arm64', 'all')]
    [string]$Arch = 'auto',
    [switch]$SkipInstaller,
    [ValidateRange(1, 20)]
    [int]$KeepReleases = 1
)
$ErrorActionPreference = 'Stop'
if ($env:GITHUB_ACTIONS -cne 'true' -or $env:GITHUB_REPOSITORY -cne 'jiusheng6/MyDouyin') {
    throw 'Release builds require GitHub Actions in jiusheng6/MyDouyin.'
}
$selectedArches = switch ($Arch) {
    'auto' {
        if ([Runtime.InteropServices.RuntimeInformation]::OSArchitecture -eq [Runtime.InteropServices.Architecture]::Arm64) {
            @('arm64')
        } else {
            @('amd64')
        }
    }
    'all' { @('amd64', 'arm64') }
    default { @($Arch) }
}
$platformArg = ($selectedArches | ForEach-Object { "windows/$_" }) -join ','
$repo = Split-Path $PSScriptRoot
$managedOut = -not $OutDir
$outExisted = $true # Never clean up an output path before checking it.
$succeeded = $false
$tempRoot = Join-Path $env:LOCALAPPDATA "Alma Go/temp/$(Get-Date -Format yyyy-MM-dd)"
$work = Join-Path $tempRoot "mydouyin-build-$([Guid]::NewGuid().ToString('N'))"
New-Item -ItemType Directory -Path $work -Force | Out-Null

$savedEnvNames = @('MYGO_UPDATER_PRIVATE_KEY', 'MYGO_UPDATER_KEY_FILE')
$savedEnv = @{}
foreach ($name in $savedEnvNames) {
    $item = Get-Item "Env:$name" -ErrorAction SilentlyContinue
    if ($null -ne $item) {
        $savedEnv[$name] = $item.Value
    }
}

# Read updater key into a local variable and clear it from the process
# environment immediately so non-signing commands never inherit it.
$envPrivateKey = if ($savedEnv.ContainsKey('MYGO_UPDATER_PRIVATE_KEY')) { $savedEnv['MYGO_UPDATER_PRIVATE_KEY'] } else { '' }
$envKeyFile = if ($savedEnv.ContainsKey('MYGO_UPDATER_KEY_FILE')) { $savedEnv['MYGO_UPDATER_KEY_FILE'] } else { '' }
Remove-Item Env:MYGO_UPDATER_PRIVATE_KEY -ErrorAction SilentlyContinue

function Get-PubPathForKeyFile([string]$KeyPath) {
    if ($KeyPath.EndsWith('.key', [StringComparison]::OrdinalIgnoreCase)) {
        return $KeyPath.Substring(0, $KeyPath.Length - 4) + '.pub'
    }
    return $KeyPath + '.pub'
}

function Test-UpdaterKeyPair {
    param(
        [string]$VerifyScript,
        [string]$ConfigPath,
        [string]$KeyValue,
        [string]$KeyPath,
        [string]$PubPath
    )
    $hadGoWork = Test-Path Env:GOWORK
    $oldGoWork = $env:GOWORK
    try {
        $env:GOWORK = 'off'
        if ($KeyValue) {
            $KeyValue | & go run $VerifyScript -check-key -key-stdin -config $ConfigPath
        } else {
            & go run $VerifyScript -check-key -key-file $KeyPath -pub-file $PubPath -config $ConfigPath
        }
        if ($LASTEXITCODE -ne 0) {
            throw 'Updater Ed25519 key validation failed.'
        }
    } finally {
        if ($hadGoWork) {
            $env:GOWORK = $oldGoWork
        } else {
            Remove-Item Env:GOWORK -ErrorAction SilentlyContinue
        }
    }
}

try {
    # Even the initial Git checks must run without the updater private key.
    $revision = git -C $repo rev-parse HEAD
    if ($LASTEXITCODE -ne 0) { throw 'Run from a Git checkout.' }
    if (git -C $repo status --porcelain) { throw 'Commit the source before building a snapshot.' }
    if ($managedOut) { $OutDir = Join-Path $repo "build.noindex/release-$($revision.Substring(0,12))" }
    $OutDir = [IO.Path]::GetFullPath($OutDir)
    $outExisted = Test-Path $OutDir

    git -C $repo archive --format=zip -o (Join-Path $work 'source.zip') $revision
    if ($LASTEXITCODE -ne 0) { throw 'Cannot archive the source commit.' }
    $source = Join-Path $work 'source'
    Expand-Archive (Join-Path $work 'source.zip') $source

    $verifyScript = Join-Path $PSScriptRoot 'verify-release.go'
    $snapshotConfig = Join-Path $source 'mygo.json'
    $updaterPrivateKey = $null

    # Precedence: MYGO_UPDATER_PRIVATE_KEY > MYGO_UPDATER_KEY_FILE > default path > unsigned.
    if (-not [string]::IsNullOrWhiteSpace($envPrivateKey)) {
        Test-UpdaterKeyPair -VerifyScript $verifyScript -ConfigPath $snapshotConfig -KeyValue $envPrivateKey
        $updaterPrivateKey = $envPrivateKey.Trim()
    } elseif (-not [string]::IsNullOrWhiteSpace($envKeyFile)) {
        $pubPath = Get-PubPathForKeyFile $envKeyFile
        if (-not (Test-Path -LiteralPath $envKeyFile -PathType Leaf) -or -not (Test-Path -LiteralPath $pubPath -PathType Leaf)) {
            throw "Incomplete updater key pair for MYGO_UPDATER_KEY_FILE (both $envKeyFile and $pubPath must exist)."
        }
        Test-UpdaterKeyPair -VerifyScript $verifyScript -ConfigPath $snapshotConfig -KeyPath $envKeyFile -PubPath $pubPath
        $updaterPrivateKey = (Get-Content -LiteralPath $envKeyFile -Raw).Trim()
    } else {
        $defaultKeyFile = Join-Path $env:APPDATA 'mygo/update-keys/MyDouyin/mygo-update.key'
        $defaultPubFile = Get-PubPathForKeyFile $defaultKeyFile
        $hasKey = Test-Path -LiteralPath $defaultKeyFile -PathType Leaf
        $hasPub = Test-Path -LiteralPath $defaultPubFile -PathType Leaf
        if ($hasKey -and $hasPub) {
            Test-UpdaterKeyPair -VerifyScript $verifyScript -ConfigPath $snapshotConfig -KeyPath $defaultKeyFile -PubPath $defaultPubFile
            $updaterPrivateKey = (Get-Content -LiteralPath $defaultKeyFile -Raw).Trim()
        } elseif ($hasKey -or $hasPub) {
            throw "Incomplete default updater key pair: both $defaultKeyFile and $defaultPubFile must exist."
        }
    }

    Push-Location $source
    try {
        & go run scripts/verify-release.go -prepare-libmpv -platforms $platformArg
        if ($LASTEXITCODE -ne 0) { throw 'Cannot stage verified Windows libmpv resources.' }
        $buildArgs = @('tool','mygo','build','-platform',$platformArg,'-o',$OutDir)
        if ($SkipInstaller) { $buildArgs += '-skip-installer' }
        # Pass MYGO_UPDATER_PRIVATE_KEY strictly to the single mygo build subprocess.
        try {
            if ($updaterPrivateKey) {
                $env:MYGO_UPDATER_PRIVATE_KEY = $updaterPrivateKey
            }
            & go @buildArgs
            if ($LASTEXITCODE -ne 0) { throw 'Windows build failed.' }
        } finally {
            Remove-Item Env:MYGO_UPDATER_PRIVATE_KEY -ErrorAction SilentlyContinue
        }
        if (-not $SkipInstaller) {
            $version = (Get-Content -Raw -LiteralPath $snapshotConfig | ConvertFrom-Json).version
            foreach ($target in $selectedArches) {
                foreach ($asset in @("mydouyin-setup-$version-$target.exe", "install.ps1")) {
                    $path = Join-Path $OutDir "windows-$target/$asset"
                    if (-not (Test-Path -LiteralPath $path -PathType Leaf) -or (Get-Item -LiteralPath $path).Length -eq 0) {
                        throw "Missing installer output: $path"
                    }
                }
            }
        }
    } finally { Pop-Location }
    $succeeded = $true
    if ($managedOut) {
        $buildRoot = Join-Path $repo 'build.noindex'
        $oldReleases = Get-ChildItem -Path $buildRoot -Directory -Filter 'release-*' -ErrorAction SilentlyContinue |
            Where-Object { $_.FullName -ne $OutDir } |
            Sort-Object LastWriteTimeUtc -Descending |
            Select-Object -Skip ([Math]::Max(0, $KeepReleases - 1))
        foreach ($old in $oldReleases) {
            Remove-Item $old.FullName -Recurse -Force
        }
    }
    $artifactDirs = ($selectedArches | ForEach-Object { "$OutDir/windows-$_" }) -join ', '
    Write-Host "Source commit: $revision"
    Write-Host "Platforms: $platformArg"
    Write-Host "Artifacts: $artifactDirs"
} finally {
    foreach ($name in $savedEnvNames) {
        if ($savedEnv.ContainsKey($name)) {
            Set-Item "Env:$name" -Value $savedEnv[$name]
        } else {
            Remove-Item "Env:$name" -ErrorAction SilentlyContinue
        }
    }
    Remove-Item $work -Recurse -Force
    if (-not $succeeded -and $managedOut -and -not $outExisted -and (Test-Path $OutDir)) {
        Remove-Item $OutDir -Recurse -Force
    }
}
