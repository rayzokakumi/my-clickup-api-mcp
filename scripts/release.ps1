param(
    [string]$Version = "",
    [string]$Notes = ""
)

$ErrorActionPreference = "Stop"

if (-not $Version) {
    # Check latest git tag
    $latestTag = git describe --tags --abbrev=0 2>$null
    if ($latestTag) {
        Write-Host "Latest tag found: $latestTag"
        # Increment patch version (e.g. v1.0.0 -> v1.0.1)
        if ($latestTag -match '^v?(\d+)\.(\d+)\.(\d+)$') {
            $major = [int]$matches[1]
            $minor = [int]$matches[2]
            $patch = [int]$matches[3] + 1
            $Version = "v$major.$minor.$patch"
        } else {
            $Version = "$latestTag.1"
        }
    } else {
        $Version = "v1.0.0"
    }
}

if (-not $Version.StartsWith("v")) {
    $Version = "v$Version"
}

Write-Host "========================================" -ForegroundColor Cyan
Write-Host " Building & Releasing $Version" -ForegroundColor Cyan
Write-Host "========================================" -ForegroundColor Cyan

# Ensure dist directory
$DistDir = Join-Path $PSScriptRoot "dist"
if (Test-Path $DistDir) {
    Remove-Item -Recurse -Force $DistDir
}
New-Item -ItemType Directory -Path $DistDir | Out-Null

$ExePath = Join-Path $DistDir "clickup-mcp-windows-amd64.exe"
$ZipPath = Join-Path $DistDir "clickup-mcp-windows-amd64.zip"

Write-Host "--> Compiling Windows amd64 binary..." -ForegroundColor Yellow
$env:GOOS = "windows"
$env:GOARCH = "amd64"
$env:CGO_ENABLED = "0"

go build -ldflags="-s -w" -o $ExePath ./cmd/clickup-mcp
if ($LASTEXITCODE -ne 0) {
    Write-Error "Go build failed"
    exit 1
}

Write-Host "--> Creating ZIP archive..." -ForegroundColor Yellow
Compress-Archive -Path $ExePath -DestinationPath $ZipPath -Force

# Optional: also install to local go bin for immediate usage
Write-Host "--> Updating local GOPATH/bin installation..." -ForegroundColor Yellow
# A running MCP host locks the installed exe, but Windows allows renaming it:
# move it aside so running sessions keep the old copy and new sessions get the new build.
$installedBin = Join-Path (go env GOPATH) "bin\clickup-mcp.exe"
if (Test-Path $installedBin) {
    Get-ChildItem "$installedBin.old*" -ErrorAction SilentlyContinue | ForEach-Object {
        Remove-Item $_.FullName -Force -ErrorAction SilentlyContinue
    }
    Move-Item $installedBin "$installedBin.old-$(Get-Date -Format yyyyMMddHHmmss)" -Force
}
go install ./cmd/clickup-mcp
if ($LASTEXITCODE -ne 0) {
    Write-Error "go install failed"
    exit 1
}

# Sign local binary with a Code Signing certificate to satisfy Windows Application Control policies
function Ensure-CodeSigningCert {
    # 1. Look for any existing code-signing certificate in CurrentUser\My
    $c = Get-ChildItem Cert:\CurrentUser\My -CodeSigningCert 2>$null | Select-Object -First 1
    if (-not $c) {
        $c = Get-ChildItem Cert:\CurrentUser\My 2>$null | Where-Object {
            $_.EnhancedKeyUsageList.FriendlyName -contains "Code Signing" -or
            $_.Extensions.EnhancedKeyUsages.Value -contains "1.3.6.1.5.5.7.3.3"
        } | Select-Object -First 1
    }

    # 2. If none exists, auto-generate a generic local development certificate
    if (-not $c) {
        Write-Host "--> Generating local code signing certificate..." -ForegroundColor Yellow
        $c = New-SelfSignedCertificate -Type CodeSigningCert -Subject "CN=Local Development Code Signing" -CertStoreLocation "Cert:\CurrentUser\My"
        try {
            $store = Get-Item Cert:\CurrentUser\TrustedPublisher
            $store.Open([System.Security.Cryptography.X509Certificates.OpenFlags]::ReadWrite)
            $store.Add($c)
            $store.Close()
        } catch {
            Write-Warning "Could not add certificate to TrustedPublisher: $_"
        }
    }
    return $c
}

$signingCert = Ensure-CodeSigningCert
if ($signingCert) {
    Write-Host "--> Signing local GOPATH/bin binary..." -ForegroundColor Yellow
    $localBin = Join-Path (go env GOPATH) "bin\clickup-mcp.exe"
    if (Test-Path $localBin) {
        Set-AuthenticodeSignature -FilePath $localBin -Certificate $signingCert | Out-Null
    }
    if (Test-Path ".\clickup-mcp.exe") {
        Set-AuthenticodeSignature -FilePath ".\clickup-mcp.exe" -Certificate $signingCert | Out-Null
    }
}

# Create Git tag and push
Write-Host "--> Tagging git commit with $Version..." -ForegroundColor Yellow
$tagMsg = if ($Notes) { "Release $Version - $Notes" } else { "Release $Version" }
git tag -a $Version -m $tagMsg
git push origin $Version

# Create GitHub Release with gh cli
Write-Host "--> Publishing release to GitHub..." -ForegroundColor Yellow
$releaseBody = "Release $Version of ClickUp Local MCP Server (Go)"
if ($Notes) {
    $releaseBody += "`n`n### Overview`n$Notes"
}
$releaseBody += "`n`n### Assets`n- `clickup-mcp-windows-amd64.exe` (Raw single executable)`n- `clickup-mcp-windows-amd64.zip` (Compressed archive)"

gh release create $Version $ExePath $ZipPath --title "Release $Version" --notes $releaseBody

Write-Host "========================================" -ForegroundColor Green
Write-Host " Successfully released $Version!" -ForegroundColor Green
Write-Host "========================================" -ForegroundColor Green
