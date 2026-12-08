param(
    [Parameter(Mandatory = $true)]
    [ValidatePattern('^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?(\+[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?\z', Options = 'None')]
    [string]$Tag,

    [Parameter(Mandatory = $true)]
    [string]$OutputDirectory
)

$ErrorActionPreference = 'Stop'
$output = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($OutputDirectory)
$project = Split-Path $PSScriptRoot -Parent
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

# Build a copy of the main package so the release's version resource does not
# overwrite the committed .syso files. Go ignores dot-prefixed directories in ./...
$suffix = [Guid]::NewGuid().ToString('N')
$stage = Join-Path $project "cmd/.ktorium-windows-$suffix"
$work = Join-Path $output ".ktorium-windows-$suffix"
$payload = Join-Path $work 'payload'
$icons = Join-Path $work 'icons'
$savedGOOS, $savedGOARCH, $savedCGO = $env:GOOS, $env:GOARCH, $env:CGO_ENABLED

try {
    New-Item -ItemType Directory -Path $stage, $payload | Out-Null
    Copy-Item -Path (Join-Path $project 'cmd/ktorium/*') -Destination $stage -Recurse

    # go run must build the generator for the runner, even if invoked in a cross-build shell.
    $env:GOOS = $env:GOARCH = $null
    $env:CGO_ENABLED = '0'
    Push-Location -LiteralPath $stage
    try {
        & go run ./winres/gen.go -version $Tag -icons $icons
        if ($LASTEXITCODE -ne 0) { throw 'Generating Windows resources failed.' }

        $env:GOOS = 'windows'
        $env:GOARCH = 'amd64'
        $executable = Join-Path $payload 'Ktorium.exe'
        $linkerFlags = "-s -w -H=windowsgui -X main.releaseVersion=$Tag -X github.com/egoist/mygo.production=1"
        & go build -trimpath -ldflags $linkerFlags -o $executable .
        if ($LASTEXITCODE -ne 0) { throw 'Building Ktorium.exe failed.' }
    } finally {
        Pop-Location
    }

    $metadata = (Get-Item -LiteralPath $executable).VersionInfo
    if ($metadata.ProductName -cne 'Ktorium' -or $metadata.FileVersion -cne $version -or $metadata.ProductVersion -cne $version) {
        throw "Unexpected Windows version resources in Ktorium.exe for $Tag."
    }
    Copy-Item -LiteralPath (Join-Path $project 'LICENSE') -Destination $payload
    Copy-Item -LiteralPath (Join-Path $project 'data/licenses') -Destination $payload -Recurse
    $temporaryArchive = Join-Path $work $name
    Compress-Archive -Path (Join-Path $payload '*') -DestinationPath $temporaryArchive
    & $iscc "/DAppVersion=$version" "/DNumericVersion=$numericVersion" "/DPayloadDir=$payload" "/DIconDir=$icons" "/DOutputDir=$work" "/DOutputBaseFilename=$setupName" (Join-Path $PSScriptRoot 'windows-installer.iss')
    if ($LASTEXITCODE -ne 0) { throw 'Building the Windows installer failed.' }
    Move-Item -LiteralPath $temporaryArchive -Destination $archive
    Move-Item -LiteralPath (Join-Path $work "$setupName.exe") -Destination $installer
    Write-Output "Built $archive"
    Write-Output "Built $installer"
} finally {
    $env:GOOS, $env:GOARCH, $env:CGO_ENABLED = $savedGOOS, $savedGOARCH, $savedCGO
    Remove-Item -LiteralPath $stage, $work -Recurse -Force -ErrorAction SilentlyContinue
}
