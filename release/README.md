# Release output

Final firmware artifacts belong here only after baseline and custom image validation pass.

- `releases/firmware-bin/` contains the v1.1.37 factory, sysupgrade and miwifi images rebuilt on 2026-12-15, plus the flashing guide. `R3P-Firmware-PB-Boot.bin` and `R3P-Recovery-Initramfs.bin` are retained historical v1.0.0-rc1 images and are labelled as such in the guide.
- `releases/v1.0.0-rc1/` holds release metadata (BOM, manifest, profiles and `sha256sums`). Some entries in that checksum file refer to factory/sysupgrade images that are present under `releases/firmware-bin/`, not in that directory.
- The v1.1.37 sysupgrade image at `R3P-Firmware-Sysupgrade.bin`, its `.sha256` and `.sig`, plus the Ed25519-signed `build/artifacts/r3p-api` and `build/artifacts/r3p-update-bundle.tar.gz`, are the OTA artifacts. `sysupgrade -T` accepted the v1.1.37 image on the target device; it was not flashed during this release. Signing requirements are documented in `docs/RELEASE_SIGNING.md`; the top-level `VERSION`/`release.json` files are authoritative for the version.
- Do not place private signing keys, device credentials or unsanitized device dumps under `releases/`; `build/keys/` is the ignored location for release signing material and must stay outside version control.
