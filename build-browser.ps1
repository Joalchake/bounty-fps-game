param(
    [string]$PagesDir,
    [string]$SignalOrigin
)

$ErrorActionPreference = 'Stop'
if ($SignalOrigin) {
    if (!$PagesDir) { throw 'Specify a Pages checkout with -PagesDir when setting the signaling origin.' }
    $uri = [Uri]$SignalOrigin
    if (!$uri.IsAbsoluteUri -or $uri.Scheme -ne 'https' -or $uri.UserInfo -or
        $uri.AbsolutePath -ne '/' -or $uri.Query -or $uri.Fragment) {
        throw 'The signaling URL must be an HTTPS origin without a path or query.'
    }
    $origin = ConvertTo-Json -Compress -InputObject ($uri.GetLeftPart([UriPartial]::Authority))
}
$runtimePath = (& go env GOROOT).Trim()
if ($LASTEXITCODE -ne 0) { throw 'Go 1.24 or later is required.' }
$web = Join-Path $PSScriptRoot 'web'
$originalOS = $env:GOOS
$originalArch = $env:GOARCH
Push-Location -LiteralPath $PSScriptRoot
try {
    $env:GOOS = 'js'
    $env:GOARCH = 'wasm'
    & go build -trimpath -ldflags '-s -w' -o (Join-Path $web 'game.wasm') .
    if ($LASTEXITCODE -ne 0) { throw 'The browser game build failed.' }
    Copy-Item -LiteralPath (Join-Path $runtimePath 'lib/wasm/wasm_exec.js') -Destination $web
} finally {
    $env:GOOS = $originalOS
    $env:GOARCH = $originalArch
    Pop-Location
}

if ($PagesDir) {
    $destination = (Resolve-Path -LiteralPath $PagesDir).ProviderPath
    foreach ($asset in Get-ChildItem -LiteralPath $web -File) {
        if ($asset.Name -eq 'index.html') {
            $html = Get-Content -LiteralPath $asset.FullName -Raw -Encoding utf8
            Set-Content -LiteralPath (Join-Path $destination $asset.Name) -Encoding utf8 -NoNewline -Value (
                $html.Replace('<html lang="en">', '<html lang="en" data-browser-hosted>'))
        } elseif ($asset.Name -ne 'lan-config.js') {
            Copy-Item -LiteralPath $asset.FullName -Destination $destination
        }
    }
    $config = Join-Path $destination 'lan-config.js'
    if ($SignalOrigin) {
        Set-Content -LiteralPath $config -Encoding utf8 -Value "export const signalingOrigin = $origin;"
    } elseif (!(Test-Path -LiteralPath $config)) {
        Copy-Item -LiteralPath (Join-Path $web 'lan-config.js') -Destination $config
    }
}
