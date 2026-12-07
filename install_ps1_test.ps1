#Requires -Version 5.1
# Pester v5 tests for install.ps1 against an offline file:// mirror.

BeforeAll {
    $script:Installer = Join-Path $PSScriptRoot 'install.ps1'

    function New-FakeWindowsRelease {
        param(
            [Parameter(Mandatory = $true)][string]$Root,
            [Parameter(Mandatory = $true)][string]$Version,
            [bool]$Tamper = $false
        )
        $rawArch = if ($env:PROCESSOR_ARCHITEW6432) { $env:PROCESSOR_ARCHITEW6432 } else { $env:PROCESSOR_ARCHITECTURE }
        $arch = if ($rawArch -and $rawArch.ToUpperInvariant() -eq 'ARM64') { 'arm64' } else { 'amd64' }
        $target = "windows-$arch"

        $verDir = Join-Path $Root "v$Version"
        New-Item -ItemType Directory -Path $verDir -Force | Out-Null

        $stage = Join-Path $Root "stage-$Version"
        $pkgDir = Join-Path $stage "stocky-$Version-$target"
        New-Item -ItemType Directory -Path $pkgDir -Force | Out-Null
        Set-Content -LiteralPath (Join-Path $pkgDir 'stocky.exe') -Value "stub-$Version" -Encoding Ascii

        $archive = "stocky-$Version-$target.zip"
        $zipPath = Join-Path $verDir $archive
        Compress-Archive -Path $pkgDir -DestinationPath $zipPath -Force

        $hash = (Get-FileHash -LiteralPath $zipPath -Algorithm SHA256).Hash.ToLowerInvariant()
        if ($Tamper) {
            $hash = '0' * 64
        }
        $sums = @(
            "$('2' * 64)  stocky-share-$Version-linux-amd64.tar.gz"
            "$hash  $archive"
            "$('1' * 64)  stocky-$Version-other.zip"
        ) -join "`n"
        Set-Content -LiteralPath (Join-Path $verDir 'SHA256SUMS') -Value $sums -Encoding Ascii
        # UriKind.Absolute gives file:///C:/... on Windows and file:///tmp/... on
        # Linux/macOS pwsh. An empty URL would make install.ps1 fall back to the
        # live GitHub release, so fail loudly instead.
        $uri = [System.Uri]::new([System.IO.Path]::GetFullPath($Root), [System.UriKind]::Absolute).AbsoluteUri
        if ($uri -notlike 'file:///*') {
            throw "fake release mirror is not a file:// URL: '$uri'"
        }
        return $uri
    }
}

Describe 'install.ps1' {
    It 'installs and verifies checksum while ignoring stocky-share entries' {
        $mirror = Join-Path $TestDrive 'mirror-ok'
        $installDir = Join-Path $TestDrive 'bin-ok'
        $baseUrl = New-FakeWindowsRelease -Root $mirror -Version '9.8.7'

        $env:STOCKY_BASE_URL = $baseUrl
        try {
            $out = (& $script:Installer -Version 'v9.8.7' -Dir $installDir) -join "`n"
        } finally {
            Remove-Item Env:STOCKY_BASE_URL -ErrorAction SilentlyContinue
        }

        $out | Should -Match 'SHA-256 verified'
        $out | Should -Match 'Installed stocky 9\.8\.7'
        Test-Path -LiteralPath (Join-Path $installDir 'stocky.exe') | Should -BeTrue
    }

    It 'refuses installation on checksum mismatch' {
        $mirror = Join-Path $TestDrive 'mirror-bad'
        $installDir = Join-Path $TestDrive 'bin-bad'
        $baseUrl = New-FakeWindowsRelease -Root $mirror -Version '9.8.7' -Tamper $true

        $env:STOCKY_BASE_URL = $baseUrl
        try {
            { & $script:Installer -Version '9.8.7' -Dir $installDir } | Should -Throw '*Checksum mismatch*'
        } finally {
            Remove-Item Env:STOCKY_BASE_URL -ErrorAction SilentlyContinue
        }
        Test-Path -LiteralPath $installDir | Should -BeFalse
    }

    It 'downloads and installs nothing on -DryRun' {
        $installDir = Join-Path $TestDrive 'bin-dry'
        $env:STOCKY_BASE_URL = 'file:///nonexistent'
        try {
            $out = (& $script:Installer -Version '9.8.7' -Dir $installDir -DryRun) -join "`n"
        } finally {
            Remove-Item Env:STOCKY_BASE_URL -ErrorAction SilentlyContinue
        }
        $out | Should -Match 'Dry run'
        Test-Path -LiteralPath $installDir | Should -BeFalse
    }

    It 'rejects invalid versions' {
        $installDir = Join-Path $TestDrive 'bin-inv'
        $env:STOCKY_BASE_URL = 'file:///nonexistent'
        try {
            { & $script:Installer -Version '9.8.7/../../evil' -Dir $installDir -DryRun } | Should -Throw '*Invalid version*'
            { & $script:Installer -Version '1.2' -Dir $installDir -DryRun } | Should -Throw '*Invalid version*'
        } finally {
            Remove-Item Env:STOCKY_BASE_URL -ErrorAction SilentlyContinue
        }
    }
}
