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
if (($version -split '\+', 2)[0] -match '^[^-]+-([0-9A-Za-z-]+\.)*0[0-9]+(\.|$)') {
    throw 'Numeric prerelease identifiers must not have leading zeros.'
}
$name = "Ktorium-$Tag-windows-amd64.zip"
$archive = Join-Path $output $name
if (Test-Path -LiteralPath $archive) {
    throw "Choose an output directory without $name."
}

# Build a copy of the main package so the release's version resource does not
# overwrite the committed .syso files. Go ignores dot-prefixed directories in ./...
$suffix = [Guid]::NewGuid().ToString('N')
$stage = Join-Path $project "cmd/.ktorium-windows-$suffix"
$work = Join-Path $output ".ktorium-windows-$suffix"
$payload = Join-Path $work 'payload'
$savedGOOS, $savedGOARCH, $savedCGO = $env:GOOS, $env:GOARCH, $env:CGO_ENABLED

try {
    New-Item -ItemType Directory -Path $stage, $payload | Out-Null
    Copy-Item -Path (Join-Path $project 'cmd/ktorium/*') -Destination $stage -Recurse

    # go run must build the generator for the runner, even if invoked in a cross-build shell.
    $env:GOOS = $env:GOARCH = $null
    $env:CGO_ENABLED = '0'
    Push-Location -LiteralPath $stage
    try {
        & go run ./winres/gen.go -version $Tag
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
    Move-Item -LiteralPath $temporaryArchive -Destination $archive
    Write-Output "Built $archive"
} finally {
    $env:GOOS, $env:GOARCH, $env:CGO_ENABLED = $savedGOOS, $savedGOARCH, $savedCGO
    Remove-Item -LiteralPath $stage, $work -Recurse -Force -ErrorAction SilentlyContinue
}
