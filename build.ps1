$ErrorActionPreference = 'Stop'
Push-Location $PSScriptRoot
try {
    New-Item -ItemType Directory -Force dist | Out-Null
    $env:CGO_ENABLED = '0'
    foreach ($os in @('windows','linux','darwin')) {
        foreach ($arch in @('amd64','arm64')) {
            $env:GOOS = $os; $env:GOARCH = $arch
            $suffix = if ($os -eq 'windows') { '.exe' } else { '' }
            go build -trimpath -ldflags '-s -w' -o "dist/mcbackup-$os-$arch$suffix" .
            if ($LASTEXITCODE -ne 0) { throw 'Build failed' }
        }
    }
    Get-ChildItem dist/mcbackup-* | ForEach-Object { "$( (Get-FileHash $_.FullName -Algorithm SHA256).Hash.ToLowerInvariant() )  $($_.Name)" } | Set-Content -Encoding ascii dist/SHA256SUMS
} finally {
    Remove-Item Env:GOOS,Env:GOARCH,Env:CGO_ENABLED -ErrorAction SilentlyContinue
    Pop-Location
}
