param(
    [switch]$InitialV1 = $false,
    [string]$TargetVersion = "",
    [string]$Message = "",
    [string]$RepoUrl = "https://github.com/neopro90/R3P_Project.git",
    [string]$Branch = "main",
    [switch]$ForcePush = $false,
    [switch]$ReleaseCurrent = $false,
    [switch]$SkipSign = $false
)

# Cut a signed R3P release.
#
# - Requires a clean working tree. Commit all source, documentation and
#   CHANGELOG changes first.
# - By default the revision is incremented (+1) and the patch version follows
#   it. Use -ReleaseCurrent to finalize the version already in VERSION and
#   release.json without bumping it again (for example the already-prepared
#   v1.1.37 release).
# - Builds and tests run before anything is committed. The release is made in
#   two commits: (1) release metadata, (2) built artifacts + signatures.
#   release.json.commit_sha is the source commit (commit 1); the tag points at
#   the artifact commit (commit 2). This keeps Go's VCS stamp clean.
# - Signing is required unless -SkipSign is passed. Signing requires
#   build/keys/release.ed25519.key; see docs/RELEASE_SIGNING.md.
# - This script does not rebuild firmware images. It signs an existing
#   R3P-Firmware-Sysupgrade.bin (with its .sha256) and warns if that file is
#   older than the freshly built application binary.

$ErrorActionPreference = "Stop"
$RootDir = Split-Path -Parent $PSScriptRoot
Set-Location $RootDir

$VersionFile = Join-Path $RootDir "VERSION"
$ReleaseFile = Join-Path $RootDir "release.json"
$BuildVerFile = Join-Path $RootDir "build\files\etc\r3p\version.json"
$PkgJsonFile = Join-Path $RootDir "frontend\package.json"
$PkgLockFile = Join-Path $RootDir "frontend\package-lock.json"
$ArtifactDir = Join-Path $RootDir "build\artifacts"
$ArtifactBin = Join-Path $ArtifactDir "r3p-api"
$BundlePath = Join-Path $ArtifactDir "r3p-update-bundle.tar.gz"
$FirmwarePath = Join-Path $RootDir "R3P-Firmware-Sysupgrade.bin"
$FirmwareShaPath = "$FirmwarePath.sha256"
$SignKey = Join-Path $RootDir "build\keys\release.ed25519.key"
$SignPub = Join-Path $RootDir "build\keys\release.ed25519.pub"
$SignToolDir = Join-Path $RootDir "scripts\tools\release-sign"

function Assert-LastExit {
    param([string]$What)
    if ($LASTEXITCODE -ne 0) {
        throw "$What failed (exit code $LASTEXITCODE)"
    }
}

function Write-Utf8NoBom {
    param([string]$Path, [string]$Text)
    [System.IO.File]::WriteAllText($Path, $Text, [System.Text.UTF8Encoding]::new($false))
}

# 0. Preconditions -----------------------------------------------------------
if ($InitialV1 -and $ReleaseCurrent) {
    throw "Use only one of -InitialV1 and -ReleaseCurrent."
}

foreach ($cmd in @("git", "go", "node", "npm", "python")) {
    if (-not (Get-Command $cmd -ErrorAction SilentlyContinue)) {
        throw "Required command not found: $cmd"
    }
}
if (-not $SkipSign -and -not (Test-Path $SignKey)) {
    throw "Signing key missing at $SignKey. Create it (see docs/RELEASE_SIGNING.md) or pass -SkipSign for a local-only build."
}

