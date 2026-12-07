# Fleet Control Deck — Design System Specification

## GOAL
- **What:** A self-hosted control plane UI for managing Linux/macOS/Windows computers, Raspberry Pi 4 & 5 nodes, headless desktops, microcontrollers, and Home Assistant OS Ingress sessions.
- **Who:** Home-labbers, makers, and developers operating machines across LAN, NAT, and Home Assistant OS.
- **Success criteria:** Instant orientation on first load, 1-click access to everyday actions (Terminal, Desktop, Files, Camera, Quick Command), zero-friction onboarding for new devices, and effortless keyboard (`⌘K`) and mobile drawer navigation.

## FORMAT
- Full-viewport responsive web application (`100dvh`) scaling cleanly from desktop (`>= 1280px`) to tablet/Home Assistant iframe (`860px–1100px`) and mobile (`<= 860px` slide-over drawer).
- Safe outer padding (`18px–24px` stage gutters; `0px` full-bleed workbench for Terminal, Desktop, and Files).

## LAYOUT
- **Shell:** Fixed `268px` navigation rail (brand + `⌘K` switcher + Overview + grouped Computers/MCUs + live status/Ingress footer) paired with a fluid main stage.
- **Home (`Overview`):**
  - When `nodes.length === 0`: Focused onboarding hero + server URL context + `01 / 02 / 03` numbered starting path cards (*Computer Daemon*, *Raspberry Pi 4 / 5*, *Microcontroller & Simulator*), plus quiet links for *Direct SSH* and *API & MCP*.
  - When `nodes.length >= 1`: 4-metric KPI strip + responsive device card grid with live telemetry meters and 1-click action buttons (`Terminal`, `Desktop`, `Files`, or `Camera & Controls`).
- **Device Workspace:** Breadcrumb header (`Fleet / <Device>`) + icon-equipped segmented tabs (`Overview`, `Terminal`, `Desktop`, `Files`) + 4-tile telemetry strip + 2-column Quick Launch / Quick Command grid.

## TYPE SYSTEM
- **Font vibe:** Neo-grotesque system UI sans (`'IBM Plex Sans'`, `-apple-system`, `BlinkMacSystemFont`, `'Segoe UI'`, `sans-serif`) paired with technical monospace (`'JetBrains Mono'`, `ui-monospace`, `SFMono-Regular`, `Menlo`, `Consolas`, `monospace`) using `tabular-nums` for telemetry, IP addresses, paths, and commands. 100% offline/self-hosted (no external font CDN).
- **Weights:** `600`/`700` for page titles & KPIs, `500` for device names & interactive controls, `400` for body & metadata.
- **Leading & tracking:** Tight (`1.2`) for display headings, `1.45` for body, subtle `0.02em` only on micro uppercase section labels.

## COLOR + MATERIAL
- **Canvas & Surfaces (Dark Graphite):**
  - Canvas: `#0c0e12` (with subtle `2.5%` inline SVG noise grain)
  - Primary Surface: `#13161c`
  - Raised Surface: `#1a1e26`
  - Active Surface: `#222732`
  - Hairline Border: `#232833` (`#323948` strong hover border)
  - Subtle top-edge highlight: `inset 0 1px 0 rgba(255, 255, 255, 0.03)`
- **Text:** Primary `#eaecef`, Secondary `#b4bcc8`, Muted `#7f8896`
- **One Accent Only:** Warm Signal Amber `#f0a938` (`#f7b84f` hover, `rgba(240, 169, 56, 0.14)` soft fill)
- **Semantic Status Only:** Online Emerald `#34c77b`, Danger/Recording Crimson `#e55353`

## IMAGERY / ICONOGRAPHY
- Unified Solar-style **duotone inline SVG icon set** (`viewBox="0 0 24 24"`, `strokeWidth="1.75"`, `fillOpacity="0.18"` secondary fill layer) — zero external icon CDN, crisp at every DPI.
- Tactile custom `ToggleSwitch` (`role="switch"`) and amber-accented range sliders — zero browser-default blue controls.

## CONSTRAINTS
- `FONT`: IBM Plex Sans + JetBrains Mono (self-hosted stack)
- `STYLE`: Tactile industrial control deck (matte graphite, crisp hairlines, duotone icons, `01/02/03` sequence numbers strictly on onboarding steps)
- `MODE`: Dark graphite (`#0c0e12`)
- `ACCENT`: Signal Amber (`#f0a938`)

## NEGATIVE PROMPT
- No purple/cyan AI gradients or floating decorative radial blurs
- No uneven orange box outlines around active tabs or sidebar items
- No nested card-inside-card stacks for simple action rows
- No raw JSON blobs shown as primary telemetry
- No external font or icon CDN dependencies (must work offline inside Home Assistant OS)
