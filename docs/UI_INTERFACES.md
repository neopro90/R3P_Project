# R3P UI Interfaces — Architecture & Status (`v1.2.0`)

Updated: 2026-12-16. All four selectable UI interfaces are implemented, modularized, and visually verified on live hardware (`192.168.1.7`, `v1.2.0`).

## Working rules

- Keep the original interface selectable as **Basic**. Do not remove or silently replace it.
- Share all telemetry, polling, storage math, and action handlers through `frontend/src/composables/useDashboardData.ts` so bug fixes (such as accurate USB `/mnt/sda1` percentages) apply uniformly across all 4 interfaces.
- Keep each interface's dashboard template and CSS isolated:
  - `frontend/src/components/dashboard/DashboardBasic.vue` + `frontend/src/style.css`
  - `frontend/src/components/dashboard/DashboardGlass.vue` + `frontend/src/styles/themes/glass.css`
  - `frontend/src/components/dashboard/DashboardBigSur.vue` + `frontend/src/styles/themes/bigsur.css`
  - `frontend/src/components/dashboard/DashboardLiquid.vue` + `frontend/src/styles/themes/liquid.css`
- Verify every visual change with live rendered screenshots (Light/Dark, desktop `2560×1080` / `1920×1080` / `1440×1000` and mobile `390×844`) — no source-only claims.

## Interface Summary

| Task | Interface | Status | Key Highlights (`v1.2.0`) |
|---|---|---|---|
| UI-01 | **Basic** | Retained & verified | Default compact operator view with Classic / Mushroom / Neon presets, accent swatches, and accurate NAND + USB 3.0 (`0.18%`) indicators. |
| UI-02 | **Glassmorphism** | Completed & live verified | Single floating frosted sidebar (removed far-left icon rail), legible upscaled typography, unified live SVG area sparklines (CPU/RAM/WAN), tabbed DHCP Clients & Live Logs for 1-screen zero-scroll desktop fit. |
| UI-03 | **Big Sur** | Completed & live verified | Full-width (`max-width: none`) macOS Control Center + Activity Monitor Bento layout without redundant bottom dock or static menu bar; colorful macOS squircle icons throughout sidebar, section headers, and 6 quick-launch tiles; unified sparklines; side-by-side 2.4GHz/5GHz Wi-Fi status. |
| UI-04 | **Liquid Glass** | Completed & live verified | Optical specular glass material, iridescent hero rim, and glowing status orb preserved; unified sparklines; dual NAND + USB 3.0 storage bars (no `/rom 100%`); snug 6 quick shortcuts with zero dead space; full Row 3 operational panels restored (Ports & Wi-Fi, Procd Services, AdBlock & Hardware). |

## Verification Matrix (`v1.2.0`, 2026-12-16)

- **Automated tests:** `npm test` (6 files / 24 tests including storage rounding helpers), `vue-tsc -b && vite build` clean.
- **Desktop (`2560×1080`, `1920×1080`, `1440×1000`):** zero vertical scroll (`mainScrollsY: false`, `dashScrollsY: false`), zero horizontal overflow (`docOverflowX: false`), zero `/rom` 100% storage hijack, `USB 3.0 /mnt/sda1` accurately displays `0.18%` (`847.6 MB / 458.4 GB`).
- **Mobile (`390×844`):** zero horizontal overflow, clean vertical card stacking.
