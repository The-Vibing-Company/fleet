import { useEffect, useMemo, useState } from 'preact/hooks';
import { apiFetch, FleetNode, getStoredToken, setStoredToken, wsURL } from './api';
import { TerminalView } from './components/TerminalView';
import { DesktopView } from './components/DesktopView';
import { FilesView } from './components/FilesView';
import { MCUView } from './components/MCUView';
import { ConnectModal } from './components/ConnectModal';

type ComputerTab = 'overview' | 'terminal' | 'desktop' | 'files';

export function App() {
  const [token, setToken] = useState(getStoredToken);
  const [loginInput, setLoginInput] = useState('');
  const [loginErr, setLoginErr] = useState('');

  const [nodes, setNodes] = useState<FleetNode[]>([]);
  const [selectedId, setSelectedId] = useState('');
  const [search, setSearch] = useState('');
  const [computerTab, setComputerTab] = useState<ComputerTab>('overview');
  const [showConnect, setShowConnect] = useState(false);

  // Quick Exec state for Computer Overview
  const [cmdInput, setCmdInput] = useState('uname -a');
  const [cmdOutput, setCmdOutput] = useState('');
  const [cmdRunning, setCmdRunning] = useState(false);

  const loadNodes = async (tok = token) => {
    if (!tok) return;
    try {
      const res = await apiFetch<{ items: FleetNode[] }>('/api/v1/nodes', tok);
      const list = res.items || [];
      setNodes(list);
      setSelectedId((prev) => (prev && list.some((n) => n.id === prev) ? prev : list[0]?.id || ''));
    } catch (err) {
      if ((err as Error).message.includes('invalid api token')) {
        setStoredToken('');
        setToken('');
      }
    }
  };

  useEffect(() => {
    if (!token) return;
    loadNodes(token);

    let closed = false;
    let ws: WebSocket | null = null;
    const connectEvents = () => {
      if (closed) return;
      ws = new WebSocket(wsURL('/api/v1/events', token));
      ws.onmessage = () => {
        loadNodes(token);
      };
      ws.onclose = () => {
        if (!closed) {
          setTimeout(connectEvents, 3000);
        }
      };
    };
    connectEvents();

    return () => {
      closed = true;
      ws?.close();
    };
  }, [token]);

  const handleLogin = async (e: Event) => {
    e.preventDefault();
    setLoginErr('');
    const candidate = loginInput.trim();
    if (!candidate) return;
    try {
      await apiFetch('/api/v1/nodes', candidate);
      setStoredToken(candidate);
      setToken(candidate);
    } catch (err) {
      setLoginErr((err as Error).message);
    }
  };

  const filtered = useMemo(() => {
    const q = search.trim().toLowerCase();
    if (!q) return nodes;
    return nodes.filter(
      (n) =>
        n.name.toLowerCase().includes(q) ||
        n.id.toLowerCase().includes(q) ||
        (n.host || '').toLowerCase().includes(q)
    );
  }, [nodes, search]);

  const computers = filtered.filter((n) => n.kind === 'computer');
  const mcus = filtered.filter((n) => n.kind === 'mcu');
  const selected = nodes.find((n) => n.id === selectedId) || null;

  const runQuickExec = async (e: Event) => {
    e.preventDefault();
    if (!selected || !cmdInput.trim()) return;
    setCmdRunning(true);
    try {
      const res = await apiFetch<{ stdout: string; stderr: string; exit_code: number; duration_ms: number }>(
        `/api/v1/nodes/${encodeURIComponent(selected.id)}/exec`,
        token,
        { method: 'POST', body: JSON.stringify({ command: cmdInput }) }
      );
      setCmdOutput(
        `exit ${res.exit_code} (${res.duration_ms} ms)\n` +
          (res.stdout ? `\n${res.stdout}` : '') +
          (res.stderr ? `\n[stderr]\n${res.stderr}` : '')
      );
    } catch (err) {
      setCmdOutput(`Error: ${(err as Error).message}`);
    } finally {
      setCmdRunning(false);
    }
  };

  const deleteSelected = async () => {
    if (!selected) return;
    await apiFetch(`/api/v1/nodes/${encodeURIComponent(selected.id)}`, token, { method: 'DELETE' });
    setSelectedId('');
    await loadNodes();
  };

  if (!token) {
    return (
      <div class="login-shell">
        <form class="login-card" onSubmit={handleLogin}>
          <div class="brand" style={{ marginBottom: '12px' }}>
            <span class="brand-mark" />
            <span>Fleet Control Deck</span>
          </div>
          <p class="node-sub" style={{ marginBottom: '16px' }}>
            Enter your Fleet API token (printed in <span class="mono">fleetd</span> startup logs) to access machines, headless desktops, and microcontrollers.
          </p>
          <div class="form-row">
            <label>API Token</label>
            <input
              type="password"
              class="mono"
              value={loginInput}
              onInput={(e) => setLoginInput((e.target as HTMLInputElement).value)}
              placeholder="flt_adm_..."
              required
            />
          </div>
          {loginErr && <div style={{ color: '#ff8e8e', marginBottom: '10px', fontSize: '12px' }}>{loginErr}</div>}
          <button type="submit" class="primary" style={{ width: '100%', justifyContent: 'center' }}>
            Unlock Console
          </button>
        </form>
      </div>
    );
  }

  return (
    <div class="layout">
      <aside class="rail">
        <div class="rail-head">
          <div class="brand">
            <span class="brand-mark" />
            <span>Fleet</span>
          </div>
          <button class="primary" onClick={() => setShowConnect(true)}>+ Add</button>
        </div>

        <div class="rail-search">
          <input
            placeholder="Filter nodes..."
            value={search}
            onInput={(e) => setSearch((e.target as HTMLInputElement).value)}
          />
        </div>

        <div class="rail-list">
          <div class="section-label">
            <span>Computers</span>
            <span class="mono">{computers.length}</span>
          </div>
          {computers.map((n) => (
            <button
              key={n.id}
              class={`node-item ${selected?.id === n.id ? 'active' : ''}`}
              onClick={() => {
                setSelectedId(n.id);
                setCmdOutput('');
              }}
            >
              <div class="node-main">
                <span class={`led ${n.status === 'online' ? 'online' : ''}`} />
                <div style={{ minWidth: 0 }}>
                  <div class="node-name">{n.name}</div>
                  <div class="node-sub mono">{n.connection_mode} · {n.host || n.id}</div>
                </div>
              </div>
            </button>
          ))}

          <div class="section-label" style={{ marginTop: '10px' }}>
            <span>Microcontrollers</span>
            <span class="mono">{mcus.length}</span>
          </div>
          {mcus.map((n) => (
            <button
              key={n.id}
              class={`node-item ${selected?.id === n.id ? 'active' : ''}`}
              onClick={() => setSelectedId(n.id)}
            >
              <div class="node-main">
                <span class={`led ${n.status === 'online' ? 'online' : ''}`} />
                <div style={{ minWidth: 0 }}>
                  <div class="node-name">{n.name}</div>
                  <div class="node-sub mono">{n.connection_mode} · {n.id}</div>
                </div>
              </div>
            </button>
          ))}

          {nodes.length === 0 && (
            <div style={{ padding: '16px 10px', color: 'var(--muted)', fontSize: '12px' }}>
              No devices registered yet. Click <strong>+ Add</strong> to connect a computer or microcontroller.
            </div>
          )}
        </div>

        <div class="rail-foot">
          <button style={{ flex: 1, justifyContent: 'center' }} onClick={() => setShowConnect(true)}>
            API & MCP
          </button>
          <button
            onClick={() => {
              setStoredToken('');
              setToken('');
            }}
          >
            Lock
          </button>
        </div>
      </aside>

      <main class="stage">
        {!selected ? (
          <div class="stage-body" style={{ display: 'flex', alignItems: 'center', justifyContent: 'center' }}>
            <div class="panel" style={{ maxWidth: '460px', textAlign: 'center' }}>
              <h2>Ready to manage your fleet</h2>
              <p class="node-sub" style={{ marginBottom: '16px' }}>
                Add an SSH computer, install the lightweight dial-home daemon on a remote machine, or connect a microcontroller with live camera feed.
              </p>
              <button class="primary" onClick={() => setShowConnect(true)}>Connect First Device</button>
            </div>
          </div>
        ) : (
          <>
            <header class="stage-header">
              <div class="stage-title">
                <span class={`led ${selected.status === 'online' ? 'online' : ''}`} />
                <h1>{selected.name}</h1>
                <span class="badge mono">{selected.id}</span>
                <span class="badge mono">{selected.kind} / {selected.connection_mode}</span>
              </div>
              <div style={{ display: 'flex', gap: '8px', alignItems: 'center', flexWrap: 'wrap' }}>
                {selected.kind === 'computer' && (
                  <div class="tabs">
                    {(['overview', 'terminal', 'desktop', 'files'] as ComputerTab[]).map((t) => (
                      <button
                        key={t}
                        class={`tab-btn ${computerTab === t ? 'active' : ''}`}
                        onClick={() => setComputerTab(t)}
                      >
                        {t.charAt(0).toUpperCase() + t.slice(1)}
                      </button>
                    ))}
                  </div>
                )}
                <button class="danger" onClick={deleteSelected}>Remove</button>
              </div>
            </header>

            {selected.kind === 'mcu' ? (
              <div class="stage-body">
                <MCUView node={selected} token={token} />
              </div>
            ) : computerTab === 'terminal' ? (
              <div class="stage-body full">
                <TerminalView nodeId={selected.id} token={token} />
              </div>
            ) : computerTab === 'desktop' ? (
              <div class="stage-body full">
                <DesktopView nodeId={selected.id} token={token} />
              </div>
            ) : computerTab === 'files' ? (
              <div class="stage-body">
                <FilesView nodeId={selected.id} token={token} />
              </div>
            ) : (
              <div class="stage-body">
                <div class="grid-2">
                  <div class="panel">
                    <h2>Machine Details</h2>
                    <div class="kv-grid">
                      <div class="kv-k">Status</div>
                      <div class="mono">{selected.status}</div>
                      <div class="kv-k">Mode</div>
                      <div class="mono">{selected.connection_mode}</div>
                      <div class="kv-k">Host</div>
                      <div class="mono">{selected.host || 'dial-home tunnel'}</div>
                      <div class="kv-k">SSH / VNC Port</div>
                      <div class="mono">{selected.ssh_port || 22} / {selected.vnc_port || 5999}</div>
                      <div class="kv-k">Metadata</div>
                      <div class="mono" style={{ fontSize: '12px' }}>{JSON.stringify(selected.metadata || {})}</div>
                      <div class="kv-k">Telemetry</div>
                      <div class="mono" style={{ fontSize: '12px' }}>{JSON.stringify(selected.telemetry || {})}</div>
                    </div>
                  </div>

                  <div class="panel">
                    <h2>Quick Command</h2>
                    <form onSubmit={runQuickExec} style={{ display: 'flex', gap: '8px', marginBottom: '12px' }}>
                      <input
                        class="mono"
                        style={{ flex: 1 }}
                        value={cmdInput}
                        onInput={(e) => setCmdInput((e.target as HTMLInputElement).value)}
                        placeholder="uname -a"
                      />
                      <button type="submit" class="primary" disabled={cmdRunning}>
                        {cmdRunning ? 'Running...' : 'Run'}
                      </button>
                    </form>
                    {cmdOutput && <div class="pre-out">{cmdOutput}</div>}
                  </div>
                </div>
              </div>
            )}
          </>
        )}
      </main>

      {showConnect && (
        <ConnectModal
          token={token}
          onClose={() => setShowConnect(false)}
          onCreated={() => loadNodes()}
        />
      )}
    </div>
  );
}
