function Get-MSIXSdkDirectory {
    if ($env:MAKEAPPX_DIR) {
        $directory = $env:MAKEAPPX_DIR
    } else {
        $root = Join-Path ${env:ProgramFiles(x86)} 'Windows Kits/10/bin'
        $directory = Get-ChildItem -LiteralPath $root -Directory |
            Where-Object { $_.Name -match '^\d+\.\d+\.\d+\.\d+$' } |
            Sort-Object { [version]$_.Name } -Descending |
            ForEach-Object { Join-Path $_.FullName 'x64' } |
            Where-Object { (Test-Path (Join-Path $_ 'makeappx.exe') -PathType Leaf) -and (Test-Path (Join-Path $_ 'makepri.exe') -PathType Leaf) } |
            Select-Object -First 1
    }
    if (-not $directory -or -not (Test-Path (Join-Path $directory 'makeappx.exe') -PathType Leaf) -or
        -not (Test-Path (Join-Path $directory 'makepri.exe') -PathType Leaf)) {
        throw 'makeappx.exe and makepri.exe not found. Install the Windows SDK or set MAKEAPPX_DIR to its x64 tools directory.'
    }
    return (Resolve-Path -LiteralPath $directory).ProviderPath
}
