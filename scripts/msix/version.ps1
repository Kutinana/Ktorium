param(
    [Parameter(Mandatory = $true)]
    [string]$Tag,
    [Parameter(Mandatory = $true)]
    [ValidateRange(1, 4294967295)]
    [long]$ReleaseRunNumber
)

# Number each preview series independently, even across manual Release runs.
# Build metadata does not change the Store identity. The Store owns the fourth part.
if ($Tag -match '^v\d+\.\d+\.\d+-(alpha|beta)\.([0-9]+)(?:\+.*)?$') {
    $series = if ($Matches[1] -eq 'alpha') { 1 } else { 2 }
    $number = [long]$Matches[2]
    if ($number -gt 65535) {
        throw "The preview number in $Tag exceeds the MSIX limit of 65535."
    }
    return "0.$series.$number.0"
}

# Other release tags keep the existing run-based sequence above the previews.
return '1.{0}.{1}.0' -f ($ReleaseRunNumber -shr 16), ($ReleaseRunNumber -band 65535)
