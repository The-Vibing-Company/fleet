import { useEffect, useState } from 'preact/hooks';
import { apiFetch, APIKeyRecord } from '../api';

interface Props {
  token: string;
  onClose: () => void;
  onCreated: () => void;
}

export function ConnectModal({ token, onClose, onCreated }: Props) {
  const [tab, setTab] = useState<'ssh' | 'agent' | 'mcu' | 'keys'>('agent');
  const [name, setName] = useState('');
  const [host, setHost] = useState('');
  const [sshPort, setSshPort] = useState(22);
  const [sshUser, setSshUser] = useState('ubuntu');
  const [sshAuthType, setSshAuthType] = useState<'key' | 'password'>('key');
  const [sshSecret, setSshSecret] = useState('');
  const [vncPort, setVncPort] = useState(5999);
  const [err, setErr] = useState('');

  const [keys, setKeys] = useState<APIKeyRecord[]>([]);
  const [newKeyName, setNewKeyName] = useState('');
  const [newKeyScope, setNewKeyScope] = useState('operator');
  const [createdSecret, setCreatedSecret] = useState('');
  const [deviceToken, setDeviceToken] = useState('');
  const [headlessFlag, setHeadlessFlag] = useState(true);

  const origin = location.origin;

  const loadKeys = async () => {
    try {
      const res = await apiFetch<{ items: APIKeyRecord[] }>('/api/v1/keys', token);
      setKeys(res.items || []);
    } catch {
      // ignore if non-admin token
    }
  };

  useEffect(() => {
    loadKeys();
  }, []);

  const createSSHNode = async (e: Event) => {
    e.preventDefault();
    setErr('');
    try {
      await apiFetch('/api/v1/nodes', token, {
        method: 'POST',
        body: JSON.stringify({
          name,
          kind: 'computer',
          connection_mode: 'direct',
          host,
          ssh_port: Number(sshPort),
          ssh_user: sshUser,
          ssh_auth_type: sshAuthType,
          ssh_secret: sshSecret,
          vnc_host: '127.0.0.1',
          vnc_port: Number(vncPort),
        }),
      });
      onCreated();
      onClose();
    } catch (ex) {
      setErr((ex as Error).message);
    }
  };

  const generateKey = async (scope: string, keyName: string, isDevice = false) => {
    setErr('');
    try {
      const res = await apiFetch<{ secret: string }>('/api/v1/keys', token, {
        method: 'POST',
        body: JSON.stringify({ name: keyName || `${scope}-key`, scope }),
      });
      if (isDevice) setDeviceToken(res.secret);
      else setCreatedSecret(res.secret);
      await loadKeys();
    } catch (ex) {
      setErr((ex as Error).message);
    }
  };

  const activeToken = deviceToken || token;
  const linuxAgentOneLiner = `curl -fsSL "${origin}/install-agent.sh?token=${encodeURIComponent(activeToken)}${headlessFlag ? '&headless=1' : ''}" | sh`;
  const winAgentOneLiner = `irm "${origin}/install-agent.ps1?token=${encodeURIComponent(activeToken)}" | iex`;

  const mcpConfig = JSON.stringify(
    {
      mcpServers: {
        fleet: {
          command: 'fleet-mcp',
          args: ['--server', origin, '--token', createdSecret || '<YOUR_API_KEY>'],
        },
      },
    },
    null,
    2
  );

  return (
    <div class="modal-backdrop" onClick={(e) => e.target === e.currentTarget && onClose()}>
      <div class="modal">
        <div class="modal-head">
          <strong>Add Device & Integrations</strong>
          <button onClick={onClose}>Close</button>
        </div>
        <div style={{ padding: '10px 18px', borderBottom: '1px solid var(--border)', display: 'flex', gap: '8px', flexWrap: 'wrap' }}>
          <button class={`tab-btn ${tab === 'agent' ? 'active' : ''}`} onClick={() => setTab('agent')}>Install Machine Daemon</button>
          <button class={`tab-btn ${tab === 'ssh' ? 'active' : ''}`} onClick={() => setTab('ssh')}>Direct SSH Computer</button>
          <button class={`tab-btn ${tab === 'mcu' ? 'active' : ''}`} onClick={() => setTab('mcu')}>Microcontroller</button>
          <button class={`tab-btn ${tab === 'keys' ? 'active' : ''}`} onClick={() => setTab('keys')}>API Keys & MCP</button>
        </div>
        <div class="modal-body">
          {err && <div style={{ color: '#ff8e8e', marginBottom: '10px' }}>{err}</div>}

          {tab === 'agent' && (
            <div style={{ display: 'flex', flexDirection: 'column', gap: '12px' }}>
              <div style={{ display: 'flex', gap: '10px', alignItems: 'center', flexWrap: 'wrap' }}>
                <button class="primary" onClick={() => generateKey('device', 'agent-node', true)}>
                  Generate Dedicated Device Token
                </button>
                <label style={{ display: 'flex', alignItems: 'center', gap: '6px' }}>
                  <input type="checkbox" checked={headlessFlag} onChange={(e) => setHeadlessFlag((e.target as HTMLInputElement).checked)} />
                  Install Linux headless desktop packages (Xvnc/Xvfb)
                </label>
              </div>
              <div>
                <div class="node-sub" style={{ marginBottom: '4px' }}>Linux / macOS (One-Command Daemon Installer):</div>
                <div class="pre-out">{linuxAgentOneLiner}</div>
              </div>
              <div>
                <div class="node-sub" style={{ marginBottom: '4px' }}>Windows PowerShell (One-Command Daemon Installer):</div>
                <div class="pre-out">{winAgentOneLiner}</div>
              </div>
            </div>
          )}

          {tab === 'ssh' && (
            <form onSubmit={createSSHNode}>
              <div class="grid-2">
                <div class="form-row">
                  <label>Display Name</label>
                  <input required value={name} onInput={(e) => setName((e.target as HTMLInputElement).value)} placeholder="Home Server" />
                </div>
                <div class="form-row">
                  <label>Host / Tailscale IP</label>
                  <input required value={host} onInput={(e) => setHost((e.target as HTMLInputElement).value)} placeholder="192.168.1.50" />
                </div>
                <div class="form-row">
                  <label>SSH User</label>
                  <input required value={sshUser} onInput={(e) => setSshUser((e.target as HTMLInputElement).value)} />
                </div>
                <div class="form-row">
                  <label>SSH Port / Headless VNC Port</label>
                  <div style={{ display: 'flex', gap: '8px' }}>
                    <input type="number" style={{ width: '50%' }} value={sshPort} onInput={(e) => setSshPort(Number((e.target as HTMLInputElement).value))} />
                    <input type="number" style={{ width: '50%' }} value={vncPort} onInput={(e) => setVncPort(Number((e.target as HTMLInputElement).value))} />
                  </div>
                </div>
              </div>
              <div class="form-row">
                <label>SSH Auth Type</label>
                <select value={sshAuthType} onChange={(e) => setSshAuthType((e.target as HTMLSelectElement).value as 'key' | 'password')}>
                  <option value="key">Private Key (PEM)</option>
                  <option value="password">Password</option>
                </select>
              </div>
              <div class="form-row">
                <label>{sshAuthType === 'key' ? 'Private Key PEM' : 'SSH Password'}</label>
                {sshAuthType === 'key' ? (
                  <textarea rows={5} class="mono" value={sshSecret} onInput={(e) => setSshSecret((e.target as HTMLTextAreaElement).value)} placeholder="-----BEGIN OPENSSH PRIVATE KEY-----" />
                ) : (
                  <input type="password" value={sshSecret} onInput={(e) => setSshSecret((e.target as HTMLInputElement).value)} />
                )}
              </div>
              <button type="submit" class="primary">Add Computer</button>
            </form>
          )}

          {tab === 'mcu' && (
            <div style={{ display: 'flex', flexDirection: 'column', gap: '12px' }}>
              <div class="node-sub">
                Microcontrollers connect outbound via WebSocket (<span class="mono">/api/v1/mcu/connect</span>) or HTTP polling (<span class="mono">POST /api/v1/mcu/&lt;id&gt;/ping</span>) with zero SSH.
              </div>
              <div>
                <div class="node-sub" style={{ marginBottom: '4px' }}>Test immediately with Virtual Camera MCU Simulator:</div>
                <div class="pre-out">{`fleet-sim-mcu --server ${origin} --token ${activeToken} --id sim-cam-01`}</div>
              </div>
              <div>
                <div class="node-sub" style={{ marginBottom: '4px' }}>MicroPython / ESP32-CAM SDKs included in repository:</div>
                <div class="pre-out">{`mcu/micropython/fleet_mcu.py\nmcu/micropython/examples/esp32_cam.py\nmcu/micropython/examples/pico_w_gpio.py\nmcu/esp32_arduino/fleet_esp32_cam/fleet_esp32_cam.ino`}</div>
              </div>
            </div>
          )}

          {tab === 'keys' && (
            <div style={{ display: 'flex', flexDirection: 'column', gap: '14px' }}>
              <div style={{ display: 'flex', gap: '8px', flexWrap: 'wrap' }}>
                <input placeholder="Key name" value={newKeyName} onInput={(e) => setNewKeyName((e.target as HTMLInputElement).value)} />
                <select value={newKeyScope} onChange={(e) => setNewKeyScope((e.target as HTMLSelectElement).value)}>
                  <option value="operator">operator (API + MCP)</option>
                  <option value="device">device (agent / MCU)</option>
                  <option value="admin">admin (full access)</option>
                </select>
                <button class="primary" onClick={() => generateKey(newKeyScope, newKeyName)}>Create Key</button>
              </div>
              {createdSecret && (
                <div>
                  <div class="node-sub" style={{ color: 'var(--accent)' }}>New API Secret (copy now):</div>
                  <div class="pre-out">{createdSecret}</div>
                </div>
              )}
              <div>
                <div class="node-sub" style={{ marginBottom: '4px' }}>MCP Streamable HTTP Endpoint:</div>
                <div class="pre-out">{`POST ${origin}/mcp\nAuthorization: Bearer <YOUR_API_KEY>`}</div>
              </div>
              <div>
                <div class="node-sub" style={{ marginBottom: '4px' }}>MCP stdio Client Config (Claude Desktop / Cursor / Antigravity):</div>
                <div class="pre-out">{mcpConfig}</div>
              </div>
              <div>
                <div class="node-sub" style={{ marginBottom: '4px' }}>Existing Keys ({keys.length}):</div>
                {keys.map((k) => (
                  <div key={k.id} style={{ display: 'flex', justifyContent: 'space-between', padding: '6px 0', borderBottom: '1px solid var(--border)' }}>
                    <span class="mono">{k.name} · {k.prefix}... · {k.scope}</span>
                    <button class="danger" onClick={async () => { await apiFetch(`/api/v1/keys/${k.id}`, token, { method: 'DELETE' }); await loadKeys(); }}>
                      Revoke
                    </button>
                  </div>
                ))}
              </div>
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
