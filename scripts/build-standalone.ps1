$ErrorActionPreference = "Stop"

$RootDir = Split-Path -Parent (Split-Path -Parent $MyInvocation.MyCommand.Path)
$OutDir = Join-Path $RootDir "release"
New-Item -ItemType Directory -Force -Path $OutDir | Out-Null

Write-Host "[1/3] Installing dependencies and building React frontend..."
Set-Location $RootDir
npm install --no-audit --no-fund
if ($LASTEXITCODE -ne 0) {
  throw "npm install failed with exit code $LASTEXITCODE"
}

npm run build
if ($LASTEXITCODE -ne 0) {
  throw "npm run build failed with exit code $LASTEXITCODE"
}

Write-Host "[2/3] Embedding frontend dist/ into go-backend/web/..."
$DistDir = Join-Path $RootDir "dist"
if (-not (Test-Path $DistDir)) {
  throw "Expected frontend build output at $DistDir, but it does not exist."
}
$WebDir = Join-Path $RootDir "go-backend\web"
if (Test-Path $WebDir) {
  Remove-Item -Recurse -Force $WebDir
}
New-Item -ItemType Directory -Force -Path $WebDir | Out-Null
Copy-Item -Recurse -Force (Join-Path $DistDir "*") $WebDir

Write-Host "[3/3] Compiling standalone Windows executable (doupulse.exe)..."
Set-Location (Join-Path $RootDir "go-backend")
go mod tidy
if ($LASTEXITCODE -ne 0) {
  throw "go mod tidy failed with exit code $LASTEXITCODE"
}

$OutBin = Join-Path $OutDir "doupulse-windows-amd64.exe"
$env:GOOS = "windows"
$env:GOARCH = "amd64"
go build -ldflags="-s -w" -o $OutBin .
if ($LASTEXITCODE -ne 0) {
  throw "go build failed with exit code $LASTEXITCODE"
}

Write-Host ""
Write-Host "Done! Standalone executable created:"
Write-Host "  $OutBin"
Write-Host "Double-click doupulse-windows-amd64.exe to launch DouPulse Studio locally."
