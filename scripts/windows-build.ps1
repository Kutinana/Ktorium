# Shared staged Windows GUI build. The caller owns the payload/work directory.
function Build-WindowsPayload {
    param(
        [string]$Tag,
        [string]$Payload,
        [string]$Icons,
        [string]$Assets
    )

    $project = Split-Path $PSScriptRoot -Parent
    $stage = Join-Path $project "cmd/.ktorium-windows-$([Guid]::NewGuid().ToString('N'))"
    $savedGOOS, $savedGOARCH, $savedCGO = $env:GOOS, $env:GOARCH, $env:CGO_ENABLED
    try {
        # Go ignores dot-prefixed directories in ./...; do not overwrite the
        # checked-in .syso files when generating the release version resource.
        New-Item -ItemType Directory -Path $stage, $Payload | Out-Null
        Copy-Item -Path (Join-Path $project 'cmd/ktorium/*') -Destination $stage -Recurse

        # Run the generator for the runner, even in a cross-build shell.
        $env:GOOS = $env:GOARCH = $null
        $env:CGO_ENABLED = '0'
        Push-Location -LiteralPath $stage
        try {
            $resourceArgs = @('-version', $Tag)
            if ($Icons) { $resourceArgs += @('-icons', $Icons) }
            if ($Assets) { $resourceArgs += @('-msix', $Assets) }
            & go run ./winres/gen.go @resourceArgs
            if ($LASTEXITCODE -ne 0) { throw 'Generating Windows resources failed.' }

            $env:GOOS = 'windows'
            $env:GOARCH = 'amd64'
            $executable = Join-Path $Payload 'Ktorium.exe'
            $linkerFlags = "-s -w -H=windowsgui -X main.releaseVersion=$Tag -X github.com/egoist/mygo.production=1"
            if ($Assets) { $linkerFlags += ' -X main.distribution=store' }
            & go build -trimpath -ldflags $linkerFlags -o $executable .
            if ($LASTEXITCODE -ne 0) { throw 'Building Ktorium.exe failed.' }
        } finally {
            Pop-Location
        }

        $version = $Tag.Substring(1)
        $metadata = (Get-Item -LiteralPath $executable).VersionInfo
        if ($metadata.ProductName -cne 'Ktorium' -or $metadata.FileVersion -cne $version -or $metadata.ProductVersion -cne $version) {
            throw "Unexpected Windows version resources in Ktorium.exe for $Tag."
        }
        Copy-Item -LiteralPath (Join-Path $project 'LICENSE') -Destination $Payload
        $licenseDir = $Payload
        if ($Assets) {
            $licenseDir = Join-Path $Payload 'data'
            New-Item -ItemType Directory -Path $licenseDir | Out-Null
        }
        Copy-Item -LiteralPath (Join-Path $project 'data/licenses') -Destination $licenseDir -Recurse
    } finally {
        $env:GOOS, $env:GOARCH, $env:CGO_ENABLED = $savedGOOS, $savedGOARCH, $savedCGO
        Remove-PackagingDirectory $stage
    }
}

# Remove only the unique staging directory we created, never a redirected path.
function Remove-PackagingDirectory([string]$Path) {
    if (Test-Path -LiteralPath $Path) {
        $resolved = (Resolve-Path -LiteralPath $Path).ProviderPath
        if ($resolved -ne [IO.Path]::GetFullPath($Path) -or
            ((Get-Item -LiteralPath $Path).Attributes -band [IO.FileAttributes]::ReparsePoint)) {
            throw "Unexpected staging directory: $resolved"
        }
        Remove-Item -LiteralPath $resolved -Recurse -Force
    }
}