$dirty = @(git status --porcelain)
if ($LASTEXITCODE -ne 0) { throw "git status failed" }
if ($dirty.Count -gt 0) {
    throw "Working tree is not clean. Commit or stash all changes before releasing.`n$($dirty -join "`n")"
}

# Do not let legacy generated/ignored binaries silently remain tracked.
$legacyTracked = @(git ls-files -- "build/files/usr/bin/r3p-api")
if ($legacyTracked.Count -gt 0) {
    Write-Warning "build/files/usr/bin/r3p-api is still tracked even though build/files/usr is generated. Run 'git rm --cached build/files/usr/bin/r3p-api' during a cleanup commit; the release no longer updates it."
}

# 1. Read/initialize version and revision -----------------------------------
if (-not (Test-Path $ReleaseFile)) {
    throw "Missing release.json. This repository must already have release metadata."
}
$relObj = Get-Content $ReleaseFile -Raw | ConvertFrom-Json
$currentVer = [string]$relObj.version
$currentRev = 0
if ($relObj.revision) { $currentRev = [int]$relObj.revision }

if ($ReleaseCurrent) {
    if ([string]::IsNullOrWhiteSpace($currentVer)) { throw "release.json has no version to release." }
    $ver = $currentVer
    $rev = $currentRev
} elseif ($InitialV1) {
    $rev = 1
    $ver = if (-not [string]::IsNullOrWhiteSpace($TargetVersion)) { $TargetVersion } else { "v1.0.0" }
} else {
    $rev = $currentRev + 1
    if (-not [string]::IsNullOrWhiteSpace($TargetVersion)) {
        $ver = $TargetVersion
    } elseif ($currentVer -match '^v(\d+)\.(\d+)\.(\d+)$') {
        $ver = "v$($Matches[1]).$($Matches[2]).$rev"
    } else {
        $ver = "v1.0.$rev"
    }
}

if ($ver -notmatch '^v\d+\.\d+\.\d+$') {
    throw "Release version '$ver' is not vMAJOR.MINOR.PATCH."
}
if ($rev -lt 1) { throw "Release revision must be >= 1." }

$existingTag = @(git tag --list $ver)
if ($existingTag.Count -gt 0) {
    throw "Tag '$ver' already exists. Refusing to overwrite an existing release tag."
}

$dateStr = (Get-Date).ToString("yyyy-MM-dd HH:mm:ss")
if ([string]::IsNullOrWhiteSpace($Message)) {
    $Message = "Release $ver (Revision #$rev) - R3P Home Server OS update"
}

if (-not (Test-Path (Join-Path $RootDir "CHANGELOG.md"))) {
    throw "CHANGELOG.md is missing."
}
$changelogHasVersion = Select-String -Path (Join-Path $RootDir "CHANGELOG.md") -Pattern ([regex]::Escape($ver)) -Quiet
if (-not $changelogHasVersion) {
    Write-Warning "CHANGELOG.md does not mention $ver. Add the release notes in a commit before publishing."
}

Write-Host "======================================================" -ForegroundColor Cyan
Write-Host " Preparing R3P_Project Release: $ver (Revision #$rev)" -ForegroundColor Green
Write-Host "======================================================" -ForegroundColor Cyan

# 2. Write release metadata (commit_sha is filled in after the source commit) --
$newRelease = [ordered]@{
    version     = $ver
    revision    = $rev
    released_at = $dateStr
    repo_url    = $RepoUrl
    branch      = $Branch
    commit_sha  = ""
    changelog   = $Message
}
$jsonStr = $newRelease | ConvertTo-Json -Depth 4

Write-Host "[*] Writing VERSION, release.json, version.json and frontend/package.json ..." -ForegroundColor Yellow
Write-Utf8NoBom -Path $ReleaseFile -Text $jsonStr
Write-Utf8NoBom -Path $VersionFile -Text $ver
if (Test-Path (Split-Path -Parent $BuildVerFile)) {
    Write-Utf8NoBom -Path $BuildVerFile -Text $jsonStr
} else {
    throw "Missing build/files/etc/r3p directory; cannot write version metadata."
}
if (Test-Path $PkgJsonFile) {
    $semVer = $ver.TrimStart('v')
    Push-Location (Join-Path $RootDir "frontend")
    try {
        npm version $semVer --no-git-tag-version --allow-same-version
        Assert-LastExit "npm version"
    } finally {
        Pop-Location
    }
}

# 3. Tests before commit -----------------------------------------------------
Write-Host "[*] Frontend unit tests (npm test) ..." -ForegroundColor Yellow
Push-Location (Join-Path $RootDir "frontend")
try {
    npm test
    Assert-LastExit "npm test"
} finally {
    Pop-Location
}

Write-Host "[*] Go vet and tests ..." -ForegroundColor Yellow
Push-Location (Join-Path $RootDir "source\backend")
try {
    go vet ./...
    Assert-LastExit "go vet"
    go test -count=1 ./...
    Assert-LastExit "go test"
} finally {
    Pop-Location
}

# 4. Commit release metadata as the source commit ----------------------------
Write-Host "[*] Committing release metadata (source commit) ..." -ForegroundColor Yellow
git add -- "VERSION" "release.json" "build/files/etc/r3p/version.json" "frontend/package.json" "frontend/package-lock.json"
Assert-LastExit "git add (metadata)"
$metaStaged = @(git diff --cached --name-only)
if ($metaStaged.Count -eq 0) {
    throw "Release metadata produced no staged changes; refusing to create an empty source commit."
}
git commit -m "$ver (Rev $rev): release metadata"
Assert-LastExit "git commit (metadata)"
$sourceCommit = (git rev-parse HEAD).Trim()
if ($LASTEXITCODE -ne 0 -or -not ($sourceCommit -match '^[0-9a-f]{40}$')) {
    throw "Could not determine the source commit."
}

# 5. Build frontend and cross-compile the MIPSLE API binary ------------------
Write-Host "[*] Building frontend SPA ..." -ForegroundColor Yellow
Push-Location (Join-Path $RootDir "frontend")
try {
    npm run build
    Assert-LastExit "npm run build"
} finally {
    Pop-Location
}

Write-Host "[*] Cross-compiling r3p-api (linux/mipsle softfloat) from clean source $sourceCommit ..." -ForegroundColor Yellow
New-Item -ItemType Directory -Force -Path $ArtifactDir | Out-Null
$env:GOOS = "linux"; $env:GOARCH = "mipsle"; $env:GOMIPS = "softfloat"; $env:CGO_ENABLED = "0"
try {
    Push-Location (Join-Path $RootDir "source\backend")
    try {
        $buildIso = (Get-Date).ToUniversalTime().ToString("yyyy-MM-ddTHH:mm:ssZ")
        go build -ldflags="-s -w -X main.Version=$ver -X main.RevisionStr=$rev -X main.BuildDate=$buildIso" -trimpath -o $ArtifactBin .
        Assert-LastExit "go build"
    } finally {
        Pop-Location
    }
} finally {
    Remove-Item Env:GOOS, Env:GOARCH, Env:GOMIPS, Env:CGO_ENABLED -ErrorAction SilentlyContinue
}

# Keep the tracked legacy web-static copy in sync; build/files/usr and
# build/files/www are generated and intentionally ignored.
Write-Host "[*] Refreshing generated web copies ..." -ForegroundColor Yellow
if (Test-Path (Join-Path $RootDir "build\web-static")) {
    Remove-Item -Recurse -Force (Join-Path $RootDir "build\web-static")
}
if (Test-Path (Join-Path $RootDir "build\files\www")) {
    Remove-Item -Recurse -Force (Join-Path $RootDir "build\files\www")
}
Copy-Item -Recurse -Force (Join-Path $RootDir "frontend\dist") (Join-Path $RootDir "build\web-static")
Copy-Item -Recurse -Force (Join-Path $RootDir "frontend\dist") (Join-Path $RootDir "build\files\www")

# 6. Record the real source commit in the release metadata -------------------
$newRelease.commit_sha = $sourceCommit
$jsonStr = $newRelease | ConvertTo-Json -Depth 4
Write-Utf8NoBom -Path $ReleaseFile -Text $jsonStr
Write-Utf8NoBom -Path $BuildVerFile -Text $jsonStr

# 7. Package the app update bundle and its checksum sidecars -----------------
Write-Host "[*] Packaging r3p-update-bundle.tar.gz ..." -ForegroundColor Yellow
python (Join-Path $RootDir "scripts\package-and-deploy.py")
Assert-LastExit "package-and-deploy.py"

# 8. Sign release artifacts --------------------------------------------------
$signTargets = @($ArtifactBin, $BundlePath)
if (-not $SkipSign) {
    if (-not (Test-Path $SignKey)) {
        throw "Signing key missing at $SignKey. Create it (see docs/RELEASE_SIGNING.md) or pass -SkipSign for a local-only build."
    }
    if (Test-Path $FirmwarePath) {
        $fwHash = (Get-FileHash -Algorithm SHA256 -LiteralPath $FirmwarePath).Hash.ToLowerInvariant()
        $fwTime = (Get-Item -LiteralPath $FirmwarePath).LastWriteTimeUtc
        $binTime = (Get-Item -LiteralPath $ArtifactBin).LastWriteTimeUtc
        if ($fwTime -lt $binTime) {
            Write-Warning "R3P-Firmware-Sysupgrade.bin is older than the freshly built r3p-api; it will NOT be signed. Rebuild firmware after the source commit if GitHub sysupgrade OTA must work for $ver."
        } else {
            Write-Utf8NoBom -Path $FirmwareShaPath -Text "$fwHash  R3P-Firmware-Sysupgrade.bin`n"
            $signTargets += $FirmwarePath
        }
    } else {
        Write-Warning "R3P-Firmware-Sysupgrade.bin not found; GitHub sysupgrade OTA will have no signed image for this release."
    }

    Write-Host "[*] Signing artifacts with Ed25519 ..." -ForegroundColor Yellow
    Push-Location $SignToolDir
    try {
        & go run . sign $SignKey @signTargets
        Assert-LastExit "release signing"
        if (Test-Path $SignPub) {
            foreach ($f in $signTargets) {
                if (-not (Test-Path "$f.sig")) { throw "Missing signature after signing: $f.sig" }
                & go run . verify $SignPub $f "$f.sig"
                Assert-LastExit "signature verification ($f)"
            }
        } else {
            Write-Warning "$SignPub not found; signatures were not independently verified after signing."
        }
    } finally {
        Pop-Location
    }
} else {
    Write-Warning "-SkipSign was requested: the release will contain unsigned (or stale-signed) artifacts and v1.1.37+ routers will refuse GitHub OTA updates from it."
}

