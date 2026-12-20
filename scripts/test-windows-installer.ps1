#Requires -Version 7.0
# Run only on disposable hosted Windows VMs. Never replace a developer install.
$ErrorActionPreference = 'Stop'
$ProgressPreference = 'SilentlyContinue'
if ($env:PUFFIN_RUNNER_ENV -ne 'github-hosted' -or $env:RUNNER_OS -ne 'Windows') {
    throw 'Requires a clean GitHub-hosted Windows runner.'
}
if ($env:RELEASE_TAG -cnotmatch '^v[0-9]+\.[0-9]+\.[0-9]+$') { throw 'Invalid desktop tag' }
$version = $env:RELEASE_TAG.Substring(1)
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
Set-Location -LiteralPath $work.FullName
foreach ($asset in @('SHA256SUMS', $setup, $archive, 'install.ps1')) {
    Invoke-WebRequest "$base/$asset" -OutFile $asset -MaximumRetryCount 3 -TimeoutSec 90
    if ($asset -ne 'SHA256SUMS') {
        $digest = (Get-FileHash -LiteralPath $asset).Hash
        if ((Get-Content SHA256SUMS) -notcontains "$digest  $asset") { throw "Bad digest for $asset" }
    }
}
& tar.exe -xzf $archive MyDouyin.exe .mygo-files
if ($LASTEXITCODE -ne 0) { throw 'Cannot unpack reference files' }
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
    foreach ($file in 'MyDouyin.exe', '.mygo-files') {
        if ((Get-FileHash -LiteralPath "$install\$file").Hash -ne (Get-FileHash -LiteralPath $file).Hash) {
            throw "Unexpected $file after $phase"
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
    (Get-Content $marker) -ne 'preserve') {
    throw 'Uninstall or profile preservation failed'
}
Write-Host 'Uninstall OK, user data preserved'
