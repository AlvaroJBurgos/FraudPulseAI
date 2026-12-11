param([string] $JavaHome)

if (-not $JavaHome) {
    $javaHomeLine = & java -XshowSettings:properties -version 2>&1 |
        Select-String '^\s*java\.home = (.+)$' |
        Select-Object -First 1
    if ($javaHomeLine) {
        $JavaHome = $javaHomeLine.Matches[0].Groups[1].Value.Trim()
    }
}

if (-not $JavaHome -or -not (Test-Path -LiteralPath (Join-Path $JavaHome 'bin\javac.exe'))) {
    throw 'Select a JDK with the -JavaHome parameter.'
}
$env:JAVA_HOME = $JavaHome

$projectRoot = Split-Path -Parent $PSScriptRoot
if (-not $env:FRAUD_DB_PATH) {
    $env:FRAUD_DB_PATH = Join-Path $projectRoot 'action-processor\fraudpulse.sqlite'
}
foreach ($directory in '.tools\go\bin', '.tools\k6', '.tools\google-cloud-sdk\bin') {
    $toolPath = Join-Path $projectRoot $directory
    if ((Test-Path -LiteralPath $toolPath -PathType Container) -and ($env:Path -split ';' -notcontains $toolPath)) {
        $env:Path = "$toolPath;$env:Path"
    }
}
