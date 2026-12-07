import { createEffect, createMemo, createSignal, For, Match, Show, Switch } from 'solid-js';
import { apiFetch, APIKeyRecord, SessionInfo } from '../api';
import { CodeBlock } from './CodeBlock';
import {
  IconClose,
  IconComputer,
  IconKey,
  IconMcu,
  IconRaspberryPi,
  IconTerminal,
  ToggleSwitch,
} from './Icons';

export type ConnectTab = 'agent' | 'rpi' | 'ssh' | 'mcu' | 'keys';

interface Props {
  token: string;
  session: SessionInfo | null;
  initialTab?: ConnectTab;
  onClose: () => void;
  onCreated: () => void;
  onToast?: (msg: string, tone?: 'default' | 'success' | 'error') => void;
}

export function ConnectModal(props: Props) {
  const [tab, setTab] = createSignal<ConnectTab>(props.initialTab || 'agent');
  const [name, setName] = createSignal('');
  const [host, setHost] = createSignal('');
  const [sshPort, setSshPort] = createSignal(22);
  const [sshUser, setSshUser] = createSignal('ubuntu');
  const [sshAuthType, setSshAuthType] = createSignal<'key' | 'password'>('key');
  const [sshSecret, setSshSecret] = createSignal('');
  const [vncPort, setVncPort] = createSignal(5999);
  const [err, setErr] = createSignal('');

  const [keys, setKeys] = createSignal<APIKeyRecord[]>([]);
  const [newKeyName, setNewKeyName] = createSignal('');
  const [newKeyScope, setNewKeyScope] = createSignal('operator');
  const [createdSecret, setCreatedSecret] = createSignal('');
  const [deviceToken, setDeviceToken] = createSignal('');
  const [generatingToken, setGeneratingToken] = createSignal(false);
  const [confirmRevokeId, setConfirmRevokeId] = createSignal('');
  const [headlessFlag, setHeadlessFlag] = createSignal(true);

  const [rpiName, setRpiName] = createSignal('rpi-lab');
  const [rpiModel, setRpiModel] = createSignal<'auto' | 'pi4' | 'pi5'>('auto');
  const [rpiDevice, setRpiDevice] = createSignal('/dev/sdX');
  const [rpiWifiSSID, setRpiWifiSSID] = createSignal('');
  const [rpiWifiCountry, setRpiWifiCountry] = createSignal('US');
  const [rpiHeadless, setRpiHeadless] = createSignal(true);
  const [rpiPcieGen3, setRpiPcieGen3] = createSignal(false);

  const [serverURL, setServerURL] = createSignal(
    props.session?.public_url || props.session?.suggested_urls?.[0] || location.origin
  );

  createEffect(
    () => props.initialTab,
    (next) => {
      if (next) setTab(next);
    }
  );

  createEffect(
    () => [props.session?.public_url, props.session?.suggested_urls?.[0]] as const,
    ([pub, first]) => {
      if (pub) setServerURL(pub);
      else if (first) setServerURL(first);
    }
  );

  const loadKeys = async () => {
    try {
      const res = await apiFetch<{ items: APIKeyRecord[] }>('/api/v1/keys', props.token);
      setKeys(res.items || []);
    } catch {
      // non-admin token cannot list keys
    }
  };

  createEffect(
    () => props.token,
    () => {
      void loadKeys();
    }
  );

  const generateKey = async (scope: string, keyName: string, isDevice = false) => {
    setErr('');
    setGeneratingToken(true);
    try {
      const res = await apiFetch<{ secret: string }>('/api/v1/keys', props.token, {
        method: 'POST',
        body: JSON.stringify({ name: keyName || `${scope}-key`, scope }),
      });
      if (isDevice) {
        setDeviceToken(res.secret);
        props.onToast?.('Scoped device token generated', 'success');
      } else {
        setCreatedSecret(res.secret);
        props.onToast?.('API key created', 'success');
      }
      await loadKeys();
    } catch (ex) {
      setErr((ex as Error).message);
    } finally {
      setGeneratingToken(false);
    }
  };

  const createSSHNode = async (e: SubmitEvent) => {
    e.preventDefault();
    setErr('');
    try {
      await apiFetch('/api/v1/nodes', props.token, {
        method: 'POST',
        body: JSON.stringify({
          name: name(),
          kind: 'computer',
          connection_mode: 'direct',
          host: host(),
          ssh_port: Number(sshPort()),
          ssh_user: sshUser(),
          ssh_auth_type: sshAuthType(),
          ssh_secret: sshSecret(),
          vnc_host: '127.0.0.1',
          vnc_port: Number(vncPort()),
        }),
      });
      props.onToast?.('SSH computer added', 'success');
      props.onCreated();
      props.onClose();
    } catch (ex) {
      setErr((ex as Error).message);
    }
  };

  const cleanServer = createMemo(() => serverURL().trim().replace(/\/+$/, '') || location.origin);
  const activeDeviceToken = createMemo(() => deviceToken() || '<GENERATE_DEVICE_TOKEN>');
  const isLocalOnly = createMemo(() => cleanServer().includes('127.0.0.1') || cleanServer().includes('localhost'));

  const linuxAgentOneLiner = createMemo(
    () =>
      `curl -fsSL "${cleanServer()}/install-agent.sh?token=${encodeURIComponent(activeDeviceToken())}${headlessFlag() ? '&headless=1' : ''}" | sh`
  );
  const winAgentOneLiner = createMemo(
    () => `irm "${cleanServer()}/install-agent.ps1?token=${encodeURIComponent(activeDeviceToken())}" | iex`
  );

  const rpiDownloadCmd = createMemo(() => {
    const flags = [
      `--device ${rpiDevice() || '/dev/sdX'}`,
      `--server ${cleanServer()}`,
      `--token ${activeDeviceToken()}`,
      `--name ${rpiName() || 'rpi-lab'}`,
      rpiModel() !== 'auto' ? `--model ${rpiModel()}` : '',
      rpiWifiSSID() ? `--wifi-ssid "${rpiWifiSSID()}" --wifi-pass "<WIFI_PASS>" --wifi-country ${rpiWifiCountry() || 'US'}` : '',
      rpiHeadless() ? '--headless' : '',
      rpiPcieGen3() ? '--pcie-gen3' : '',
    ]
      .filter(Boolean)
      .join(' \\\n  ');
    return `curl -fsSL "${cleanServer()}/downloads/flash-rpi-agent.sh" -o flash-rpi-agent.sh && chmod +x flash-rpi-agent.sh\nsudo ./flash-rpi-agent.sh \\\n  ${flags}`;
  });

  const mcpConfig = createMemo(() =>
    JSON.stringify(
      {
        mcpServers: {
          fleet: {
            command: 'fleet-mcp',
            args: ['--server', cleanServer(), '--token', createdSecret() || '<OPERATOR_API_KEY>'],
          },
        },
      },
      null,
      2
    )
  );

  const canManageKeys = createMemo(
    () => props.session?.via === 'ingress' || props.session?.scope === 'admin' || keys().length > 0
  );
  const showDeviceBar = createMemo(() => tab() === 'agent' || tab() === 'rpi' || tab() === 'mcu');

  return (
    <div class="modal-backdrop" onClick={(e) => e.target === e.currentTarget && props.onClose()}>
      <div class="modal" role="dialog" aria-modal="true" aria-label="Add Device and Integrations">
        <div class="modal-head">
          <strong>Add Device &amp; Integrations</strong>
          <button type="button" class="btn-sm" onClick={() => props.onClose()}>
            <IconClose size={14} />
            <span>Close</span>
          </button>
        </div>

        <div class="modal-tabs">
          <div class="tabs" role="tablist">
            <button type="button" role="tab" aria-selected={tab() === 'agent' ? 'true' : 'false'} class={['tab-btn', { active: tab() === 'agent' }]} onClick={() => setTab('agent')}>
              <IconTerminal size={14} />
              <span>Computer Daemon</span>
            </button>
            <button type="button" role="tab" aria-selected={tab() === 'rpi' ? 'true' : 'false'} class={['tab-btn', { active: tab() === 'rpi' }]} onClick={() => setTab('rpi')}>
              <IconRaspberryPi size={14} />
              <span>Raspberry Pi 4 / 5</span>
            </button>
            <button type="button" role="tab" aria-selected={tab() === 'ssh' ? 'true' : 'false'} class={['tab-btn', { active: tab() === 'ssh' }]} onClick={() => setTab('ssh')}>
              <IconComputer size={14} />
              <span>Direct SSH</span>
            </button>
            <button type="button" role="tab" aria-selected={tab() === 'mcu' ? 'true' : 'false'} class={['tab-btn', { active: tab() === 'mcu' }]} onClick={() => setTab('mcu')}>
              <IconMcu size={14} />
              <span>Microcontroller</span>
            </button>
            <button type="button" role="tab" aria-selected={tab() === 'keys' ? 'true' : 'false'} class={['tab-btn', { active: tab() === 'keys' }]} onClick={() => setTab('keys')}>
              <IconKey size={14} />
              <span>API &amp; MCP</span>
            </button>
          </div>
        </div>

        <div class="modal-body">
          <Show when={err()}>
            <div class="notice error">{err()}</div>
          </Show>

          <Show when={showDeviceBar()}>
            <div class="panel" style={{ padding: '13px' }}>
              <div style={{ display: 'flex', 'align-items': 'center', gap: '8px', 'margin-bottom': '10px' }}>
                <span class="step-num mono">01</span>
                <strong style={{ 'font-size': '13px' }}>Target Server &amp; Scoped Device Token</strong>
                <Show when={deviceToken()}>
                  <span class="badge online">Token ready</span>
                </Show>
              </div>
              <div class="grid-2" style={{ gap: '12px' }}>
                <div>
                  <div style={{ 'font-size': '12px', color: 'var(--text-secondary)', 'margin-bottom': '5px' }}>
                    Reachable Fleet Server URL
                  </div>
                  <input
                    class="mono"
                    style={{ width: '100%' }}
                    value={serverURL()}
                    onInput={(e) => setServerURL(e.currentTarget.value)}
                    placeholder="http://homeassistant.local:8080"
                  />
                  <Show when={props.session?.suggested_urls?.length}>
                    <div class="chip-row" style={{ 'margin-top': '6px' }}>
                      <For each={props.session?.suggested_urls || []}>
                        {(u) => (
                          <button
                            type="button"
                            class={['chip-btn mono', { active: cleanServer() === u }]}
                            onClick={() => setServerURL(u)}
                          >
                            {u}
                          </button>
                        )}
                      </For>
                    </div>
                  </Show>
                  <Show when={isLocalOnly()}>
                    <div style={{ 'font-size': '11px', color: 'var(--accent)', 'margin-top': '5px' }}>
                      Using localhost — remote machines on your LAN need your LAN IP or <span class="mono">homeassistant.local</span>.
                    </div>
                  </Show>
                </div>

                <div>
                  <div style={{ 'font-size': '12px', color: 'var(--text-secondary)', 'margin-bottom': '5px' }}>
                    Device-Only Token (<span class="mono">device</span> scope)
                  </div>
                  <div style={{ display: 'flex', gap: '8px', 'align-items': 'center' }}>
                    <input
                      class="mono"
                      style={{ flex: 1, 'min-width': 0 }}
                      value={deviceToken()}
                      onInput={(e) => setDeviceToken(e.currentTarget.value)}
                      placeholder="Click Generate to create flt_dev_..."
                    />
                    <Show when={canManageKeys()}>
                      <button
                        type="button"
                        class="primary"
                        disabled={generatingToken()}
                        onClick={() =>
                          void generateKey('device', tab() === 'rpi' ? rpiName() || 'rpi-node' : 'device-node', true)
                        }
                      >
                        {generatingToken() ? 'Generating...' : deviceToken() ? 'Rotate' : 'Generate'}
                      </button>
                    </Show>
                  </div>
                  <div style={{ 'font-size': '11px', color: 'var(--muted)', 'margin-top': '5px' }}>
                    {deviceToken()
                      ? 'Commands below use this dedicated device-only token.'
                      : 'Generate a scoped device token so admin keys stay off managed machines.'}
                  </div>
                </div>
              </div>
            </div>
          </Show>

          <Switch>
            <Match when={tab() === 'agent'}>
              <ToggleSwitch
                checked={headlessFlag()}
                onChange={setHeadlessFlag}
                label="Install Linux headless virtual desktop (Xvnc / Xvfb)"
                sub="Allows remote desktop viewing and control on monitorless servers and Raspberry Pis."
              />
              <CodeBlock
                stepNumber="02"
                label="Linux / macOS / Raspberry Pi (run on target machine)"
                code={linuxAgentOneLiner()}
                onCopy={() => props.onToast?.('Copied Linux/macOS installer', 'success')}
              />
              <CodeBlock
                label="Windows PowerShell (run on target machine)"
                code={winAgentOneLiner()}
                onCopy={() => props.onToast?.('Copied Windows installer', 'success')}
              />
            </Match>

            <Match when={tab() === 'rpi'}>
              <div class="notice">
                Flash 64-bit Raspberry Pi OS Lite onto an SD card, USB drive, or NVMe drive with <span class="mono">fleet-agent</span>, Wi-Fi, SSH, and optional headless desktop pre-configured for <strong>Pi 4</strong> or <strong>Pi 5</strong>.
              </div>
              <div class="grid-2">
                <div class="form-row">
                  <label>Node Name / Hostname</label>
                  <input value={rpiName()} onInput={(e) => setRpiName(e.currentTarget.value)} placeholder="rpi5-lab" />
                </div>
                <div class="form-row">
                  <label>Target Pi Model</label>
                  <select value={rpiModel()} onChange={(e) => setRpiModel(e.currentTarget.value as 'auto' | 'pi4' | 'pi5')}>
                    <option value="auto">Auto (works on Pi 4 &amp; Pi 5)</option>
                    <option value="pi5">Raspberry Pi 5</option>
                    <option value="pi4">Raspberry Pi 4</option>
                  </select>
                </div>
                <div class="form-row">
                  <label>Target Disk on Flashing Computer</label>
                  <input class="mono" value={rpiDevice()} onInput={(e) => setRpiDevice(e.currentTarget.value)} placeholder="/dev/sdX or /dev/mmcblk0" />
                </div>
                <div class="form-row">
                  <label>Wi-Fi SSID &amp; Country (blank for Ethernet)</label>
                  <div style={{ display: 'flex', gap: '8px' }}>
                    <input style={{ flex: 1 }} value={rpiWifiSSID()} onInput={(e) => setRpiWifiSSID(e.currentTarget.value)} placeholder="MyWiFi" />
                    <input
                      class="mono"
                      style={{ width: '64px' }}
                      value={rpiWifiCountry()}
                      onInput={(e) => setRpiWifiCountry(e.currentTarget.value.toUpperCase())}
                      placeholder="US"
                    />
                  </div>
                </div>
              </div>
              <div style={{ display: 'flex', gap: '20px', 'flex-wrap': 'wrap' }}>
                <ToggleSwitch checked={rpiHeadless()} onChange={setRpiHeadless} label="Auto-install headless desktop on first boot" />
                <ToggleSwitch checked={rpiPcieGen3()} onChange={setRpiPcieGen3} label="Enable Pi 5 NVMe PCIe Gen 3" />
              </div>
              <CodeBlock
                stepNumber="02"
                label="Run on a Linux host with the SD / NVMe drive attached"
                code={rpiDownloadCmd()}
                onCopy={() => props.onToast?.('Copied Raspberry Pi flash command', 'success')}
              />
            </Match>

            <Match when={tab() === 'ssh'}>
              <form onSubmit={createSSHNode}>
                <div class="grid-2">
                  <div class="form-row">
                    <label>Display Name</label>
                    <input required value={name()} onInput={(e) => setName(e.currentTarget.value)} placeholder="Home Server" />
                  </div>
                  <div class="form-row">
                    <label>Host / Tailscale IP</label>
                    <input required value={host()} onInput={(e) => setHost(e.currentTarget.value)} placeholder="192.168.1.50" />
                  </div>
                  <div class="form-row">
                    <label>SSH User</label>
                    <input required value={sshUser()} onInput={(e) => setSshUser(e.currentTarget.value)} />
                  </div>
                  <div class="form-row">
                    <label>SSH Port / VNC Port</label>
                    <div style={{ display: 'flex', gap: '8px' }}>
                      <input type="number" style={{ width: '50%' }} value={sshPort()} onInput={(e) => setSshPort(Number(e.currentTarget.value))} />
                      <input type="number" style={{ width: '50%' }} value={vncPort()} onInput={(e) => setVncPort(Number(e.currentTarget.value))} />
                    </div>
                  </div>
                </div>
                <div class="form-row">
                  <label>SSH Auth Type</label>
                  <select value={sshAuthType()} onChange={(e) => setSshAuthType(e.currentTarget.value as 'key' | 'password')}>
                    <option value="key">Private Key (PEM)</option>
                    <option value="password">Password</option>
                  </select>
                </div>
                <div class="form-row">
                  <label>{sshAuthType() === 'key' ? 'Private Key PEM' : 'SSH Password'}</label>
                  <Show
                    when={sshAuthType() === 'key'}
                    fallback={
                      <input type="password" value={sshSecret()} onInput={(e) => setSshSecret(e.currentTarget.value)} />
                    }
                  >
                    <textarea
                      rows={5}
                      class="mono"
                      value={sshSecret()}
                      onInput={(e) => setSshSecret(e.currentTarget.value)}
                      placeholder="-----BEGIN OPENSSH PRIVATE KEY-----"
                    />
                  </Show>
                </div>
                <button type="submit" class="primary">Add SSH Computer</button>
              </form>
            </Match>

            <Match when={tab() === 'mcu'}>
              <div class="notice">
                Microcontrollers connect outbound via WebSocket (<span class="mono">/api/v1/mcu/connect</span>) or HTTP polling (<span class="mono">POST /api/v1/mcu/&lt;id&gt;/ping</span>) and declare their controls, streams, and telemetry automatically.
              </div>
              <CodeBlock
                stepNumber="02"
                label="Try immediately with the Virtual Camera MCU Simulator"
                code={`fleet-sim-mcu --server ${cleanServer()} --token ${activeDeviceToken()} --id sim-cam-01`}
                onCopy={() => props.onToast?.('Copied simulator command', 'success')}
              />
              <CodeBlock
                label="Included firmware & SDKs in repository"
                code={`mcu/micropython/fleet_mcu.py\nmcu/micropython/examples/esp32_cam.py\nmcu/micropython/examples/pico_w_gpio.py\nmcu/esp32_arduino/fleet_esp32_cam/fleet_esp32_cam.ino`}
                onCopy={() => props.onToast?.('Copied SDK paths', 'success')}
              />
            </Match>

            <Match when={tab() === 'keys'}>
              <Show when={canManageKeys()}>
                <div style={{ display: 'flex', gap: '8px', 'flex-wrap': 'wrap' }}>
                  <input
                    placeholder="Key name (e.g. claude-desktop)"
                    value={newKeyName()}
                    onInput={(e) => setNewKeyName(e.currentTarget.value)}
                  />
                  <select value={newKeyScope()} onChange={(e) => setNewKeyScope(e.currentTarget.value)}>
                    <option value="operator">operator (API + MCP)</option>
                    <option value="device">device (agent / MCU)</option>
                    <option value="admin">admin (full access)</option>
                  </select>
                  <button type="button" class="primary" onClick={() => void generateKey(newKeyScope(), newKeyName())}>
                    Create Key
                  </button>
                </div>
              </Show>

              <Show when={createdSecret()}>
                <CodeBlock
                  label="New API Secret (copy now — shown once)"
                  code={createdSecret()}
                  onCopy={() => props.onToast?.('Copied API secret', 'success')}
                />
              </Show>

              <CodeBlock
                label="MCP Streamable HTTP Endpoint"
                code={`POST ${cleanServer()}/mcp\nAuthorization: Bearer ${createdSecret() || '<OPERATOR_API_KEY>'}`}
                onCopy={() => props.onToast?.('Copied MCP HTTP config', 'success')}
              />
              <CodeBlock
                label="MCP stdio Client Config (Claude Desktop / Cursor / Antigravity)"
                code={mcpConfig()}
                onCopy={() => props.onToast?.('Copied MCP JSON config', 'success')}
              />

              <div>
                <div style={{ 'font-size': '12px', color: 'var(--text-secondary)', 'margin-bottom': '6px' }}>
                  Existing Keys ({keys().length})
                </div>
                <div class="action-list">
                  <For
                    each={keys()}
                    fallback={<div class="node-sub">No API keys listed (admin session required to manage keys).</div>}
                  >
                    {(k) => (
                      <div class="action-row" style={{ display: 'flex', 'justify-content': 'space-between', 'align-items': 'center', gap: '8px' }}>
                        <span class="mono" style={{ 'font-size': '12px' }}>{k.name} · {k.prefix}... · {k.scope}</span>
                        <Show
                          when={confirmRevokeId() === k.id}
                          fallback={
                            <button type="button" class="danger btn-sm" onClick={() => setConfirmRevokeId(k.id)}>
                              Revoke
                            </button>
                          }
                        >
                          <div style={{ display: 'flex', gap: '6px' }}>
                            <button
                              type="button"
                              class="danger btn-sm"
                              onClick={async () => {
                                await apiFetch(`/api/v1/keys/${k.id}`, props.token, { method: 'DELETE' });
                                setConfirmRevokeId('');
                                props.onToast?.('API key revoked');
                                await loadKeys();
                              }}
                            >
                              Confirm Revoke
                            </button>
                            <button type="button" class="btn-sm" onClick={() => setConfirmRevokeId('')}>Cancel</button>
                          </div>
                        </Show>
                      </div>
                    )}
                  </For>
                </div>
              </div>
            </Match>
          </Switch>
        </div>
      </div>
    </div>
  );
}
