# build-windows.ps1
# Builds the launcher for Windows and packages it twice:
#   builds\Claude_WebExtension_Launcher-<version>-windows.zip   (what the self-updater downloads)
#   builds\Claude_WebExtension_Launcher-<version>-Setup.exe     (the installer, needs Inno Setup)

$APP_NAME = "Claude_WebExtension_Launcher"

# Read version from main.go
$mainGoContent = Get-Content ".\main.go" -Raw
if ($mainGoContent -match 'const\s+Version\s*=\s*"([^"]+)"') {
	$VERSION = $matches[1]
	Write-Host "Building version: $VERSION" -ForegroundColor Green
}
else {
	Write-Host "ERROR: Could not find version in main.go" -ForegroundColor Red
	Write-Host "Make sure main.go contains: const Version = `"x.x.x`"" -ForegroundColor Yellow
	exit 1
}

# Create builds directory if it doesn't exist
if (!(Test-Path ".\builds")) {
	New-Item -ItemType Directory -Path ".\builds" | Out-Null
}

# The window (Fyne) needs cgo: gcc from WinLibs/MinGW-w64 (or w64devkit) on the PATH.
if (!(Get-Command gcc -ErrorAction SilentlyContinue)) {
	Write-Host "ERROR: gcc not found. Install WinLibs (winget install BrechtSanders.WinLibs.POSIX.UCRT) or w64devkit and open a new terminal." -ForegroundColor Red
	exit 1
}

# The exe's own icon (Explorer, taskbar, Installed apps) is linked in from the
# rsrc_windows_*.syso files. Make them from resources\icons\app.ico every time, so
# changing the icon is just replacing that file.
Write-Host "`nGenerating the exe icon resources..." -ForegroundColor Cyan
& go run github.com/tc-hib/go-winres@latest simply --arch amd64,arm64 --out rsrc --manifest none --icon resources/icons/app.ico
if ($LASTEXITCODE -ne 0) {
	Write-Host "Could not generate the icon resources (go-winres)!" -ForegroundColor Red
	exit 1
}

# Build for Windows
Write-Host "`nBuilding for Windows..." -ForegroundColor Cyan
$env:GOOS = "windows"
$env:GOARCH = "amd64"
$env:CGO_ENABLED = "1"
& go build -ldflags "-H=windowsgui" -o ".\builds\$APP_NAME.exe"

if (!(Test-Path ".\builds\$APP_NAME.exe")) {
	Write-Host "Windows build failed!" -ForegroundColor Red
	exit 1
}
Write-Host "Windows build complete: builds\$APP_NAME.exe" -ForegroundColor Green

# --- Distribution zip (kept: the launcher's self-updater downloads it) ---
Write-Host "`nCreating distribution zip..." -ForegroundColor Cyan
$zipPath = ".\builds\$APP_NAME-$VERSION-windows.zip"
$tempDir = ".\builds\temp-windows"

if (Test-Path $zipPath) {
	Remove-Item $zipPath -Force
}
if (Test-Path $tempDir) {
	Remove-Item $tempDir -Recurse -Force
}
New-Item -ItemType Directory -Path $tempDir | Out-Null
Copy-Item ".\builds\$APP_NAME.exe" "$tempDir\$APP_NAME.exe"
Compress-Archive -Path "$tempDir\*" -DestinationPath $zipPath -CompressionLevel Optimal
Remove-Item $tempDir -Recurse -Force

if (!(Test-Path $zipPath)) {
	Write-Host "Failed to create zip file!" -ForegroundColor Red
	exit 1
}
Write-Host ("Created: builds\$APP_NAME-$VERSION-windows.zip ({0:N2} MB)" -f ((Get-Item $zipPath).Length / 1MB)) -ForegroundColor Green

# --- Setup.exe (Inno Setup) ---
function Find-Iscc {
	$cmd = Get-Command iscc.exe -ErrorAction SilentlyContinue
	if ($cmd) { return $cmd.Source }
	foreach ($dir in @(${env:ProgramFiles(x86)}, $env:ProgramFiles, "$env:LOCALAPPDATA\Programs")) {
		if (!$dir) { continue }
		$candidate = Join-Path $dir "Inno Setup 6\ISCC.exe"
		if (Test-Path $candidate) { return $candidate }
	}
	return $null
}

Write-Host "`nCreating Setup.exe..." -ForegroundColor Cyan
$iscc = Find-Iscc
if ($iscc) {
	$exePath = (Resolve-Path ".\builds\$APP_NAME.exe").Path
	$iconPath = (Resolve-Path ".\resources\icons\app.ico").Path
	$outDir = (Resolve-Path ".\builds").Path
	& $iscc "/DAppVersion=$VERSION" "/DExePath=$exePath" "/DIconPath=$iconPath" "/DOutDir=$outDir" ".\installer\setup.iss"
	if ($LASTEXITCODE -ne 0) {
		Write-Host "Inno Setup failed!" -ForegroundColor Red
		exit 1
	}
	Write-Host "Created: builds\$APP_NAME-$VERSION-Setup.exe" -ForegroundColor Green
}
elseif ($env:CI -eq "true") {
	Write-Host "ERROR: Inno Setup not found on the build machine." -ForegroundColor Red
	exit 1
}
else {
	Write-Host "Inno Setup not found, so no Setup.exe this time. Install it with: winget install JRSoftware.InnoSetup" -ForegroundColor Yellow
}

# Clean up
Remove-Item ".\builds\$APP_NAME.exe"

Write-Host "`nBuild complete!" -ForegroundColor Green
Get-ChildItem ".\builds" -File | ForEach-Object { Write-Host "  builds\$($_.Name)" -ForegroundColor White }
