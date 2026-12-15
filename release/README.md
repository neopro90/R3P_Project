# Release output

Final firmware artifacts belong here only after baseline and custom image validation pass.

- `releases/firmware-bin/` holds the v1.0.0-rc1-era firmware distribution images and its flashing guide. Those images predate the v1.1.37 application changes; rebuild and sign firmware for v1.1.37 before publishing it as a current release.
- `releases/v1.0.0-rc1/` holds release metadata (BOM, manifest, profiles and `sha256sums`). Some entries in that checksum file refer to factory/sysupgrade images that are present under `releases/firmware-bin/`, not in that directory.
- v1.1.37 firmware images and signatures are not built yet. Release signing requirements are documented in `docs/RELEASE_SIGNING.md`; the source of truth for the current version is the top-level `VERSION` file.
- Do not place private signing keys, device credentials or unsanitized device dumps under `releases/`; `build/keys/` is the ignored location for release signing material and must stay outside version control.
