# Tests VView and builds it into dist\.
#   .\build.ps1                          no server address built in
#   .\build.ps1 -Server vview.example.workers.dev   new installations use it
param([string]$Server = "", [switch]$SkipTests)
$ErrorActionPreference = "Stop"
Set-Location $PSScriptRoot
if (-not (Get-Command go -ErrorAction SilentlyContinue)) { $env:Path += ";C:\Program Files\Go\bin" }
$env:CGO_ENABLED = "0"
function Invoke-Go { & go @args; if ($LASTEXITCODE -ne 0) { throw "go $($args[0]) failed" } }

if (-not $SkipTests) { Invoke-Go vet ./...; Invoke-Go test ./... }
Invoke-Go run github.com/tc-hib/go-winres@v0.3.3 make --in winres/winres.json --out cmd/vview/rsrc --arch amd64
New-Item -ItemType Directory -Force dist | Out-Null
$flags = "-s -w -H windowsgui -X vview/internal/about.DefaultServer=$Server"
Invoke-Go build -trimpath -ldflags $flags -o dist/vview.exe ./cmd/vview
Invoke-Go build -trimpath -ldflags "-s -w" -o dist/vview-server.exe ./cmd/vview-server
$sums = Get-ChildItem dist\*.exe | ForEach-Object {
    "{0}  {1}`n" -f (Get-FileHash $_ -Algorithm SHA256).Hash.ToLower(), $_.Name
}
[IO.File]::WriteAllText("$PSScriptRoot\dist\SHA256SUMS.txt", -join $sums)
Get-ChildItem dist | Select-Object Name, @{n = "MB"; e = { [math]::Round($_.Length / 1MB, 1) } }