# 9. Stage explicit release paths only ---------------------------------------
$stagePaths = @(
    "release.json",
    "build/files/etc/r3p/version.json",
    "build/artifacts/r3p-api",
    "build/artifacts/r3p-api.sha256",
    "build/artifacts/r3p-update-bundle.tar.gz",
    "build/artifacts/r3p-update-bundle.tar.gz.sha256",
    "build/web-static",
    "R3P-Firmware-Sysupgrade.bin",
    "R3P-Firmware-Sysupgrade.bin.sha256"
)
if (-not $SkipSign) {
    foreach ($f in $signTargets) {
        $stagePaths += "$f.sig"
    }
}
$stagePaths = $stagePaths | Where-Object { Test-Path -LiteralPath $_ }

Write-Host "[*] Staging explicit release paths ..." -ForegroundColor Yellow
git add -- $stagePaths
Assert-LastExit "git add (release artifacts)"

$staged = @(git diff --cached --name-only)
if ($staged.Count -eq 0) {
    throw "No release changes were staged; refusing to create an empty release commit."
}
$forbidden = @($staged | Where-Object {
    $_ -match '^(reports/|build/keys/|deployment/backup/)' -or
    $_ -match '(^|/)(cookies\.txt|login\.json)$'
})
if ($forbidden.Count -gt 0) {
    throw "Refusing to commit potentially sensitive paths:`n$($forbidden -join "`n")"
}

git commit -m "$ver (Rev $rev): $Message"
Assert-LastExit "git commit (release)"
git tag -a $ver -m "R3P Home Server OS $ver (Revision #$rev)"
Assert-LastExit "git tag"

# 10. Push branch and tag ----------------------------------------------------
$remotes = @(git remote)
if ($remotes -contains "origin") {
    git remote set-url origin $RepoUrl
} else {
    git remote add origin $RepoUrl
}
Assert-LastExit "git remote setup"
git branch -M $Branch
Assert-LastExit "git branch rename"

Write-Host "[*] Pushing branch '$Branch' and tag '$ver' to $RepoUrl ..." -ForegroundColor Yellow
if ($ForcePush) {
    git push -u origin $Branch --force-with-lease
} else {
    git push -u origin $Branch
}
Assert-LastExit "git push (branch)"
git push origin $ver
Assert-LastExit "git push (tag)"

Write-Host "[OK] Released $ver (Rev $rev). Source commit: $sourceCommit" -ForegroundColor Green
