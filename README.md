# Fleet

**A self-hosted control plane for every computer and microcontroller you own.**

Fleet puts all your machines in one place: a live web dashboard, a REST + WebSocket API, and an
[MCP](https://modelcontextprotocol.io) server that lets AI agents inspect and operate them. One Go
binary embeds the UI and stores state in SQLite. There is no cloud account, no external database, and
no inbound port required on managed machines.

![Fleet dashboard](docs/screenshots/dashboard.png)

## What it manages

| | Computers | Microcontrollers |
|---|---|---|
| **Examples** | Linux/macOS/Windows servers, laptops, Raspberry Pis | ESP32-CAM, Raspberry Pi Pico W, any custom board |
| **Connection** | Direct SSH **or** outbound dial-home agent | Outbound WebSocket **or** HTTP polling |
| **Control** | Run commands, interactive PTY terminal | Dynamic actions the device declares (`set_led`, `set_servo`, …) |
| **Files** | Browse, read, and write over SFTP or the agent tunnel | — |
| **Screen** | Live noVNC desktop, plus a headless virtual X11/VNC desktop with no monitor attached | Live MJPEG camera stream |
| **Capture** | Desktop screenshots and mouse/keyboard input via API/MCP | Snapshots + server-side stream recording |
| **AI access** | All of the above through MCP tools | All of the above through MCP tools |

### Computers: SSH or dial-home agent

- **Direct SSH** — register a host, user, port, and a key or password. Nothing to install on the box.
- **`fleet-agent`** — a small daemon that dials *out* to Fleet over WebSocket and multiplexes PTY
  shells, exec, SFTP, and VNC through one tunnel. Works behind NAT and firewalls; no port forwarding.
- **Headless desktop** — the agent can start a virtual X11/VNC display on a monitorless Linux box, so
  you can see and drive its desktop remotely.

### Microcontrollers: capability-driven

An MCU connects with a token, sends a `hello` describing its **actions**, **streams**, and
**telemetry**, and Fleet generates the control UI from that declaration. The included SDKs:

- [`mcu/micropython/fleet_mcu.py`](mcu/micropython/fleet_mcu.py) — zero-dependency MicroPython client
  with action decorators, telemetry, and JPEG frame push. Examples for ESP32-CAM and Pico W.
- [`mcu/esp32_arduino/fleet_esp32_cam/`](mcu/esp32_arduino/fleet_esp32_cam/fleet_esp32_cam.ino) —
  Arduino/PlatformIO ESP32-CAM firmware with camera streaming + flash control.
- `fleet-sim-mcu` — a virtual camera MCU for trying the whole flow without hardware.

![Microcontroller view with live camera, generated controls, and telemetry](docs/screenshots/mcu.png)

## Screenshots

| Interactive terminal | Remote files |
|---|---|
| ![Terminal tab connected to an agent node](docs/screenshots/terminal.png) | ![Remote directory browser and editor](docs/screenshots/files.png) |

| Device onboarding & installers | Sign in with an API key |
|---|---|
| ![Add device and integrations modal](docs/screenshots/api-mcp.png) | ![Fleet login screen](docs/screenshots/login.png) |

## Architecture

```mermaid
flowchart LR
    subgraph Clients
        UI["Web UI<br/>(embedded Solid 2.0)"]
        AI["AI agent<br/>(MCP client)"]
        API["REST / WebSocket<br/>clients"]
    end

    F["fleetd<br/>HTTP + WS control plane<br/>SQLite + encrypted secrets"]

    subgraph Machines
        A["fleet-agent<br/>outbound tunnel"]
        S["Direct SSH host"]
        M["MCU / ESP32<br/>WebSocket or polling"]
    end

    UI -->|Bearer key| F
    AI -->|"/mcp"| F
    API --> F
    A <-->|yamux over WebSocket| F
    F -->|"SSH / SFTP"| S
    M <-->|"actions, telemetry,<br/>MJPEG frames"| F
```

Fleet is deliberately small: one `fleetd` process serves the API, WebSocket event stream, MCP
endpoint, and embedded UI. Remote machines connect *to* it. Secrets (SSH keys/passwords, VNC
passwords) are encrypted with `data/master.key`; API keys are stored as SHA-256 hashes.

## Quick start

**Requirements:** Go 1.26+, Node.js + npm (to build the UI).

```bash
git clone https://github.com/fedoragobrowse-design/fleet.git
cd fleet
make build          # builds the web UI, then embeds it into the Go binaries
./bin/fleetd
```

`fleetd` prints an initial admin token once on first boot:

```
========================================================
  FLEET INITIAL ADMIN TOKEN: flt_adm_...
  (Save this token — it is only printed once on first boot)
========================================================
```

Open <http://127.0.0.1:8080>, paste the token, and the console unlocks.

> For a production-style install with a service unit, generated admin token, and prebuilt agent
> downloads, run `./scripts/install-server.sh`. It supports Linux (systemd) and macOS (launchd),
> installs under `/usr/local` or `~/.local`, and prints the ready-to-use agent install command.

## Add a computer

**Option A — direct SSH.** Click **+ Add → Direct SSH Computer** and enter host, user, port, and
a private key or password. No software on the target.

**Option B — dial-home agent (recommended behind NAT).**

```bash
curl -fsSL "http://<fleet-host>:8080/install-agent.sh?token=<API_KEY>" | sh
# add &headless=1 to install Xvnc/Xvfb packages for monitorless desktops
```

The installer downloads the right `fleet-agent` build, writes its env file, and starts a systemd,
launchd, or Windows service. Or run it by hand:

```bash
./bin/fleet-agent --server ws://<fleet-host>:8080 --token <API_KEY> \
  --id my-box --name "My Box" --ssh-port 22 --vnc-port 5999
```

Generate a dedicated **device** token in **API & MCP → Generate Dedicated Device Token** rather than
reusing the admin token.

## Add a microcontroller

Try the simulator first — no hardware needed:

```bash
./bin/fleet-sim-mcu --server http://127.0.0.1:8080 --token <API_KEY> \
  --id sim-cam-01 --name "Lab Camera MCU (Sim)"
```

It registers as an MCU with six actions, a live synthetic MJPEG camera, and telemetry.
For real hardware, copy the MicroPython client or ESP32 sketch from `mcu/` and set
`SERVER_URL`, `FLEET_TOKEN`, and `NODE_ID`.

## AI agents over MCP

Fleet exposes a stateless **MCP Streamable HTTP** endpoint at `POST /mcp`. The stdio bridge
`fleet-mcp` adapts it to clients that expect a subprocess:

```json
{
  "mcpServers": {
    "fleet": {
      "command": "fleet-mcp",
      "args": ["--server", "http://127.0.0.1:8080", "--token", "flt_op_..."]
    }
  }
}
```

### MCP tools

| Tool | Purpose |
|---|---|
| `fleet_list_nodes` | List computers/MCUs with kind, status, and tag filters |
| `fleet_get_node` | Full details, declared capabilities, live telemetry |
| `fleet_exec_command` | Run a shell command on a computer |
| `fleet_read_file` / `fleet_write_file` | Read/write files over SFTP or the agent tunnel |
| `fleet_desktop_ensure` | Start a headless virtual X11/VNC desktop |
| `fleet_desktop_screenshot` | Capture the desktop as a PNG image |
| `fleet_desktop_input` | Move/click/scroll the mouse, type text, send key combos |
| `fleet_mcu_invoke` | Invoke any action declared by an MCU |
| `fleet_stream_snapshot` | Fetch the latest JPEG frame from a camera stream |
| `fleet_stream_record` | Start/stop server-side recording, or list recordings |

The MCP endpoint also exposes `fleet://nodes` as a resource. Bearer key scopes: `admin` (everything),
`operator` (API + MCP), `device` (agent/MCU ingress only).

## API overview

All routes are under `/api/v1` and accept `Authorization: Bearer <key>` (or `?token=`).
Highlights:

| Route | Description |
|---|---|
| `GET /api/v1/nodes` · `POST /api/v1/nodes` | List / register nodes |
| `POST /api/v1/nodes/{id}/exec` | One-shot command |
| `GET /api/v1/nodes/{id}/terminal` | Interactive PTY WebSocket |
| `GET/PUT /api/v1/nodes/{id}/files` | List/read/write remote files |
| `POST /api/v1/nodes/{id}/desktop/ensure` | Start headless desktop |
| `GET /api/v1/nodes/{id}/desktop/ws` | noVNC WebSocket proxy |
| `POST /api/v1/nodes/{id}/invoke` | Call an MCU action |
| `GET /api/v1/nodes/{id}/streams/{stream}/live` | MJPEG live stream |
| `POST /api/v1/nodes/{id}/streams/{stream}/record/{start,stop}` | Record a stream |
| `GET /api/v1/events` | Cluster-wide event WebSocket |
| `GET/POST/DELETE /api/v1/keys` | Manage scoped API keys |
| `POST /mcp` | MCP JSON-RPC endpoint |

## Configuration

### `fleetd`

| Flag | Environment | Default | Meaning |
|---|---|---|---|
| `--addr` | `FLEET_ADDR` | `127.0.0.1:8080` | HTTP listen address |
| `--data-dir` | `FLEET_DATA_DIR` | `./data` | SQLite DB, master key, recordings |
| `--bootstrap-token` | `FLEET_BOOTSTRAP_TOKEN` | random | Initial admin token on first boot |
| `--allowed-origins` | `FLEET_ALLOWED_ORIGINS` | — | Comma-separated origins allowed to call `/mcp` |

### `fleet-agent`

| Flag | Environment | Default |
|---|---|---|
| `--server` | `FLEET_SERVER` | `ws://127.0.0.1:8080` |
| `--token` | `FLEET_TOKEN` | required |
| `--id` / `--name` | `FLEET_NODE_ID` / `FLEET_NODE_NAME` | hostname |
| `--ssh-port` / `--vnc-port` | — | `22` / `5999` |

## Build and test

```bash
make web            # npm install + Vite production build into web/dist
make build          # web + all Go binaries into bin/
make build-agents   # cross-compiled agent downloads into data/downloads
make test           # go test -race ./...
```

Binaries: `fleetd` (server), `fleet-agent` (managed machine daemon), `fleet-mcp` (stdio MCP bridge),
`fleet-sim-mcu` (virtual MCU).

## Repository layout

```
cmd/            fleetd, fleet-agent, fleet-mcp, fleet-sim-mcu
internal/
  api/          HTTP routes, agent/MCU ingress, installers, SPA
  auth/         bearer tokens, scopes, origin checks
  desktop/      RFB/noVNC proxy + headless X11 desktop
  hub/          event broadcast
  mcp/          MCP tools and JSON-RPC server
  mcu/          MCU WebSocket/poll handlers, stream broker
  sshclient/    SSH + SFTP execution
  store/        SQLite models and secret encryption
  tunnel/       agent WebSocket + yamux transport
web/            Solid 2.0 + Vite UI (embedded via web/embed.go)
mcu/            MicroPython SDK + examples, ESP32 Arduino firmware
scripts/        one-script server/agent installers
```

## Security notes

- `fleetd` listens on localhost by default. For access over the internet, put it behind a TLS
  reverse proxy, set `--allowed-origins` for `/mcp`, and use scoped keys.
- Back up `data/master.key` with the database: stored SSH/VNC secrets cannot be decrypted without it.
- Prefer per-device `device` tokens for agents and MCUs; revoke them from **API & MCP** at any time.
- The headless desktop and desktop-input tools can control a real user session. Grant `operator`
  keys only to people and agents you would trust with a shell.

---

Built with Go, SQLite (pure Go), WebSocket + yamux, gorilla/websocket, pkg/sftp, and a Solid 2.0 / Vite UI.
