# Run from a checkout with the Go toolchain available. Only these files may go to the VPS.
$ErrorActionPreference = 'Stop'
$repo = (Resolve-Path "$PSScriptRoot/../..").Path
$out = Join-Path $repo 'build.noindex/JapanServer'
[void][IO.Directory]::CreateDirectory($out)
if ((Get-Item -LiteralPath $out).Attributes.HasFlag([IO.FileAttributes]::ReparsePoint)) { throw "Unexpected output path" }
$profileSha = 'CC3E61CABDA6BBC1E53E54D27BA4D55A9D3BE829B6DD1A596F4A7B31B1CC7849'
$seccomp = Join-Path $out 'seccomp.json'
$inputs = @('Dockerfile', 'deploy.sh', 'package.json', 'package-lock.json', 'check.sh', '.dockerignore')
$files = $inputs + @('seccomp.json','mydouyin-web-amd64','mydouyin-web-arm64')
foreach ($f in Get-ChildItem -LiteralPath $out -Force) {
    if ($f.PSIsContainer -or $f.Attributes.HasFlag([IO.FileAttributes]::ReparsePoint) -or
        ($files -cnotcontains $f.Name -and $f.Name -cne 'SHA256SUMS')) {
        throw "Unexpected file in server output folder: $($f.Name). Keep personal files outside it."
    }
}
if (!(Test-Path -LiteralPath $seccomp) -or (Get-FileHash -LiteralPath $seccomp).Hash -ne $profileSha) {
    Invoke-WebRequest 'https://raw.githubusercontent.com/microsoft/playwright/v1.61.1/utils/docker/seccomp_profile.json' -OutFile $seccomp
}
if ((Get-FileHash -LiteralPath $seccomp).Hash -ne $profileSha) { throw 'Playwright sandbox profile SHA256 mismatch' }
foreach ($f in $inputs) {
    $body = [IO.File]::ReadAllText((Join-Path $PSScriptRoot $f))
    [IO.File]::WriteAllText((Join-Path $out $f), $body.Replace("`r", ''))
}
$prior = @($env:GOOS, $env:GOARCH, $env:CGO_ENABLED)
Push-Location -LiteralPath $repo
try {
    $env:GOOS = 'linux'
    $env:CGO_ENABLED = '0'
    foreach ($arch in 'amd64','arm64') {
        $env:GOARCH = $arch
        go build -trimpath -tags mydouyin_web -ldflags="-s -w" -o (Join-Path $out "mydouyin-web-$arch") ./cmd/mydouyin-web
        if ($LASTEXITCODE) { throw "Failed to build for $arch" }
    }
    $sums = foreach ($name in $files) {
        $hash = (Get-FileHash -LiteralPath (Join-Path $out $name)).Hash.ToLowerInvariant()
        "$hash  $name"
    }
    [IO.File]::WriteAllText((Join-Path $out 'SHA256SUMS'), ($sums -join "`n") + "`n")
    Write-Output $out
} finally {
    Pop-Location
    $env:GOOS, $env:GOARCH, $env:CGO_ENABLED = $prior
}
