<#
.SYNOPSIS
    Install stocky.exe from a stocky-cli GitHub release on Windows.
.DESCRIPTION
    Downloads the Windows release zip for this CPU architecture (amd64 or arm64),
    verifies it against SHA256SUMS using Get-FileHash (always) and optionally
    its GitHub build attestation (STOCKY_VERIFY_ATTESTATION=1), and installs
    stocky.exe atomically. Compatible with Windows PowerShell 5.1 and PowerShell 7+.
.NOTES
    Author:        0xWulf (dev@0xwulf.dev)
    Project:       https://github.com/hexawulf/stocky-cli
    Date modified: 2026-12-07
.EXAMPLE
    irm https://linux-machine.com/install.ps1 | iex
.EXAMPLE
    .\install.ps1 -Version 1.0.0 -Dir "$env:LOCALAPPDATA\Programs\stocky" -AddToPath
.EXAMPLE
    .\install.ps1 -DryRun
#>
[CmdletBinding()]
param(
    [string]$Version = $env:STOCKY_VERSION,
    [string]$Dir = $env:STOCKY_INSTALL_DIR,
    [switch]$AddToPath,
    [switch]$DryRun
)

Set-StrictMode -Version Latest
$ErrorActionPreference = 'Stop'

function Get-StockyArch {
    [CmdletBinding()]
    param()
    $raw = $env:PROCESSOR_ARCHITEW6432
    if ([string]::IsNullOrWhiteSpace($raw)) {
        $raw = $env:PROCESSOR_ARCHITECTURE
    }
    if ([string]::IsNullOrWhiteSpace($raw)) {
        try {
            $raw = [System.Runtime.InteropServices.RuntimeInformation]::OSArchitecture.ToString()
        } catch {
            $raw = ''
        }
    }
    switch ($raw.ToUpperInvariant()) {
        'AMD64' { return 'amd64' }
        'X64'   { return 'amd64' }
        'ARM64' { return 'arm64' }
        default { throw "Unsupported Windows architecture: $raw (supported: amd64, arm64)" }
    }
}

