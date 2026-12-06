param([string]$Path)

$ErrorActionPreference = 'Stop'
$LaunchArgs = @()
if ($Path) {
    $LaunchArgs = @((Resolve-Path -LiteralPath $Path).ProviderPath)
}
$PreviousCgo = $env:CGO_ENABLED
$PreviousOS = $env:GOOS
$PreviousArch = $env:GOARCH

Push-Location -LiteralPath $PSScriptRoot
try {
    $env:CGO_ENABLED = '0'
    $env:GOOS = 'windows'
    $env:GOARCH = 'amd64'
    New-Item -ItemType Directory -Force -Path 'dist' | Out-Null
    & go build -ldflags '-H=windowsgui' -o 'dist/ktory-lab.exe' './cmd/ktory-lab'
    if ($LASTEXITCODE -ne 0) {
        exit $LASTEXITCODE
    }
    & '.\dist\ktory-lab.exe' @LaunchArgs
} finally {
    $env:CGO_ENABLED = $PreviousCgo
    $env:GOOS = $PreviousOS
    $env:GOARCH = $PreviousArch
    Pop-Location
}
