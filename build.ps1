# Builds Lastban-Verification.exe exactly like the official release.
# Same Go version + same source = byte-for-byte identical file: compare the SHA-256 with the release page.
#
#   powershell -ExecutionPolicy Bypass -File build.ps1
#
param([string]$Server = "https://lastban.com")
$ErrorActionPreference = "Stop"
$env:CGO_ENABLED = "0"
$env:GOOS = "windows"
$env:GOARCH = "amd64"
New-Item -ItemType Directory -Force bin | Out-Null
go build -trimpath -buildvcs=false -ldflags "-s -w -H windowsgui -buildid= -X main.defaultServer=$Server" -o bin\Lastban-Verification.exe .
(Get-FileHash bin\Lastban-Verification.exe -Algorithm SHA256).Hash.ToLower()
