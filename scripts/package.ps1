param([string]$OutputDirectory = 'dist')

$ErrorActionPreference = 'Stop'
$repo = Split-Path -Parent $PSScriptRoot
$output = [IO.Path]::GetFullPath($OutputDirectory)
New-Item -ItemType Directory -Path $output -Force | Out-Null
$stage = Join-Path ([IO.Path]::GetTempPath()) ('xtouch-msfs-' + [Guid]::NewGuid())
New-Item -ItemType Directory -Path $stage | Out-Null

Push-Location $repo
try {
    $env:GOOS = 'windows'
    $env:GOARCH = 'amd64'
    $env:CGO_ENABLED = '0'
    go build -trimpath -o (Join-Path $stage 'xtouch-ap.exe') .
    if ($LASTEXITCODE -ne 0) { throw "go build failed ($LASTEXITCODE)" }
    Copy-Item -LiteralPath 'profiles' -Destination $stage -Recurse
    Copy-Item -LiteralPath 'README.md','LICENSE' -Destination $stage
    $zip = Join-Path $output 'xtouch-msfs-windows-x64.zip'
    Compress-Archive -Path (Join-Path $stage '*') -DestinationPath $zip -Force
    Write-Output $zip
}
finally {
    Pop-Location
    $resolvedStage = (Resolve-Path -LiteralPath $stage).ProviderPath
    $tempRoot = [IO.Path]::GetFullPath([IO.Path]::GetTempPath()).TrimEnd([IO.Path]::DirectorySeparatorChar)
    if ((Split-Path -Parent $resolvedStage) -eq $tempRoot -and (Split-Path -Leaf $resolvedStage) -like 'xtouch-msfs-*') {
        Remove-Item -LiteralPath $resolvedStage -Recurse -Force
    }
}
