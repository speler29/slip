# Install clippy CLI from GitHub Releases (Windows).
# Default: %LOCALAPPDATA%\Programs\Clippy\clippy.exe
param(
  [string]$Repo = "speler29/clippy",
  [string]$Version = "",
  [string]$InstallDir = "$env:LOCALAPPDATA\Programs\Clippy"
)

$ErrorActionPreference = "Stop"
$Asset = "clippy_windows_amd64.exe"

if ($Version) {
  $Base = "https://github.com/$Repo/releases/download/$Version"
} else {
  $Base = "https://github.com/$Repo/releases/latest/download"
}

$Tmp = New-Item -ItemType Directory -Path ([System.IO.Path]::GetTempPath() + [guid]::NewGuid().ToString())
try {
  Write-Host "Downloading $Asset and SHA256SUMS..."
  Invoke-WebRequest -Uri "$Base/SHA256SUMS" -OutFile "$Tmp\SHA256SUMS"
  Invoke-WebRequest -Uri "$Base/$Asset" -OutFile "$Tmp\$Asset"

  $Expected = (Get-Content "$Tmp\SHA256SUMS" | Where-Object { $_ -match $Asset } | ForEach-Object { ($_ -split '\s+')[0] }).ToLower()
  $Actual = (Get-FileHash -Algorithm SHA256 "$Tmp\$Asset").Hash.ToLower()
  if ($Expected -ne $Actual) {
    throw "Checksum mismatch for $Asset"
  }

  New-Item -ItemType Directory -Force -Path $InstallDir | Out-Null
  $Target = Join-Path $InstallDir "clippy.exe"
  if (Test-Path $Target) {
    Move-Item -Force $Target "$Target.bak"
  }
  Copy-Item "$Tmp\$Asset" $Target
  Write-Host "Installed: $Target"
  Write-Host "Add this directory to PATH if needed."
  Write-Host "Config is never overwritten. Run: clippy configure"
}
finally {
  Remove-Item -Recurse -Force $Tmp
}
