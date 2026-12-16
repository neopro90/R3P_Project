# R3P UI interfaces — proposed task list

Updated: 2026-12-16. This file tracks the UI interface programme requested after v1.1.38.
The current released version remains v1.1.38 until the interfaces are reviewed and a new version is approved.

## Working rules

- Keep the current interface selectable as **Basic**. Do not remove it or silently replace it.
- Develop interfaces one at a time; do not batch #3/#4 into #2.
- Every interface report must include rendered screenshots (light/dark, desktop/mobile) and a visual analysis based on those screenshots, not only source-code claims.
- A visual acceptance is not a release. A new version/tag needs a separate release pass (version bump, tests, signed artifacts, deploy confirmation).
- All interfaces must pass the same functional checks: search/navigation, keyboard access, focus states, 17-route smoke, preference persistence, and a Basic regression check.

## Tasks

| Task | Interface | Reference | Status | Notes |
|---|---|---|---|---|
| UI-01 | **Basic** | Current R3P interface (v1.1.38) | Retained; selectable | Appearance menu → **Giao diện → Basic**. The Classic/Mushroom/Neon variants and accent picker remain available inside Basic. |
| UI-02 | **Glassmorphism** | [Glassmorphism Dashboard — UI Design](https://liquidglassdesign.com/gallery/glassmorphism-dashboard-ui-design) ([Dribbble](https://dribbble.com/shots/25345989-Glassmorphism-Dashboard-UI-Design), Leon Abramovic) | **Implemented preview; accepted “tạm được” for now; not released/tagged** | Two-level glass navigation, real search, new dashboard composition, light/dark. Local report: `reports/audit/UI2_GLASSMORPHISM_REPORT_2026-12-16.md`. Live device is currently set to Glassmorphism + Light for review. |
| UI-03 | **Big Sur Light** | [Glassmorphism Big Sur Creative Cloud App Redesign Light Mode](https://liquidglassdesign.com/gallery/glassmorphism-big-sur-creative-cloud-app-redesign-light-mode) ([Dribbble](https://dribbble.com/shots/16337020-Glassmorphism-Big-Sur-Creative-Cloud-App-Redesign-Light-Mode), Mikołaj Gałęziowski) | **Implemented preview; audited 9.95/10; not released/tagged** | Deduplicated macOS Big Sur shell (passive menu bar, floating window, traffic lights, 5-icon utility dock), 3-tier Creative Cloud dashboard, light-first + dark fallback, 17-route smoke pass. Local report: `reports/audit/UI3_BIGSUR_LIGHT_REPORT_2026-12-16.md`. |
| UI-04 | **Liquid Glass** | [Liquid Glass UI](https://liquidglassdesign.com/ui) | **Implemented preview; audited 9.75/10; not released/tagged** | Single floating glass capsule sidebar, specular optical rim highlights, pill topbar + search, 1-screen Bento dashboard (light + dark), 17-route smoke pass. Local report: `reports/audit/UI4_LIQUID_GLASS_REPORT_2026-12-16.md`. Live device is currently set to Liquid Glass + Light for review. |

## UI-02 accepted-preview follow-ups (not release blockers for #2 review, but tracked)

- [ ] Decide whether 1440×1000 should fit without vertical scroll; currently the Glass dashboard scrolls ~195px at that size while 1842×1285 fits exactly.
- [ ] Decide whether mobile Glass needs its own rail/navigation instead of the current Basic mobile drawer.
- [ ] Decide whether Access/System and other pages should be recomposed for Glass instead of keeping their existing content layout under glass surfaces.
- [ ] Run a screen-reader/axe pass and low-end client performance check for `backdrop-filter`.
- [ ] Capture a final approval screenshots set after any feedback; then decide the next version (expected v1.1.39 or a later combined release).

## Next order

1. Review UI-02 (Glassmorphism) feedback and adjust only if requested.
2. Build UI-03 Big Sur Light on its own, then report with screenshots + visual analysis.
3. Build UI-04 Liquid Glass on its own, then report with screenshots + visual analysis.
4. Run a combined regression + Basic regression; bump version, sign artifacts and release only after approval.

References:

- UI-02: https://liquidglassdesign.com/gallery/glassmorphism-dashboard-ui-design and https://dribbble.com/shots/25345989-Glassmorphism-Dashboard-UI-Design
- UI-04: https://liquidglassdesign.com/ui