function Resolve-LatestStockyVersion {
    [CmdletBinding()]
    param(
        [Parameter(Mandatory = $true)]
        [string]$LatestUrl
    )
    [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
    $req = [System.Net.HttpWebRequest]::Create($LatestUrl)
    $req.AllowAutoRedirect = $true
    $req.Method = 'HEAD'
    $req.UserAgent = 'stocky-installer'
    $resp = $req.GetResponse()
    try {
        $finalUrl = $resp.ResponseUri.AbsoluteUri
    } finally {
        $resp.Close()
    }
    if ($finalUrl -match '/tag/v([0-9]+\.[0-9]+\.[0-9]+)$') {
        return $Matches[1]
    }
    throw "Could not resolve the latest release version from $LatestUrl (got $finalUrl)"
}

function Copy-StockyAsset {
    [CmdletBinding()]
    param(
        [Parameter(Mandatory = $true)]
        [string]$Uri,
        [Parameter(Mandatory = $true)]
        [string]$Destination,
        [bool]$AllowFileScheme = $false
    )
    $parsed = [System.Uri]$Uri
    if ($parsed.Scheme -eq 'file') {
        if (-not $AllowFileScheme) {
            throw "file:// URLs are only allowed when STOCKY_BASE_URL is set"
        }
        Copy-Item -LiteralPath $parsed.LocalPath -Destination $Destination -Force
        return
    }
    if ($parsed.Scheme -ne 'https') {
        throw "Refusing non-HTTPS download URL: $Uri"
    }
    [Net.ServicePointManager]::SecurityProtocol = [Net.ServicePointManager]::SecurityProtocol -bor [Net.SecurityProtocolType]::Tls12
    Invoke-WebRequest -UseBasicParsing -Uri $Uri -OutFile $Destination
}

function Get-ExpectedChecksum {
    [CmdletBinding()]
    param(
        [Parameter(Mandatory = $true)]
        [string]$SumsPath,
        [Parameter(Mandatory = $true)]
        [string]$ArchiveName
    )
    foreach ($line in Get-Content -LiteralPath $SumsPath) {
        if ($line -match '^\s*([0-9a-fA-F]{64})\s+\*?(\S+)\s*$') {
            if ($Matches[2] -eq $ArchiveName) {
                return $Matches[1].ToLowerInvariant()
            }
        }
    }
    throw "$ArchiveName is not listed in SHA256SUMS"
}

function Invoke-StockyInstall {
    [CmdletBinding()]
    param(
        [string]$InstallVersion,
        [string]$InstallDir,
        [switch]$UpdateUserPath,
        [switch]$IsDryRun
    )
    $repo = 'hexawulf/stocky-cli'
    $defaultBase = "https://github.com/$repo/releases"
    $customBase = $env:STOCKY_BASE_URL
    $allowFile = -not [string]::IsNullOrWhiteSpace($customBase)
    $base = if ($allowFile) { $customBase.TrimEnd('/') } else { "$defaultBase/download" }

    $arch = Get-StockyArch
    $target = "windows-$arch"

    if ([string]::IsNullOrWhiteSpace($InstallVersion)) {
        if ($allowFile) {
            throw 'STOCKY_BASE_URL requires -Version'
        }
        Write-Output '==> Resolving the latest release'
        $InstallVersion = Resolve-LatestStockyVersion -LatestUrl "$defaultBase/latest"
    }
    $InstallVersion = $InstallVersion.TrimStart('v')
    if ($InstallVersion -notmatch '^[0-9]+\.[0-9]+\.[0-9]+$') {
        throw "Invalid version '$InstallVersion' (expected X.Y.Z)"
    }

    if ([string]::IsNullOrWhiteSpace($InstallDir)) {
        if ([string]::IsNullOrWhiteSpace($env:LOCALAPPDATA)) {
            throw 'LOCALAPPDATA is not set; pass -Dir'
        }
        $InstallDir = Join-Path $env:LOCALAPPDATA 'Programs\stocky'
    }

    $archive = "stocky-$InstallVersion-$target.zip"
    $archiveUrl = "$base/v$InstallVersion/$archive"
    $sumsUrl = "$base/v$InstallVersion/SHA256SUMS"
    $dstExe = Join-Path $InstallDir 'stocky.exe'

    Write-Output "==> stocky-cli v$InstallVersion for $target"
    Write-Output "==> Archive:    $archiveUrl"
    Write-Output "==> Install to: $dstExe"

    if ($IsDryRun) {
        Write-Output 'Dry run: nothing downloaded or installed'
        return
    }

    $tmpDir = Join-Path ([System.IO.Path]::GetTempPath()) ("stocky-install-" + [System.Guid]::NewGuid().ToString('N'))
    New-Item -ItemType Directory -Path $tmpDir -Force | Out-Null
    try {
        $archivePath = Join-Path $tmpDir $archive
        $sumsPath = Join-Path $tmpDir 'SHA256SUMS'
        Copy-StockyAsset -Uri $archiveUrl -Destination $archivePath -AllowFileScheme $allowFile
        Copy-StockyAsset -Uri $sumsUrl -Destination $sumsPath -AllowFileScheme $allowFile

        $want = Get-ExpectedChecksum -SumsPath $sumsPath -ArchiveName $archive
        $got = (Get-FileHash -LiteralPath $archivePath -Algorithm SHA256).Hash.ToLowerInvariant()
        if ($got -ne $want) {
            throw "Checksum mismatch for $archive (got $got, want $want)"
        }
        Write-Output 'SHA-256 verified'

        if ($env:STOCKY_VERIFY_ATTESTATION -eq '1') {
            $gh = Get-Command gh -ErrorAction SilentlyContinue
            if (-not $gh) {
                throw 'STOCKY_VERIFY_ATTESTATION=1 requires the GitHub CLI (gh)'
            }
            & $gh.Source attestation verify $archivePath --repo $repo | Out-Null
            if ($LASTEXITCODE -ne 0) {
                throw 'GitHub build attestation did not verify'
            }
            Write-Output 'Build attestation verified'
        }

        $unpackDir = Join-Path $tmpDir 'unpack'
        Expand-Archive -LiteralPath $archivePath -DestinationPath $unpackDir -Force
        $srcExe = Join-Path (Join-Path $unpackDir "stocky-$InstallVersion-$target") 'stocky.exe'
        if (-not (Test-Path -LiteralPath $srcExe)) {
            throw 'Archive has no stocky.exe binary'
        }

        New-Item -ItemType Directory -Path $InstallDir -Force | Out-Null
        $oldVer = ''
        if (Test-Path -LiteralPath $dstExe) {
            try {
                $verOut = & $dstExe version 2>$null
                if ($verOut -match '^stocky\s+(\S+)') {
                    $oldVer = $Matches[1]
                }
            } catch {
                $oldVer = ''
            }
        }

        $tmpExe = Join-Path $InstallDir (".stocky.tmp." + $PID + ".exe")
        Copy-Item -LiteralPath $srcExe -Destination $tmpExe -Force
        Move-Item -LiteralPath $tmpExe -Destination $dstExe -Force

        if (-not [string]::IsNullOrWhiteSpace($oldVer) -and $oldVer -ne $InstallVersion) {
            Write-Output "Upgraded stocky $oldVer -> $InstallVersion`: $dstExe"
        } else {
            Write-Output "Installed stocky $InstallVersion`: $dstExe"
        }

        $userPath = [Environment]::GetEnvironmentVariable('Path', 'User')
        $parts = @()
        if (-not [string]::IsNullOrWhiteSpace($userPath)) {
            $parts = $userPath.Split(';') | Where-Object { -not [string]::IsNullOrWhiteSpace($_) }
        }
        $normDir = $InstallDir.TrimEnd('\')
        $onPath = $false
        foreach ($p in $parts) {
            if ($p.TrimEnd('\') -ieq $normDir) {
                $onPath = $true
                break
            }
        }
        if ($UpdateUserPath -and -not $onPath) {
            $newPath = if ($parts.Count -gt 0) { ($parts + $InstallDir) -join ';' } else { $InstallDir }
            [Environment]::SetEnvironmentVariable('Path', $newPath, 'User')
            Write-Output "Added $InstallDir to your User PATH (open a new shell to use 'stocky')"
        } elseif (-not $onPath) {
            Write-Output "Note: $InstallDir is not on your User PATH. Re-run with -AddToPath or add it manually."
        }

        Write-Output ''
        Write-Output 'Try it:     stocky -o my-machine.png'
        Write-Output "Uninstall:  Remove-Item '$dstExe'"
    } finally {
        if (Test-Path -LiteralPath $tmpDir) {
            Remove-Item -LiteralPath $tmpDir -Recurse -Force -ErrorAction SilentlyContinue
        }
    }
}

Invoke-StockyInstall -InstallVersion $Version -InstallDir $Dir -UpdateUserPath:$AddToPath -IsDryRun:$DryRun
