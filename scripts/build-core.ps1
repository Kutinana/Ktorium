$ErrorActionPreference = 'Stop'

$ProjectDir = Split-Path -Parent $PSScriptRoot
$CoreDir = Join-Path $ProjectDir 'core'
$TargetDir = Join-Path $CoreDir 'target'
$Embedded = 'cmd/ktorium/ktory_core.wasm'

Push-Location -LiteralPath $CoreDir
try {
    # Windows PowerShell 5.1 turns cargo's progress output on stderr into
    # terminating errors under 'Stop' when output is redirected.
    & {
        $ErrorActionPreference = 'Continue'
        & cargo build --locked --release --target wasm32-unknown-unknown --lib --target-dir $TargetDir
    }
    if ($LASTEXITCODE -ne 0) {
        exit $LASTEXITCODE
    }
    $Wasm = Join-Path $TargetDir 'wasm32-unknown-unknown/release/ktory_core_host.wasm'
    Copy-Item -LiteralPath $Wasm -Destination (Join-Path $ProjectDir $Embedded)

    $Sources = Get-ChildItem -LiteralPath (Join-Path $CoreDir 'src') -Recurse -File -Force | ForEach-Object {
        $_.FullName.Substring($ProjectDir.Length + 1).Replace('\', '/')
    }
    [string[]]$Inputs = @('core/Cargo.lock', 'core/Cargo.toml', 'core/rust-toolchain.toml') + $Sources
    [Array]::Sort($Inputs, [StringComparer]::Ordinal)
    $Checksums = (@($Embedded) + $Inputs) | ForEach-Object {
        $Hash = (Get-FileHash -Algorithm SHA256 -LiteralPath (Join-Path $ProjectDir $_)).Hash.ToLowerInvariant()
        "$Hash  $_"
    }
    [IO.File]::WriteAllText((Join-Path $CoreDir 'wasm.sha256'), ($Checksums -join "`n") + "`n")
} finally {
    Pop-Location
}
