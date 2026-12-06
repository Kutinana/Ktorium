$ErrorActionPreference = 'Stop'

$ProjectDir = Split-Path -Parent $PSScriptRoot
$CoreDir = (Resolve-Path -LiteralPath (Join-Path $ProjectDir '../core-host-rs')).ProviderPath
$TargetDir = Join-Path $CoreDir 'target'

Push-Location -LiteralPath $CoreDir
try {
    # Windows PowerShell 5.1 turns cargo's progress output on stderr into
    # terminating errors under 'Stop' when output is redirected.
    & {
        $ErrorActionPreference = 'Continue'
        & cargo build --release --target wasm32-unknown-unknown --lib --target-dir $TargetDir
    }
    if ($LASTEXITCODE -ne 0) {
        exit $LASTEXITCODE
    }
    $Wasm = Join-Path $TargetDir 'wasm32-unknown-unknown/release/ktory_core_host.wasm'
    Copy-Item -LiteralPath $Wasm -Destination (Join-Path $ProjectDir 'cmd/ktory-lab/ktory_core.wasm')
} finally {
    Pop-Location
}
