# Release Signing and Verification

R3P Home Server OS signs remotely delivered release artifacts with Ed25519. The daemon embeds the public key and refuses GitHub OTA artifacts without a valid detached `.sig`; the private key never enters the repository, the firmware image or CI.

## 1. Trust anchor

The current release public key (hex, 32 bytes) is compiled into `source/backend/release_signature.go`:

```
721dff2160d4213a4f264c74bea3f7a74e4e10d8f66df1ffc8109ef1a0d5e905
```

`go test ./...` in `source/backend` includes a check that the embedded key is a valid Ed25519 public key. Changing the key requires rebuilding and releasing the daemon (and firmware), not just replacing a file on the router.

## 2. Private-key handling

- Private key location during release work: `build/keys/release.ed25519.key` (WSL/Linux) or `build\keys\release.ed25519.key` (Windows). `build/keys/` is ignored by Git. **Never commit, attach, paste into tickets/chat, or copy the private key to the router or CI.**
- The private key file is a 32-byte Ed25519 seed encoded as 64 hex characters. The public key file is 32-byte hex. The signing tool creates the private key mode `0600` on POSIX systems; verify permissions on Windows and restrict access to the release manager account.
- Keep at least one offline encrypted backup of the private key (for example an encrypted archive in a password manager or offline media). Store the public key and its fingerprint alongside the backup and record the creation/rotation date.
- Losing the private key means devices that trust the embedded public key cannot receive further remote OTA updates until a new firmware is installed manually. A compromised private key means an attacker can sign artifacts for those devices; rotate immediately (section 6).
- The public key is not secret. It is committed in `release_signature.go` and in this document.

## 3. What must be signed

The daemon fetches a detached signature URL by appending `.sig` to the artifact URL:

| Artifact | Path consumers fetch | Required sidecars |
|---|---|---|
| App/update bundle | `build/artifacts/r3p-update-bundle.tar.gz` | `.sha256` (already produced by `scripts/package-and-deploy.py`) and `.sig` |
| API binary | `build/artifacts/r3p-api` | `.sha256` and `.sig` |
| Firmware sysupgrade image | `R3P-Firmware-Sysupgrade.bin` at the repository root | `.sha256` and `.sig` |
| Optional distribution images (`releases/firmware-bin/`) | local/manual flashing only | no OTA requirement; sign if distributing |

For remote sysupgrade, the daemon checks `<fwURL>.sha256` **and** `<fwURL>.sig`. For the bundle and direct binary paths both `<artifact>.sha256` and `<artifact>.sig` are required. Missing, malformed or non-matching sidecars cause the update to be refused.

The `.sig` file is a detached Ed25519 signature over the exact artifact bytes, written as 128 hex characters (a trailing newline is accepted). The verifier also accepts base64, but the signing tool emits hex. Signature files are public and should be committed/published next to the artifacts — do **not** add `.sig` to `.gitignore`. Only `build/keys/` and generated local tool binaries are private/ignored.

## 4. Key generation and confirming the public key

Run the signing helper from its module directory. Generate a key only if the stored private key is absent (the helper refuses to overwrite an existing key):

```sh
cd scripts/tools/release-sign
mkdir -p ../../../build/keys
go run . keygen ../../../build/keys/release.ed25519.key ../../../build/keys/release.ed25519.pub
go run . pubkey ../../../build/keys/release.ed25519.key
```

`pubkey` must print the exact hex value embedded in `source/backend/release_signature.go` (the trust anchor above). If it does not, stop: do not sign or publish. On Windows PowerShell the same commands are run from `scripts\tools\release-sign`; create the directory with `New-Item -ItemType Directory -Force ..\..\..\build\keys`, then run `go run . keygen ..\..\..\build\keys\release.ed25519.key ..\..\..\build\keys\release.ed25519.pub`.

## 5. Signing and verification

From `scripts/tools/release-sign`:

```sh
# Sign all remotely delivered artifacts (paths are relative to the tool directory)
go run . sign ../../../build/keys/release.ed25519.key \
  ../../../build/artifacts/r3p-api \
  ../../../build/artifacts/r3p-update-bundle.tar.gz \
  ../../../R3P-Firmware-Sysupgrade.bin
```

This writes `.sig` next to each artifact. Ensure the sysupgrade SHA-256 sidecar exists before publishing:

```sh
cd ../../..
sha256sum R3P-Firmware-Sysupgrade.bin > R3P-Firmware-Sysupgrade.bin.sha256
```

Verify with the public key before release:

```sh
cd scripts/tools/release-sign
go run . verify ../../../build/keys/release.ed25519.pub \
  ../../../build/artifacts/r3p-api ../../../build/artifacts/r3p-api.sig
go run . verify ../../../build/keys/release.ed25519.pub \
  ../../../build/artifacts/r3p-update-bundle.tar.gz ../../../build/artifacts/r3p-update-bundle.tar.gz.sig
go run . verify ../../../build/keys/release.ed25519.pub \
  ../../../R3P-Firmware-Sysupgrade.bin ../../../R3P-Firmware-Sysupgrade.bin.sig
```

Also verify checksums: `sha256sum -c R3P-Firmware-Sysupgrade.bin.sha256` and the sidecars under `build/artifacts/`. The daemon checks checksums and signatures at download time; the release manager should not rely on the daemon to catch a bad local build.

`scripts/upload-github-rev.ps1` automates tests, build, packaging and signing. It requires `build/keys/release.ed25519.key` unless `-SkipSign` is passed; `-SkipSign` is only for local testing and produces a release that your router will refuse to update from GitHub.

## 6. Rotation

Ed25519 has no built-in key identifier, so the trust relationship is defined by the key embedded in the running binary. Plan a transition:

1. Generate a new key pair into the protected `build/keys/` location under new file names (for example `release-2027.ed25519.key`/`.pub`); confirm the new public key.
2. Update the public key in `source/backend/release_signature.go`, update this document, rebuild and run tests. This new firmware/binary must be signed for devices running the old key.
3. Publish the transition release signed with the **old** key. Devices running the old binary verify with the old embedded key and install the new build that embeds the new key.
4. Sign subsequent releases with the new key. Keep the old key available until enough devices have transitioned; devices on the old build continue to require old-key-signed artifacts.
5. Back up the new private key offline; retire the old key after transition, and record the change in `CHANGELOG.md`.

If the old key is compromised, do not sign a transition release with it. Instead rebuild firmware with the new public key and have the device admin install it through a trusted local path (manual admin upload or USB/serial recovery). Manual uploads are admin-trusted precisely so recovery does not depend on the compromised remote channel. Verify the new key's fingerprint independently before distributing firmware.

## 7. Trust boundaries and limitations

- Signatures authenticate **remote GitHub OTA** artifacts. They do not make an untrusted local file trusted: manual admin uploads are authenticated but admin-trusted and are validated for format/safety, not signature-verified.
- Signatures protect against a compromised GitHub account, altered branch, or replacement artifact. They do not protect a device whose trusted binary, admin session or release key is already compromised.
- `.sha256` sidecars aid integrity/corruption detection; the Ed25519 signature is the authenticity check.
- CI runs tests/builds but does not hold the private key. Signing happens after tests pass, on the release manager's machine or offline environment.
- The signing tool is in `scripts/tools/release-sign` and is intentionally owned by the release process; do not replace it with ad-hoc signing scripts. The daemon's verification implementation is in `source/backend/release_signature.go` and its tests in `release_signature_test.go`.
