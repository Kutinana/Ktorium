param(
    [Parameter(Mandatory = $true)]
    [ValidatePattern('^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?(\+[0-9A-Za-z-]+(\.[0-9A-Za-z-]+)*)?\z', Options = 'None')]
    [string]$Tag,

    [Parameter(Mandatory = $true)]
    [ValidateRange(1, 4294967295)]
    [long]$StoreBuildNumber,

    [Parameter(Mandatory = $true)]
    [string]$OutputDirectory
)

$ErrorActionPreference = 'Stop'
. (Join-Path $PSScriptRoot 'windows-build.ps1')
. (Join-Path $PSScriptRoot 'msix/sdk.ps1')

# Run numbers are shared by all Release tags and stay fixed across retries.
# Keep the tag for About and the EXE. Only the MSIX identity uses this counter.
$numericVersion = '1.{0}.{1}.0' -f ($StoreBuildNumber -shr 16), ($StoreBuildNumber -band 65535)
Write-Output "Microsoft Store version $numericVersion for $Tag (Release run $StoreBuildNumber)"

$output = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($OutputDirectory)
$name = "Ktorium-$Tag-windows-x64.msix"
$package = Join-Path $output $name
if (Test-Path -LiteralPath $package) {
    throw "Choose an output directory without $name."
}
$sdk = Get-MSIXSdkDirectory
$makeappx = Join-Path $sdk 'makeappx.exe'
$makepri = Join-Path $sdk 'makepri.exe'
$identity = Get-Content -LiteralPath (Join-Path $PSScriptRoot 'msix/identity.json') -Raw -Encoding UTF8 | ConvertFrom-Json
foreach ($field in 'name', 'publisher', 'publisherDisplayName') {
    if ($identity.$field -isnot [string] -or [string]::IsNullOrWhiteSpace($identity.$field)) {
        throw "Missing identity.json field: $field"
    }
}

$work = Join-Path $output ".ktorium-msix-$([Guid]::NewGuid().ToString('N'))"
$payload = Join-Path $work 'payload'
try {
    Build-WindowsPayload -Tag $Tag -Payload $payload -Assets (Join-Path $payload 'Assets')

    # XML-escape the Partner Center identity fields, including distinguished names.
    $manifest = Get-Content -LiteralPath (Join-Path $PSScriptRoot 'msix/AppxManifest.xml') -Raw -Encoding UTF8
    $manifest = $manifest.Replace('@NAME@', [Security.SecurityElement]::Escape($identity.name)).
        Replace('@PUBLISHER@', [Security.SecurityElement]::Escape($identity.publisher)).
        Replace('@PUBLISHER_DISPLAY_NAME@', [Security.SecurityElement]::Escape($identity.publisherDisplayName)).
        Replace('@VERSION@', $numericVersion)
    $manifestPath = Join-Path $payload 'AppxManifest.xml'
    [IO.File]::WriteAllText($manifestPath, $manifest, (New-Object Text.UTF8Encoding($false)))

    $config = Join-Path $work 'priconfig.xml'
    & $makepri createconfig /cf $config /dq en-US /o
    if ($LASTEXITCODE -ne 0) { throw 'Creating PRI configuration failed.' }
    # Keep every scale in the single package's resource index, rather than
    # generating separate resource-package indexes for each scale.
    [xml]$priConfig = Get-Content -LiteralPath $config -Raw
    $null = $priConfig.resources.RemoveChild($priConfig.resources.packaging)
    $priConfig.Save($config)
    $pri = Join-Path $work 'resources.pri'
    & $makepri new /pr $payload /cf $config /mn $manifestPath /of $pri /o
    if ($LASTEXITCODE -ne 0) { throw 'Generating MSIX resources.pri failed.' }
    Move-Item -LiteralPath $pri -Destination $payload
    $temporaryPackage = Join-Path $work $name
    & $makeappx pack /d $payload /p $temporaryPackage /o
    if ($LASTEXITCODE -ne 0) { throw 'Building the unsigned MSIX failed.' }
    Move-Item -LiteralPath $temporaryPackage -Destination $package
    Write-Output "Built $package"
} finally {
    Remove-PackagingDirectory $work
}
