# Fleet Central Server — Home Assistant OS Add-on

Run **Fleet** directly on your Home Assistant Raspberry Pi (`aarch64`) or x86 (`amd64`) host, with seamless **Home Assistant Sidebar (Ingress)** support and zero-login access inside Home Assistant.

## Option A — Install via Home Assistant Add-on Repository (Recommended)

1. In Home Assistant, go to **Settings → Add-ons → Add-on Store**.
2. Click the **⋮** menu (top right) → **Repositories**.
3. Add `https://github.com/fedoragobrowse-design/fleet`.
4. Find **Fleet Central Server**, click **Install**, and click **Start**.
5. Click **Fleet** in your Home Assistant sidebar (or **Open Web UI**). Ingress signs you in automatically inside Home Assistant.

> If your network does not resolve `homeassistant.local`, set **Public Server URL** (e.g. `http://192.168.1.50:8080`) in the add-on **Configuration** tab so copy-paste device commands use your Home Assistant Pi's IP address.

## Option B — Local Add-on Copy (`/addons/fleet`)

1. Run `make ha-addon` on your dev machine to stage prebuilt `linux/arm64` + `linux/amd64` binaries into `fleet-addon/bins/` (skips compiling inside Home Assistant).
2. Copy `fleet-addon/` to `/addons/fleet` on your Home Assistant host (via Samba Share or SSH).
3. In **Settings → Add-ons → Add-on Store**, click **⋮ → Check for updates**, install **Fleet Central Server** under **Local add-ons**, and click **Start**.

## Onboarding Computers, Raspberry Pi 4 / 5, & MCUs

- **Open Fleet → `+ Add`** right from the sidebar:
  - **Computer Daemon**: Copy the one-line installer for Linux, macOS, or Windows (includes a scoped device token).
  - **Raspberry Pi 4 / 5**: Generate a zero-touch SD / USB / NVMe flasher command for Raspberry Pi OS Lite (64-bit).
  - **Direct SSH / Microcontroller / API & MCP**: Connect SSH hosts, ESP32-CAM / Pico W boards, or AI agents over `/mcp`.
  - For direct port `8080` login or MCP clients, copy the **Admin API Token** from the add-on **Log** tab or create a scoped key in **API & MCP**.
