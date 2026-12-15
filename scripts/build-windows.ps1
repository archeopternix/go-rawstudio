param([string]$OutputPath = 'rawstudio.exe')

$ErrorActionPreference = 'Stop'
$repository = (Resolve-Path -LiteralPath (Join-Path $PSScriptRoot '..')).Path
$output = $ExecutionContext.SessionState.Path.GetUnresolvedProviderPathFromPSPath($OutputPath)
$tempRoot = (Resolve-Path -LiteralPath ([IO.Path]::GetTempPath())).Path.TrimEnd([IO.Path]::DirectorySeparatorChar)
$scratch = Join-Path $tempRoot ('rawstudio-build-' + [guid]::NewGuid().ToString('N'))
New-Item -ItemType Directory -Path $scratch | Out-Null
$previousCGO = $env:CGO_ENABLED

Push-Location -LiteralPath $repository
try {
    $env:CGO_ENABLED = '0'
    $goyui = go mod download -json github.com/archeopternix/goyui | ConvertFrom-Json
    if ($LASTEXITCODE -ne 0) { throw 'Could not download GoYUI.' }
    $gpu = go mod download -json github.com/gogpu/gogpu | ConvertFrom-Json
    if ($LASTEXITCODE -ne 0) { throw 'Could not download GoGPU.' }

    $patch = Join-Path $goyui.Dir "patches/gogpu-$($gpu.Version)-windows-close-veto.patch"
    if (!(Test-Path -LiteralPath $patch -PathType Leaf)) { throw "No close-veto patch for GoGPU $($gpu.Version)." }
    $gpuCopy = Join-Path $scratch 'gogpu'
    Copy-Item -LiteralPath $gpu.Dir -Destination $gpuCopy -Recurse
    Get-ChildItem -LiteralPath $gpuCopy -Recurse -File | ForEach-Object { $_.IsReadOnly = $false }
    git -C $gpuCopy apply -- $patch
    if ($LASTEXITCODE -ne 0) { throw 'Could not apply the GoGPU close-veto patch.' }

    $modFile = Join-Path $scratch 'go.mod'
    Copy-Item -LiteralPath go.mod, go.sum -Destination $scratch
    go mod edit "-modfile=$modFile" "-replace=github.com/gogpu/gogpu=$gpuCopy"
    if ($LASTEXITCODE -ne 0) { throw 'Could not select the patched GoGPU dependency.' }
    go build "-modfile=$modFile" -o $output ./cmd/rawstudio
    if ($LASTEXITCODE -ne 0) { throw 'Could not build GoRAW Studio.' }
} finally {
    Pop-Location
    $env:CGO_ENABLED = $previousCGO
    $resolved = (Resolve-Path -LiteralPath $scratch).Path
    if ((Split-Path -Parent $resolved) -eq $tempRoot -and (Split-Path -Leaf $resolved) -like 'rawstudio-build-*') {
        Remove-Item -LiteralPath $resolved -Recurse -Force
    }
}
