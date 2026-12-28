#Requires -Version 7.0
# Run only on disposable hosted Windows VMs. Never replace a developer install.
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
if ($env:PUFFIN_RUNNER_ENV -ne 'github-hosted' -or $env:RUNNER_OS -ne 'Windows') {
    throw 'Requires a clean GitHub-hosted Windows runner.'
}
$standalone = $env:RELEASE_TAG -cmatch '^windows-([0-9]+\.[0-9]+\.[0-9]+)-libmpv\.[0-9]+$'
if ($standalone) {
    $version = $Matches[1]
} elseif ($env:RELEASE_TAG -cmatch '^v([0-9]+\.[0-9]+\.[0-9]+)$') {
    $version = $Matches[1]
} else { throw 'Invalid desktop tag' }
$bundled = $env:RELEASE_TAG -ne 'v0.3.25'
$arch = $env:TARGET_ARCH
$native = [Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString()
if (@{amd64='X64'; arm64='Arm64'}[$arch] -ne $native) { throw "Wrong runner for $arch" }
$base = "https://github.com/$env:GITHUB_REPOSITORY/releases/download/$env:RELEASE_TAG"
$setup = "mydouyin-setup-$version-$arch.exe"
$archive = "mydouyin-$version-windows-$arch.tar.gz"
$key = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\dev.margbug.mydouyin'
$install = Join-Path ([Environment]::GetFolderPath('LocalApplicationData')) 'Programs\MyDouyin'
$shortcut = Join-Path ([Environment]::GetFolderPath('Programs')) '海雀.lnk'
$profileDir = Join-Path ([Environment]::GetFolderPath('ApplicationData')) 'Douyin'
if ((Test-Path $key) -or (Test-Path $install) -or (Test-Path $profileDir) -or (Test-Path $shortcut)) {
    throw 'The runner already has application data'
}
$work = New-Item -ItemType Directory -Path (Join-Path $env:RUNNER_TEMP 'puffin-setup')
$repo = Split-Path -Parent $PSScriptRoot
$lock = Get-Content -LiteralPath "$repo\scripts\libmpv\runtime.json" -Raw | ConvertFrom-Json
$files = @('MyDouyin.exe', '.mygo-files')
if ($bundled) {
    $files += @('libmpv/libmpv-2.dll', 'libmpv/LICENSES.txt')
    Push-Location $repo
    try {
        & go test -c -o "$($work.FullName)\playback.test.exe" ./internal/media
        if ($LASTEXITCODE) { throw 'Cannot compile playback tests' }
    } finally { Pop-Location }
}
Set-Location -LiteralPath $work.FullName
$assets = @('SHA256SUMS', $setup)
if (!$standalone) { $assets += @($archive, 'install.ps1') }
foreach ($asset in $assets) {
    Invoke-WebRequest "$base/$asset" -OutFile $asset -MaximumRetryCount 3 -TimeoutSec 90
    if ($asset -ne 'SHA256SUMS') {
        $digest = (Get-FileHash -LiteralPath $asset).Hash
        if ((Get-Content SHA256SUMS) -notcontains "$digest  $asset") { throw "Bad digest for $asset" }
    }
}
if (!$standalone) {
    & tar.exe -xzf $archive @files
    if ($LASTEXITCODE -ne 0) { throw 'Cannot unpack reference files' }
}
$marker = Join-Path (New-Item -ItemType Directory -Path $profileDir).FullName 'smoke-test.txt'
Set-Content -LiteralPath $marker -Value 'preserve'
# WScript.Shell can return an empty target for link names outside the
# runner's ANSI code page. Read the original Unicode link with Windows Shell.
$shell = New-Object -ComObject Shell.Application
foreach ($phase in 'install', 'reinstall') {
    $proc = Start-Process -FilePath (Resolve-Path $setup).Path -ArgumentList '/S' -WindowStyle Hidden -Wait -PassThru
    if ($proc.ExitCode -ne 0) { throw "$phase failed with $($proc.ExitCode)" }
    $registration = Get-ItemProperty -LiteralPath $key
    $exe = Join-Path $install 'MyDouyin.exe'
    if (!(Test-Path -LiteralPath $shortcut -PathType Leaf)) { throw "Missing $shortcut after $phase" }
    $target = $shell.NameSpace((Split-Path -Parent $shortcut)).ParseName((Split-Path -Leaf $shortcut)).GetLink.Path
    Write-Host "$phase registered $($registration.DisplayName) $($registration.DisplayVersion) in $($registration.InstallLocation)"
    Write-Host "Start menu link $shortcut -> $target"
    if ($registration.DisplayName -cne '海雀' -or $registration.DisplayVersion -ne $version) {
        throw "Expected 海雀 $version after $phase"
    }
    if ($registration.InstallLocation -ne $install) {
        throw "Expected installation in $install after $phase"
    }
    if ($target -ne $exe) {
        throw "Expected a Start menu shortcut targeting $exe after $phase"
    }
    foreach ($file in $files) {
        if (!(Test-Path -LiteralPath "$install\$file" -PathType Leaf)) { throw "Missing $file" }
        if (!$standalone -and (Get-FileHash -LiteralPath "$install\$file").Hash -ne (Get-FileHash -LiteralPath $file).Hash) {
            throw "Unexpected $file after $phase"
        }
    }
    if ($bundled) {
        if ((Get-FileHash -LiteralPath "$install\libmpv\libmpv-2.dll").Hash -ne $lock.dll.$arch -or
            (Get-FileHash -LiteralPath "$install\libmpv\LICENSES.txt").Hash -ne $lock.notices -or
            (Get-Content -LiteralPath "$install\.mygo-files" -Force) -notcontains 'libmpv') {
            throw "Player, notices or updater list mismatch after $phase"
        }
        if ($phase -eq 'install') {
            # The Go loader resolves libmpv relative to the running test binary.
            Copy-Item -LiteralPath "$($work.FullName)\playback.test.exe" -Destination $install
            $env:MYDOUYIN_MPV_SAFE_TEST = '1'
            Push-Location "$repo\internal\media"
            try {
                & "$install\playback.test.exe" '-test.v' '-test.run' '^(TestEmbeddedMPVSoftwareLifecycle|TestMPVLiveSubtitleClock|TestMissingScriptOption)$' '-test.timeout' '90s'
                if ($LASTEXITCODE) { throw 'Installed libmpv playback failed' }
            } finally {
                Pop-Location
                Remove-Item -LiteralPath "$install\playback.test.exe"
            }
            # Verify a reinstall actually repairs the bundled library.
            Remove-Item -LiteralPath "$install\libmpv\libmpv-2.dll"
        }
    }
    if (!((Get-Item -LiteralPath "$install\.mygo-files" -Force).Attributes -band [IO.FileAttributes]::Hidden) -or
        (Test-Path "$install\portable.flag") -or (Get-Content $marker) -ne 'preserve') {
        throw "Bad updater or profile state after $phase"
    }
    $proc = Start-Process -FilePath $exe -ArgumentList '--version' -WorkingDirectory $install -WindowStyle Hidden -Wait -PassThru -RedirectStandardOutput "$($work.FullName)\version.txt"
    $actual = (Get-Content "$($work.FullName)\version.txt" -Raw).Trim()
    if ($proc.ExitCode -ne 0 -or !$actual.Contains("v$version (windows/$arch)")) { throw "Version mismatch: $actual" }
    Write-Host "$phase OK - $actual"
}
$proc = Start-Process -FilePath "$install\Uninstall.exe" -ArgumentList '/S' -WindowStyle Hidden -Wait -PassThru
if ($proc.ExitCode -ne 0 -or (Test-Path $key) -or (Test-Path $shortcut) -or (Test-Path $exe) -or
    (Test-Path "$install\libmpv\libmpv-2.dll") -or (Test-Path "$install\libmpv\LICENSES.txt") -or
    (Get-Content $marker) -ne 'preserve') {
    throw 'Uninstall or profile preservation failed'
}
Write-Host 'Uninstall OK, user data preserved'
