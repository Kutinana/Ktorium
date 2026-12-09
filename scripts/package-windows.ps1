param(
    [Parameter(Mandatory = $true)]
    [ValidatePattern('^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?(\+[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?\z', Options = 'None')]
    [string]$Tag,

    [Parameter(Mandatory = $true)]
    [string]$OutputDirectory
)

$ErrorActionPreference = 'Stop'
$output = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($OutputDirectory)
. (Join-Path $PSScriptRoot 'windows-build.ps1')
$version = $Tag.Substring(1)
$numericVersion = ($version -split '[-+]', 2)[0] + '.0'
if (($version -split '\+', 2)[0] -match '^[^-]+-([0-9A-Za-z-]+\.)*0[0-9]+(\.|$)') {
    throw 'Numeric prerelease identifiers must not have leading zeros.'
}
$baseName = "Ktorium-$Tag-windows-amd64"
$name = "$baseName.zip"
$setupName = "$baseName-setup"
$archive = Join-Path $output $name
$installer = Join-Path $output "$setupName.exe"
foreach ($file in $archive, $installer) {
    if (Test-Path -LiteralPath $file) {
        throw "Choose an output directory without $(Split-Path $file -Leaf)."
    }
}

if ($env:ISCC) {
    $iscc = $env:ISCC
} else {
    $iscc = (Get-Command ISCC.exe -CommandType Application -ErrorAction SilentlyContinue | Select-Object -First 1).Source
    if (-not $iscc) {
        foreach ($root in ${env:ProgramFiles(x86)}, (Join-Path $env:LOCALAPPDATA 'Programs')) {
            if ($root) {
                $candidate = Join-Path $root 'Inno Setup 6/ISCC.exe'
                if (Test-Path -LiteralPath $candidate -PathType Leaf) {
                    $iscc = $candidate
                    break
                }
            }
        }
    }
}
if (-not $iscc -or -not (Test-Path -LiteralPath $iscc -PathType Leaf)) {
    throw 'ISCC.exe not found. Install Inno Setup 6 (winget install JRSoftware.InnoSetup) or set ISCC to its executable path.'
}

$suffix = [Guid]::NewGuid().ToString('N')
$work = Join-Path $output ".ktorium-windows-$suffix"
$payload = Join-Path $work 'payload'
$icons = Join-Path $work 'icons'
try {
    Build-WindowsPayload -Tag $Tag -Payload $payload -Icons $icons
    $temporaryArchive = Join-Path $work $name
    Compress-Archive -Path (Join-Path $payload '*') -DestinationPath $temporaryArchive
    & $iscc "/DAppVersion=$version" "/DNumericVersion=$numericVersion" "/DPayloadDir=$payload" "/DIconDir=$icons" "/DOutputDir=$work" "/DOutputBaseFilename=$setupName" (Join-Path $PSScriptRoot 'windows-installer.iss')
    if ($LASTEXITCODE -ne 0) { throw 'Building the Windows installer failed.' }
    Move-Item -LiteralPath $temporaryArchive -Destination $archive
    Move-Item -LiteralPath (Join-Path $work "$setupName.exe") -Destination $installer
    Write-Output "Built $archive"
    Write-Output "Built $installer"
} finally {
    Remove-PackagingDirectory $work
}
