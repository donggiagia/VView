# Tests VView and builds it into dist\.
#   .\build.ps1                          no server address built in
#   .\build.ps1 -Server vview.example.com   new installations use it
#   .\build.ps1 -Out dist\0.2.0           another folder, for when dist\vview.exe is running
param([string]$Server = "", [string]$Out = "dist", [switch]$SkipTests)
$ErrorActionPreference = "Stop"
Set-Location $PSScriptRoot
if (-not (Get-Command go -ErrorAction SilentlyContinue)) { $env:Path += ";C:\Program Files\Go\bin" }
$env:CGO_ENABLED = "0"
function Invoke-Go { & go @args; if ($LASTEXITCODE -ne 0) { throw "go $($args[0]) failed" } }

if (-not $SkipTests) { Invoke-Go vet ./...; Invoke-Go test ./... }
Invoke-Go run github.com/tc-hib/go-winres@v0.3.3 make --in winres/winres.json --out cmd/vview/rsrc --arch amd64
New-Item -ItemType Directory -Force $Out | Out-Null
$flags = "-s -w -H windowsgui -X vview/internal/about.DefaultServer=$Server"
Invoke-Go build -trimpath -ldflags $flags -o $Out/vview.exe ./cmd/vview
Invoke-Go build -trimpath -ldflags "-s -w" -o $Out/vview-server.exe ./cmd/vview-server
# The installer is the same program: it installs itself when it has this name.
$ver = (Get-Content winres/winres.json -Raw | ConvertFrom-Json).RT_VERSION."#1"."0000".info."0409".ProductVersion
Remove-Item $Out/VView-Setup-*.exe -ErrorAction SilentlyContinue
Copy-Item $Out/vview.exe "$Out/VView-Setup-$ver.exe"
# Linux needs no C compiler either, so it is built right here.
Remove-Item $Out/vview_*_amd64.deb -ErrorAction SilentlyContinue
$env:GOOS = "linux"; $env:GOARCH = "amd64"
try { Invoke-Go build -trimpath -ldflags "-s -w -X vview/internal/about.DefaultServer=$Server" -o $Out/linux/vview ./cmd/vview }
finally { Remove-Item Env:GOOS, Env:GOARCH }
Invoke-Go run ./tools/deb $Out/linux/vview $Out
$sums = Get-ChildItem $Out\* -Include *.exe, *.deb | ForEach-Object {
    "{0}  {1}`n" -f (Get-FileHash $_ -Algorithm SHA256).Hash.ToLower(), $_.Name
}
[IO.File]::WriteAllText("$((Resolve-Path $Out).Path)\SHA256SUMS.txt", -join $sums)
Get-ChildItem $Out -File | Select-Object Name, @{n = "MB"; e = { [math]::Round($_.Length / 1MB, 1) } }
