$ErrorActionPreference = "Stop"

$RootDir = Split-Path -Parent (Split-Path -Parent $MyInvocation.MyCommand.Path)
$OutDir = Join-Path $RootDir "release"
New-Item -ItemType Directory -Force -Path $OutDir | Out-Null

Write-Host "[1/3] Building modern React frontend..."
Set-Location $RootDir
npm install
npm run build

Write-Host "[2/3] Embedding frontend dist/ into go-backend/web/..."
$WebDir = Join-Path $RootDir "go-backend\web"
if (Test-Path $WebDir) {
  Remove-Item -Recurse -Force $WebDir
}
New-Item -ItemType Directory -Force -Path $WebDir | Out-Null
Copy-Item -Recurse -Force (Join-Path $RootDir "dist\*") $WebDir

Write-Host "[3/3] Compiling standalone Windows executable (doupulse.exe)..."
Set-Location (Join-Path $RootDir "go-backend")
go mod tidy
$OutBin = Join-Path $OutDir "doupulse-windows-amd64.exe"
$env:GOOS = "windows"
$env:GOARCH = "amd64"
go build -ldflags="-s -w" -o $OutBin .

Write-Host ""
Write-Host "Done! Standalone executable created:"
Write-Host "  $OutBin"
Write-Host "Double-click doupulse-windows-amd64.exe to launch DouPulse Studio locally."
