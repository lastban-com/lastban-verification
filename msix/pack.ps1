# Builds the Microsoft Store package (.msix) of Lastban Verification from bin\Lastban-Verification.exe.
# The Store signs the package itself: no certificate is needed here.
#
#   Store package (values from Partner Center > Product management > Product identity):
#     powershell -ExecutionPolicy Bypass -File msix\pack.ps1 -Name "<Package/Identity/Name>" `
#       -Publisher "<Package/Identity/Publisher>" -PublisherDisplayName "<Package/Properties/PublisherDisplayName>"
#
#   Local test package (unsigned, installs with Add-AppxPackage -AllowUnsigned on Windows 11):
#     powershell -ExecutionPolicy Bypass -File msix\pack.ps1 -Test
#
# Run build.ps1 first. makeappx.exe comes with the Windows SDK (or the Microsoft.Windows.SDK.BuildTools
# package); give its path with -MakeAppx if it is not found.
param(
  [string]$Name = "",
  [string]$Publisher = "",
  [string]$PublisherDisplayName = "Lastban",
  [string]$Version = "",
  [string]$MakeAppx = "",
  [switch]$Test
)
$ErrorActionPreference = "Stop"
$root = Split-Path -Parent $PSScriptRoot
$exe = Join-Path $root "bin\Lastban-Verification.exe"
if (-not (Test-Path $exe)) { throw "bin\Lastban-Verification.exe is missing: run build.ps1 first." }

if ($Test) {
  $Name = "Lastban.Verification.Test"
  # This special OID marks a package that Windows 11 may install unsigned (developer testing only).
  $Publisher = "CN=Lastban Test, OID.2.25.311729368913984317654407730594956997722=1"
}
if (-not $Name -or -not $Publisher) { throw "Give -Name and -Publisher (from Partner Center), or -Test." }

if (-not $Version) {
  # main.go: const version = "0.2.0"  ->  0.2.0.0 (the 4th number is reserved by the Store)
  $m = Select-String -Path (Join-Path $root "main.go") -Pattern 'version\s*=\s*"(\d+)\.(\d+)\.(\d+)"' | Select-Object -First 1
  if (-not $m) { throw "Version not found in main.go: give -Version." }
  $g = $m.Matches[0].Groups
  $Version = "$($g[1].Value).$($g[2].Value).$($g[3].Value).0"
}

if (-not $MakeAppx) {
  $c = Get-Command makeappx.exe -ErrorAction SilentlyContinue
  if ($c) { $MakeAppx = $c.Source }
  else {
    $MakeAppx = Get-ChildItem "${env:ProgramFiles(x86)}\Windows Kits\10\bin\*\x64\makeappx.exe" -ErrorAction SilentlyContinue |
      Sort-Object FullName -Descending | Select-Object -First 1 -ExpandProperty FullName
  }
}
if (-not $MakeAppx -or -not (Test-Path $MakeAppx)) { throw "makeappx.exe not found: install the Windows SDK or give -MakeAppx." }

$layout = Join-Path $root "bin\msix-layout"
if (Test-Path $layout) { Remove-Item -Recurse -Force $layout }
New-Item -ItemType Directory -Force (Join-Path $layout "Assets") | Out-Null
Copy-Item $exe $layout
Copy-Item (Join-Path $PSScriptRoot "Assets\*.png") (Join-Path $layout "Assets")
Copy-Item (Join-Path $root "LICENSE") $layout

$esc = { param($s) [System.Security.SecurityElement]::Escape($s) }
$xml = Get-Content -Raw -Encoding UTF8 (Join-Path $PSScriptRoot "AppxManifest.xml")
$xml = $xml.Replace("{{NAME}}", (& $esc $Name)).Replace("{{PUBLISHER}}", (& $esc $Publisher)).
  Replace("{{PUBLISHER_DISPLAY}}", (& $esc $PublisherDisplayName)).Replace("{{VERSION}}", $Version)
[System.IO.File]::WriteAllText((Join-Path $layout "AppxManifest.xml"), $xml, (New-Object System.Text.UTF8Encoding $false))

# resources.pri: the index that lets Windows pick the right image size (scale-200, targetsize-32...).
$makePri = Join-Path (Split-Path -Parent $MakeAppx) "makepri.exe"
if (-not (Test-Path $makePri)) { throw "makepri.exe not found next to makeappx.exe." }
$priConf = Join-Path $root "bin\priconfig.xml"
$priOut = Join-Path $root "bin\resources.pri" # made outside the layout, then moved in
& $makePri createconfig /cf $priConf /dq en-US /pv 10.0.0 /o | Out-Null
if ($LASTEXITCODE -ne 0) { throw "makepri createconfig failed ($LASTEXITCODE)." }
& $makePri new /pr $layout /cf $priConf /mn (Join-Path $layout "AppxManifest.xml") /of $priOut /o | Out-Null
if ($LASTEXITCODE -ne 0) { throw "makepri new failed ($LASTEXITCODE)." }
Remove-Item $priConf
Move-Item -Force $priOut (Join-Path $layout "resources.pri")

$suffix = ""
if ($Test) { $suffix = "-test" }
$out = Join-Path $root "bin\Lastban-Verification-$Version$suffix.msix"
& $MakeAppx pack /o /d $layout /p $out | Out-Host
if ($LASTEXITCODE -ne 0) { throw "makeappx failed ($LASTEXITCODE)." }
Write-Host "Package: $out"
