import { createMemo, For, Show } from 'solid-js';
import { FleetNode, formatDuration, SessionInfo } from '../api';
import type { ConnectTab } from './ConnectModal';
import {
  IconCamera,
  IconComputer,
  IconDesktop,
  IconFolder,
  IconHomeAssistant,
  IconKey,
  IconMcu,
  IconPlus,
  IconRaspberryPi,
  IconTerminal,
} from './Icons';

interface Props {
  nodes: FleetNode[];
  session: SessionInfo | null;
  onOpenConnect: (tab: ConnectTab) => void;
  onOpenNode: (nodeId: string, tab?: 'overview' | 'terminal' | 'desktop' | 'files') => void;
}

function strVal(obj: Record<string, unknown> | undefined, key: string): string {
  if (!obj) return '';
  const v = obj[key];
  return typeof v === 'string' ? v : '';
}

function numVal(obj: Record<string, unknown> | undefined, key: string): number | null {
  if (!obj) return null;
  const v = obj[key];
  return typeof v === 'number' && Number.isFinite(v) ? v : null;
}

export function FleetOverview(props: Props) {
  const totalCount = createMemo(() => props.nodes.length);
  const onlineCount = createMemo(() => props.nodes.filter((n) => n.status === 'online').length);
  const computerCount = createMemo(() => props.nodes.filter((n) => n.kind === 'computer').length);
  const mcuCount = createMemo(() => props.nodes.filter((n) => n.kind === 'mcu').length);

  const peakTemp = createMemo(() => {
    let max: number | null = null;
    for (const n of props.nodes) {
      const t = numVal(n.telemetry, 'cpu_temp_c') ?? numVal(n.telemetry, 'temp_c');
      if (t !== null && (max === null || t > max)) max = t;
    }
    return max;
  });

  const serverHint = createMemo(
    () => props.session?.public_url || props.session?.suggested_urls?.[0] || location.origin
  );

  return (
    <Show
      when={totalCount() > 0}
      fallback={
        <div class="welcome-wrap">
          <div class="onboarding-hero">
            <div style={{ 'max-width': '580px' }}>
              <div style={{ display: 'flex', 'align-items': 'center', gap: '8px', 'margin-bottom': '8px' }}>
                <Show when={props.session?.ha_addon}>
                  <span class="badge online">
                    <IconHomeAssistant size={13} />
                    <span>Home Assistant OS Ready</span>
                  </span>
                </Show>
                <span class="badge mono">{serverHint()}</span>
              </div>
              <h2>Your Fleet control deck is ready</h2>
              <p class="node-sub" style={{ 'white-space': 'normal', 'font-size': '13px', margin: 0 }}>
                Connect computers, Raspberry Pi 4 &amp; 5 boards, or microcontrollers in seconds. All devices dial outbound — no port forwarding or cloud account needed.
              </p>
            </div>
            <button type="button" class="primary" onClick={() => props.onOpenConnect('agent')}>
              <IconPlus size={15} />
              <span>Connect First Device</span>
            </button>
          </div>

          <div class="grid-3">
            <div class="welcome-card">
              <div>
                <div style={{ display: 'flex', 'align-items': 'center', 'justify-content': 'space-between', 'margin-bottom': '10px' }}>
                  <span class="step-num mono">01</span>
                  <IconComputer size={18} />
                </div>
                <h3 style={{ margin: '0 0 6px', 'font-size': '15px' }}>Computer Daemon</h3>
                <p class="node-sub" style={{ 'white-space': 'normal', margin: 0 }}>
                  One-line installer for Linux, macOS, Windows, or an already-running Raspberry Pi. Unlocks shell, files, and headless desktop.
                </p>
              </div>
              <button type="button" class="primary" onClick={() => props.onOpenConnect('agent')}>
                <IconTerminal size={15} />
                <span>Install Agent</span>
              </button>
            </div>

            <div class="welcome-card">
              <div>
                <div style={{ display: 'flex', 'align-items': 'center', 'justify-content': 'space-between', 'margin-bottom': '10px' }}>
                  <span class="step-num mono">02</span>
                  <IconRaspberryPi size={18} />
                </div>
                <h3 style={{ margin: '0 0 6px', 'font-size': '15px' }}>Raspberry Pi 4 / 5</h3>
                <p class="node-sub" style={{ 'white-space': 'normal', margin: 0 }}>
                  Zero-touch SD card, USB, or NVMe flasher. Pre-seeds Wi-Fi, SSH, and Fleet auto-onboarding before first boot.
                </p>
              </div>
              <button type="button" onClick={() => props.onOpenConnect('rpi')}>
                <IconRaspberryPi size={15} />
                <span>Flash Pi 4 / 5</span>
              </button>
            </div>

            <div class="welcome-card">
              <div>
                <div style={{ display: 'flex', 'align-items': 'center', 'justify-content': 'space-between', 'margin-bottom': '10px' }}>
                  <span class="step-num mono">03</span>
                  <IconMcu size={18} />
                </div>
                <h3 style={{ margin: '0 0 6px', 'font-size': '15px' }}>Microcontrollers &amp; Sim</h3>
                <p class="node-sub" style={{ 'white-space': 'normal', margin: 0 }}>
                  Connect ESP32-CAM or Pico W boards with live MJPEG video and dynamic GPIO controls, or launch the virtual camera simulator.
                </p>
              </div>
              <button type="button" onClick={() => props.onOpenConnect('mcu')}>
                <IconCamera size={15} />
                <span>Connect MCU</span>
              </button>
            </div>
          </div>

          <div style={{ display: 'flex', gap: '10px', 'margin-top': '16px', 'flex-wrap': 'wrap', 'align-items': 'center' }}>
            <span class="node-sub">More options:</span>
            <button type="button" class="btn-sm" onClick={() => props.onOpenConnect('ssh')}>
              <IconComputer size={14} />
              <span>Add Direct SSH Host</span>
            </button>
            <button type="button" class="btn-sm" onClick={() => props.onOpenConnect('keys')}>
              <IconKey size={14} />
              <span>API Keys &amp; MCP Config</span>
            </button>
          </div>
        </div>
      }
    >
      <div>
        <div class="kpi-strip">
          <div class="stat-tile">
            <div class="stat-top">
              <span>Online Devices</span>
              <span class={['led', { online: onlineCount() > 0 }]} />
            </div>
            <div class="stat-val mono">{onlineCount()} / {totalCount()}</div>
            <div class="stat-sub">Live WebSocket &amp; tunnel sessions</div>
          </div>

          <div class="stat-tile">
            <div class="stat-top">
              <span>Computers &amp; Pis</span>
              <IconComputer size={15} />
            </div>
            <div class="stat-val mono">{computerCount()}</div>
            <div class="stat-sub">Shell, SFTP files, headless VNC</div>
          </div>

          <div class="stat-tile">
            <div class="stat-top">
              <span>Microcontrollers</span>
              <IconMcu size={15} />
            </div>
            <div class="stat-val mono">{mcuCount()}</div>
            <div class="stat-sub">MJPEG streams &amp; declared actions</div>
          </div>

          <div class="stat-tile">
            <div class="stat-top">
              <span>{peakTemp() !== null ? 'Peak Temperature' : 'Server Address'}</span>
              <Show when={props.session?.ha_addon}>
                <IconHomeAssistant size={15} />
              </Show>
            </div>
            <div class="stat-val mono">
              {peakTemp() !== null ? `${peakTemp()!.toFixed(1)} °C` : (props.session?.via === 'ingress' ? 'HA Ingress' : 'Direct')}
            </div>
            <div class="stat-sub mono">{serverHint()}</div>
          </div>
        </div>

        <div class="device-grid">
          <For each={props.nodes}>
            {(n) => {
              const model = () => strVal(n.telemetry, 'model') || strVal(n.metadata, 'model');
              const isPi = () => model().toLowerCase().includes('raspberry pi');
              const ip = () => strVal(n.telemetry, 'ip') || n.host || n.id;
              const cpuTemp = () => numVal(n.telemetry, 'cpu_temp_c') ?? numVal(n.telemetry, 'temp_c');
              const memTotal = () => numVal(n.telemetry, 'mem_total_mb');
              const memAvail = () => numVal(n.telemetry, 'mem_avail_mb');
              const memUsedPct = () => {
                const tot = memTotal();
                const av = memAvail();
                if (!tot || av === null) return null;
                return Math.max(0, Math.min(100, Math.round(((tot - av) / tot) * 100)));
              };
              const uptimeSec = () => numVal(n.telemetry, 'uptime_sec');
              const actionCount = () => n.capabilities?.actions?.length || 0;
              const hasStream = () => (n.capabilities?.streams?.length || 0) > 0;

              return (
                <article class="device-card">
                  <div>
                    <div class="device-card-head">
                      <button
                        type="button"
                        class="device-card-title"
                        onClick={() => props.onOpenNode(n.id, 'overview')}
                      >
                        <span class="node-icon-wrap" style={{ color: n.status === 'online' ? 'var(--accent)' : 'var(--muted)' }}>
                          <Show
                            when={n.kind === 'mcu'}
                            fallback={
                              <Show when={isPi()} fallback={<IconComputer size={18} />}>
                                <IconRaspberryPi size={18} />
                              </Show>
                            }
                          >
                            <IconMcu size={18} />
                          </Show>
                        </span>
                        <span style={{ 'min-width': 0 }}>
                          <div class="node-name" style={{ 'font-size': '15px' }}>{n.name}</div>
                          <div class="node-sub mono">{model() || n.connection_mode} · {ip()}</div>
                        </span>
                      </button>

                      <span class={['badge', { online: n.status === 'online' }]}>
                        <span class={['led', { online: n.status === 'online' }]} />
                        <span>{n.status}</span>
                      </span>
                    </div>

                    <div class="device-card-body">
                      <Show
                        when={n.kind === 'computer'}
                        fallback={
                          <div class="device-meta-line">
                            <span>{actionCount()} declared actions</span>
                            <span class="mono">
                              {hasStream() ? 'MJPEG Live' : 'Telemetry'}
                              {cpuTemp() !== null ? ` · ${cpuTemp()!.toFixed(1)}°C` : ''}
                            </span>
                          </div>
                        }
                      >
                        <div class="device-meta-line">
                          <span class="mono">
                            {[strVal(n.telemetry, 'os') || strVal(n.metadata, 'os'), strVal(n.telemetry, 'arch') || strVal(n.metadata, 'arch')]
                              .filter(Boolean)
                              .join(' / ') || n.connection_mode}
                          </span>
                          <span class="mono">
                            {cpuTemp() !== null ? `${cpuTemp()!.toFixed(1)}°C` : ''}
                            {cpuTemp() !== null && uptimeSec() !== null ? ' · ' : ''}
                            {uptimeSec() !== null ? `up ${formatDuration(uptimeSec()!)}` : ''}
                          </span>
                        </div>
                        <Show when={memUsedPct() !== null}>
                          <div>
                            <div class="device-meta-line" style={{ 'font-size': '11px', color: 'var(--muted)' }}>
                              <span>Memory</span>
                              <span class="mono">{memUsedPct()}% used ({memAvail()} MB free)</span>
                            </div>
                            <div class="meter-bar">
                              <div class="meter-fill online" style={{ width: `${memUsedPct()}%` }} />
                            </div>
                          </div>
                        </Show>
                      </Show>
                    </div>
                  </div>

                  <div class="device-card-foot">
                    <Show
                      when={n.kind === 'computer'}
                      fallback={
                        <button
                          type="button"
                          class="btn-sm primary"
                          onClick={() => props.onOpenNode(n.id, 'overview')}
                        >
                          <IconCamera size={14} />
                          <span>Open Studio</span>
                        </button>
                      }
                    >
                      <button type="button" class="btn-sm" onClick={() => props.onOpenNode(n.id, 'terminal')}>
                        <IconTerminal size={13} />
                        <span>Terminal</span>
                      </button>
                      <button type="button" class="btn-sm" onClick={() => props.onOpenNode(n.id, 'desktop')}>
                        <IconDesktop size={13} />
                        <span>Desktop</span>
                      </button>
                      <button type="button" class="btn-sm" onClick={() => props.onOpenNode(n.id, 'files')}>
                        <IconFolder size={13} />
                        <span>Files</span>
                      </button>
                    </Show>
                  </div>
                </article>
              );
            }}
          </For>
        </div>
      </div>
    </Show>
  );
}
