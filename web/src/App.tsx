import { createEffect, createMemo, createSignal, For, Match, onSettled, Show, Switch } from 'solid-js';
import {
  apiFetch,
  copyToClipboard,
  FleetNode,
  formatDuration,
  getStoredToken,
  SessionInfo,
  setStoredToken,
  wsURL,
} from './api';
import { TerminalView } from './components/TerminalView';
import { DesktopView } from './components/DesktopView';
import { FilesView } from './components/FilesView';
import { MCUView } from './components/MCUView';
import { ConnectModal, ConnectTab } from './components/ConnectModal';
import { FleetOverview } from './components/FleetOverview';
import { CommandAction, CommandPalette } from './components/CommandPalette';
import { ToastItem, ToastStack } from './components/Toast';
import {
  IconChevronRight,
  IconClock,
  IconComputer,
  IconCopy,
  IconCpu,
  IconDesktop,
  IconEdit,
  IconFleetMark,
  IconFolder,
  IconHomeAssistant,
  IconKey,
  IconLock,
  IconMcu,
  IconMenu,
  IconMemory,
  IconOverview,
  IconPlus,
  IconRaspberryPi,
  IconSearch,
  IconTemp,
  IconTerminal,
} from './components/Icons';

type ComputerTab = 'overview' | 'terminal' | 'desktop' | 'files';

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

export function App() {
  const [token, setToken] = createSignal(getStoredToken());
  const [session, setSession] = createSignal<SessionInfo | null>(null);
  const [checkingSession, setCheckingSession] = createSignal(true);
  const [loginInput, setLoginInput] = createSignal('');
  const [showLoginSecret, setShowLoginSecret] = createSignal(false);
  const [loginErr, setLoginErr] = createSignal('');

  const [nodes, setNodes] = createSignal<FleetNode[]>([]);
  const [activeView, setActiveView] = createSignal<'home' | 'node'>('home');
  const [selectedId, setSelectedId] = createSignal('');
  const [computerTab, setComputerTab] = createSignal<ComputerTab>('overview');
  const [wsLive, setWsLive] = createSignal(false);
  const [drawerOpen, setDrawerOpen] = createSignal(false);

  const [showPalette, setShowPalette] = createSignal(false);
  const [showConnect, setShowConnect] = createSignal(false);
  const [connectTab, setConnectTab] = createSignal<ConnectTab>('agent');

  const [renaming, setRenaming] = createSignal(false);
  const [renameVal, setRenameVal] = createSignal('');
  const [confirmRemove, setConfirmRemove] = createSignal(false);

  const [cmdInput, setCmdInput] = createSignal('uname -a');
  const [cmdHistory, setCmdHistory] = createSignal<string[]>([]);
  const [cmdHistIdx, setCmdHistIdx] = createSignal(-1);
  const [cmdOutput, setCmdOutput] = createSignal('');
  const [cmdMeta, setCmdMeta] = createSignal<{ exitCode: number; durationMs: number } | null>(null);
  const [cmdRunning, setCmdRunning] = createSignal(false);

  const [toasts, setToasts] = createSignal<ToastItem[]>([]);
  let nextToastId = 1;

  const pushToast = (message: string, tone: 'default' | 'success' | 'error' = 'default') => {
    const id = nextToastId++;
    setToasts((prev) => [...prev.slice(-3), { id, message, tone }]);
    setTimeout(() => {
      setToasts((prev) => prev.filter((t) => t.id !== id));
    }, 2600);
  };

  const dismissToast = (id: number) => {
    setToasts((prev) => prev.filter((t) => t.id !== id));
  };

  const isAuthenticated = createMemo(() => Boolean(session()?.authenticated));

  const probeSession = async (tok = token()) => {
    try {
      const s = await apiFetch<SessionInfo>('/api/v1/session', tok);
      setSession(s);
      return s;
    } catch {
      return null;
    } finally {
      setCheckingSession(false);
    }
  };

  const loadNodes = async (tok = token(), sess = session()) => {
    if (!sess?.authenticated && !tok) return;
    try {
      const res = await apiFetch<{ items: FleetNode[] }>('/api/v1/nodes', tok);
      const list = res.items || [];
      setNodes(list);
      setSelectedId((prev) => (prev && list.some((n) => n.id === prev) ? prev : list[0]?.id || ''));
      if (activeView() === 'node' && !list.some((n) => n.id === selectedId())) {
        setActiveView('home');
      }
    } catch (err) {
      const msg = (err as Error).message;
      if (msg.includes('invalid api token') || msg.includes('missing bearer token')) {
        setStoredToken('');
        setToken('');
        await probeSession('');
      }
    }
  };

  onSettled(() => {
    void probeSession(token());
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 'k') {
        e.preventDefault();
        setShowPalette((v) => !v);
      } else if (e.key === 'Escape') {
        setShowPalette(false);
        setShowConnect(false);
        setDrawerOpen(false);
        setConfirmRemove(false);
        setRenaming(false);
      }
    };
    window.addEventListener('keydown', onKey);
    return () => window.removeEventListener('keydown', onKey);
  });

  createEffect(
    () => [isAuthenticated(), token()] as const,
    ([authed, tok]) => {
      if (!authed) return;
      void loadNodes(tok, session());

      let closed = false;
      let ws: WebSocket | null = null;
      const connectEvents = () => {
        if (closed) return;
        ws = new WebSocket(wsURL('/api/v1/events', tok));
        ws.onopen = () => setWsLive(true);
        ws.onmessage = () => {
          void loadNodes(tok, session());
        };
        ws.onclose = () => {
          setWsLive(false);
          if (!closed) {
            setTimeout(connectEvents, 3000);
          }
        };
      };
      connectEvents();

      return () => {
        closed = true;
        setWsLive(false);
        ws?.close();
      };
    }
  );

  const openModal = (tab: ConnectTab) => {
    setConnectTab(tab);
    setShowConnect(true);
    setDrawerOpen(false);
  };

  const openNode = (id: string, tab: ComputerTab = 'overview') => {
    setSelectedId(id);
    setActiveView('node');
    setComputerTab(tab);
    setCmdOutput('');
    setCmdMeta(null);
    setConfirmRemove(false);
    setRenaming(false);
    setDrawerOpen(false);
  };

  const handlePaletteAction = (act: CommandAction) => {
    if (act.type === 'home') {
      setActiveView('home');
      setDrawerOpen(false);
    } else if (act.type === 'node') {
      openNode(act.nodeId, act.tab || 'overview');
    } else {
      openModal(act.tab);
    }
  };

  const handleLogin = async (e: SubmitEvent) => {
    e.preventDefault();
    setLoginErr('');
    const candidate = loginInput().trim();
    if (!candidate) return;
    try {
      const s = await apiFetch<SessionInfo>('/api/v1/session', candidate);
      if (!s.authenticated) {
        setLoginErr('Invalid API token. Check your fleetd startup logs or Home Assistant add-on Log tab.');
        return;
      }
      setStoredToken(candidate);
      setToken(candidate);
      setSession(s);
    } catch (err) {
      setLoginErr((err as Error).message);
    }
  };

  const computers = createMemo(() => nodes().filter((n) => n.kind === 'computer'));
  const mcus = createMemo(() => nodes().filter((n) => n.kind === 'mcu'));
  const onlineCount = createMemo(() => nodes().filter((n) => n.status === 'online').length);
  const selected = createMemo(() => nodes().find((n) => n.id === selectedId()) || null);

  const selModel = createMemo(() => {
    const n = selected();
    return strVal(n?.telemetry, 'model') || strVal(n?.metadata, 'model');
  });
  const selOsArch = createMemo(() => {
    const n = selected();
    const os = strVal(n?.telemetry, 'os') || strVal(n?.metadata, 'os');
    const arch = strVal(n?.telemetry, 'arch') || strVal(n?.metadata, 'arch');
    return [os, arch].filter(Boolean).join(' / ');
  });
  const selCpu = createMemo(() => numVal(selected()?.telemetry, 'num_cpu'));
  const selLoad = createMemo(() => numVal(selected()?.telemetry, 'load_1m'));
  const selTemp = createMemo(() => numVal(selected()?.telemetry, 'cpu_temp_c'));
  const selMemTotal = createMemo(() => numVal(selected()?.telemetry, 'mem_total_mb'));
  const selMemAvail = createMemo(() => numVal(selected()?.telemetry, 'mem_avail_mb'));
  const selMemPct = createMemo(() => {
    const tot = selMemTotal();
    const av = selMemAvail();
    if (!tot || av === null) return null;
    return Math.max(0, Math.min(100, Math.round(((tot - av) / tot) * 100)));
  });
  const selUptime = createMemo(() => numVal(selected()?.telemetry, 'uptime_sec'));
  const selIP = createMemo(() => strVal(selected()?.telemetry, 'ip'));
  const selIsPi = createMemo(() => selModel().toLowerCase().includes('raspberry pi'));

  const quickPresets = createMemo(() => [
    { label: 'uptime', cmd: 'uptime' },
    { label: 'disk', cmd: 'df -h /' },
    { label: 'memory', cmd: 'free -h' },
    ...(selIsPi() ? [{ label: 'pi temp', cmd: 'vcgencmd measure_temp' }] : []),
  ]);

  const runQuickExec = async (e?: SubmitEvent, overrideCmd?: string) => {
    e?.preventDefault();
    const node = selected();
    const command = (overrideCmd ?? cmdInput()).trim();
    if (!node || !command) return;
    if (overrideCmd) setCmdInput(overrideCmd);
    setCmdRunning(true);
    setCmdHistory((prev) => (prev[0] === command ? prev : [command, ...prev.slice(0, 19)]));
    setCmdHistIdx(-1);
    try {
      const res = await apiFetch<{ stdout: string; stderr: string; exit_code: number; duration_ms: number }>(
        `/api/v1/nodes/${encodeURIComponent(node.id)}/exec`,
        token(),
        { method: 'POST', body: JSON.stringify({ command }) }
      );
      setCmdMeta({ exitCode: res.exit_code, durationMs: res.duration_ms });
      const parts = [res.stdout, res.stderr ? `[stderr]\n${res.stderr}` : ''].filter(Boolean);
      setCmdOutput(parts.join('\n') || '(no output)');
    } catch (err) {
      setCmdMeta(null);
      setCmdOutput(`Error: ${(err as Error).message}`);
    } finally {
      setCmdRunning(false);
    }
  };

  const saveRename = async (e: SubmitEvent) => {
    e.preventDefault();
    const node = selected();
    if (!node || !renameVal().trim()) return;
    await apiFetch(`/api/v1/nodes/${encodeURIComponent(node.id)}`, token(), {
      method: 'PATCH',
      body: JSON.stringify({ name: renameVal().trim() }),
    });
    setRenaming(false);
    pushToast('Device renamed', 'success');
    await loadNodes();
  };

  const deleteSelected = async () => {
    const node = selected();
    if (!node) return;
    await apiFetch(`/api/v1/nodes/${encodeURIComponent(node.id)}`, token(), { method: 'DELETE' });
    setSelectedId('');
    setConfirmRemove(false);
    setActiveView('home');
    pushToast(`Removed ${node.name}`);
    await loadNodes();
  };

  return (
    <Show
      when={!checkingSession()}
      fallback={
        <div class="login-shell">
          <div class="node-sub">Connecting to Fleet...</div>
        </div>
      }
    >
      <Show
        when={isAuthenticated()}
        fallback={
          <div class="login-shell">
            <form class="login-card" onSubmit={(e) => void handleLogin(e)}>
              <div style={{ display: 'flex', 'align-items': 'center', gap: '10px', 'margin-bottom': '10px' }}>
                <IconFleetMark size={22} />
                <strong style={{ 'font-size': '16px' }}>Fleet Control Deck</strong>
              </div>
              <p class="node-sub" style={{ 'white-space': 'normal', 'margin-bottom': '16px' }}>
                Enter your API token to unlock your machines, Raspberry Pis, and microcontrollers.
                {session()?.ha_addon
                  ? ' Inside Home Assistant, find this in the add-on Log tab or open Fleet from the sidebar.'
                  : ' Printed once in fleetd startup logs.'}
              </p>
              <div class="form-row">
                <label>API Token</label>
                <div style={{ display: 'flex', gap: '8px' }}>
                  <input
                    type={showLoginSecret() ? 'text' : 'password'}
                    class="mono"
                    style={{ flex: 1 }}
                    value={loginInput()}
                    onInput={(e) => setLoginInput(e.currentTarget.value)}
                    placeholder="flt_adm_..."
                    required
                    autofocus
                  />
                  <button type="button" onClick={() => setShowLoginSecret((v) => !v)}>
                    {showLoginSecret() ? 'Hide' : 'Show'}
                  </button>
                </div>
              </div>
              <Show when={loginErr()}>
                <div class="notice error" style={{ 'margin-bottom': '12px' }}>{loginErr()}</div>
              </Show>
              <button type="submit" class="primary" style={{ width: '100%' }}>
                Unlock Console
              </button>
            </form>
          </div>
        }
      >
        <div class="layout">
          <div class={['rail-backdrop', { open: drawerOpen() }]} onClick={() => setDrawerOpen(false)} />

          <aside class={['rail', { open: drawerOpen() }]}>
            <div class="rail-head">
              <button
                type="button"
                class="brand-btn"
                onClick={() => {
                  setActiveView('home');
                  setDrawerOpen(false);
                }}
              >
                <IconFleetMark size={20} />
                <span>
                  <span class="brand-title">Fleet</span>
                  <span class="rail-summary tabular">
                    {nodes().length === 0 ? 'No devices yet' : `${onlineCount()} of ${nodes().length} online`}
                  </span>
                </span>
              </button>
              <button type="button" class="primary btn-sm" onClick={() => openModal('agent')}>
                <IconPlus size={14} />
                <span>Add</span>
              </button>
            </div>

            <div class="rail-tools">
              <button type="button" class="rail-jump-btn" onClick={() => setShowPalette(true)}>
                <span style={{ display: 'inline-flex', 'align-items': 'center', gap: '7px' }}>
                  <IconSearch size={14} />
                  <span>Jump to device...</span>
                </span>
                <kbd class="kbd-hint mono">⌘K</kbd>
              </button>
              <button
                type="button"
                class={['node-item', { active: activeView() === 'home' }]}
                style={{ 'min-height': '36px' }}
                onClick={() => {
                  setActiveView('home');
                  setDrawerOpen(false);
                }}
              >
                <span class="node-main">
                  <span class="node-left">
                    <span class="node-icon-wrap">
                      <IconOverview size={15} />
                    </span>
                    <span class="node-name">Overview</span>
                  </span>
                </span>
              </button>
            </div>

            <div class="rail-list">
              <div class="section-label">
                <span>Computers</span>
                <span class="mono">{computers().length}</span>
              </div>
              <For each={computers()}>
                {(n) => {
                  const temp = () => numVal(n.telemetry, 'cpu_temp_c');
                  const ip = () => strVal(n.telemetry, 'ip');
                  const isPi = () => strVal(n.telemetry, 'model').toLowerCase().includes('raspberry pi');
                  return (
                    <button
                      type="button"
                      class={['node-item', { active: activeView() === 'node' && selected()?.id === n.id }]}
                      onClick={() => openNode(n.id, 'overview')}
                    >
                      <div class="node-main">
                        <div class="node-left">
                          <span class="node-icon-wrap">
                            <Show when={isPi()} fallback={<IconComputer size={15} />}>
                              <IconRaspberryPi size={15} />
                            </Show>
                          </span>
                          <div style={{ 'min-width': 0 }}>
                            <div class="node-name" style={{ display: 'flex', 'align-items': 'center', gap: '6px' }}>
                              <span class={['led', { online: n.status === 'online' }]} />
                              <span style={{ overflow: 'hidden', 'text-overflow': 'ellipsis' }}>{n.name}</span>
                            </div>
                            <div class="node-sub mono">{n.connection_mode} · {ip() || n.host || n.id}</div>
                          </div>
                        </div>
                        <Show when={temp() !== null}>
                          <span class="node-metric mono">{temp()!.toFixed(0)}°C</span>
                        </Show>
                      </div>
                    </button>
                  );
                }}
              </For>

              <div class="section-label" style={{ 'margin-top': '6px' }}>
                <span>Microcontrollers</span>
                <span class="mono">{mcus().length}</span>
              </div>
              <For each={mcus()}>
                {(n) => (
                  <button
                    type="button"
                    class={['node-item', { active: activeView() === 'node' && selected()?.id === n.id }]}
                    onClick={() => openNode(n.id, 'overview')}
                  >
                    <div class="node-main">
                      <div class="node-left">
                        <span class="node-icon-wrap">
                          <IconMcu size={15} />
                        </span>
                        <div style={{ 'min-width': 0 }}>
                          <div class="node-name" style={{ display: 'flex', 'align-items': 'center', gap: '6px' }}>
                            <span class={['led', { online: n.status === 'online' }]} />
                            <span style={{ overflow: 'hidden', 'text-overflow': 'ellipsis' }}>{n.name}</span>
                          </div>
                          <div class="node-sub mono">{n.connection_mode} · {n.id}</div>
                        </div>
                      </div>
                    </div>
                  </button>
                )}
              </For>

              <Show when={nodes().length === 0}>
                <div style={{ padding: '12px 10px', color: 'var(--muted)', 'font-size': '12px' }}>
                  No devices yet. Use <strong>+ Add</strong> to connect a computer, Pi, or MCU.
                </div>
              </Show>
            </div>

            <div class="rail-foot">
              <div class="rail-foot-status">
                <span style={{ display: 'inline-flex', 'align-items': 'center', gap: '6px' }}>
                  <span class={['led', { online: wsLive() }]} />
                  <span>{wsLive() ? 'Live updates' : 'Reconnecting'}</span>
                </span>
                <Show when={session()?.via === 'ingress'}>
                  <span class="badge">
                    <IconHomeAssistant size={11} />
                    <span>HA Ingress</span>
                  </span>
                </Show>
              </div>
              <div class="rail-foot-actions">
                <button type="button" style={{ flex: 1 }} onClick={() => openModal('keys')}>
                  <IconKey size={14} />
                  <span>API &amp; MCP</span>
                </button>
                <Show when={session()?.via !== 'ingress'}>
                  <button
                    type="button"
                    onClick={() => {
                      setStoredToken('');
                      setToken('');
                      void probeSession('');
                    }}
                  >
                    <IconLock size={14} />
                    <span>Lock</span>
                  </button>
                </Show>
              </div>
            </div>
          </aside>

          <main class="stage">
            <Show
              when={activeView() === 'node' && selected()}
              fallback={
                <>
                  <header class="stage-header">
                    <div class="stage-title">
                      <button type="button" class="mobile-menu-btn" onClick={() => setDrawerOpen(true)}>
                        <IconMenu size={15} />
                        <span>Menu</span>
                      </button>
                      <h1>{nodes().length === 0 ? 'Welcome to Fleet' : 'Fleet Overview'}</h1>
                      <Show when={nodes().length > 0}>
                        <span class={['badge', { online: onlineCount() > 0 }]}>
                          {onlineCount()} online
                        </span>
                      </Show>
                    </div>
                    <div class="stage-actions">
                      <button type="button" onClick={() => setShowPalette(true)}>
                        <IconSearch size={14} />
                        <span>Jump</span>
                        <kbd class="kbd-hint mono">⌘K</kbd>
                      </button>
                      <button type="button" class="primary" onClick={() => openModal('agent')}>
                        <IconPlus size={14} />
                        <span>Add Device</span>
                      </button>
                    </div>
                  </header>
                  <div class="stage-body">
                    <FleetOverview
                      nodes={nodes()}
                      session={session()}
                      onOpenConnect={openModal}
                      onOpenNode={openNode}
                    />
                  </div>
                </>
              }
            >
              {(node) => (
                <>
                  <header class="stage-header">
                    <div class="stage-title">
                      <button type="button" class="mobile-menu-btn" onClick={() => setDrawerOpen(true)}>
                        <IconMenu size={15} />
                        <span>Menu</span>
                      </button>
                      <button type="button" class="crumb-home-btn" onClick={() => setActiveView('home')}>
                        Fleet
                      </button>
                      <IconChevronRight size={13} />
                      <span class={['led', { online: node().status === 'online' }]} />
                      <Show
                        when={renaming()}
                        fallback={
                          <>
                            <h1>{node().name}</h1>
                            <Show when={node().id !== node().name}>
                              <span class="badge mono">{node().id}</span>
                            </Show>
                            <span class="badge mono">{node().kind} · {node().connection_mode}</span>
                          </>
                        }
                      >
                        <form onSubmit={(e) => void saveRename(e)} style={{ display: 'flex', gap: '6px', 'align-items': 'center' }}>
                          <input
                            value={renameVal()}
                            onInput={(e) => setRenameVal(e.currentTarget.value)}
                            autofocus
                          />
                          <button type="submit" class="primary btn-sm">Save</button>
                          <button type="button" class="btn-sm" onClick={() => setRenaming(false)}>Cancel</button>
                        </form>
                      </Show>
                    </div>

                    <div class="stage-actions">
                      <Show when={node().kind === 'computer'}>
                        <div class="tabs" role="tablist">
                          <button type="button" role="tab" aria-selected={computerTab() === 'overview' ? 'true' : 'false'} class={['tab-btn', { active: computerTab() === 'overview' }]} onClick={() => setComputerTab('overview')}>
                            <IconOverview size={13} />
                            <span>Overview</span>
                          </button>
                          <button type="button" role="tab" aria-selected={computerTab() === 'terminal' ? 'true' : 'false'} class={['tab-btn', { active: computerTab() === 'terminal' }]} onClick={() => setComputerTab('terminal')}>
                            <IconTerminal size={13} />
                            <span>Terminal</span>
                          </button>
                          <button type="button" role="tab" aria-selected={computerTab() === 'desktop' ? 'true' : 'false'} class={['tab-btn', { active: computerTab() === 'desktop' }]} onClick={() => setComputerTab('desktop')}>
                            <IconDesktop size={13} />
                            <span>Desktop</span>
                          </button>
                          <button type="button" role="tab" aria-selected={computerTab() === 'files' ? 'true' : 'false'} class={['tab-btn', { active: computerTab() === 'files' }]} onClick={() => setComputerTab('files')}>
                            <IconFolder size={13} />
                            <span>Files</span>
                          </button>
                        </div>
                      </Show>

                      <Show
                        when={confirmRemove()}
                        fallback={
                          <button type="button" class="ghost" onClick={() => setConfirmRemove(true)}>
                            Remove
                          </button>
                        }
                      >
                        <div style={{ display: 'flex', gap: '6px', 'align-items': 'center' }}>
                          <button type="button" class="danger btn-sm" onClick={() => void deleteSelected()}>
                            Confirm Remove
                          </button>
                          <button type="button" class="btn-sm" onClick={() => setConfirmRemove(false)}>
                            Cancel
                          </button>
                        </div>
                      </Show>
                    </div>
                  </header>

                  <Switch
                    fallback={
                      <div class="stage-body">
                        <div class="kpi-strip">
                          <div class="stat-tile">
                            <div class="stat-top">
                              <span>Status &amp; Uptime</span>
                              <IconClock size={15} />
                            </div>
                            <div class="stat-val mono">{node().status}</div>
                            <div class="stat-sub mono">
                              {selUptime() !== null ? `up ${formatDuration(selUptime()!)}` : node().connection_mode}
                            </div>
                          </div>

                          <div class="stat-tile">
                            <div class="stat-top">
                              <span>CPU &amp; Load</span>
                              <IconCpu size={15} />
                            </div>
                            <div class="stat-val mono">{selCpu() !== null ? `${selCpu()} cores` : '—'}</div>
                            <div class="stat-sub mono">
                              {selLoad() !== null ? `1m load ${selLoad()!.toFixed(2)}` : selOsArch() || '—'}
                            </div>
                          </div>

                          <div class="stat-tile">
                            <div class="stat-top">
                              <span>Memory</span>
                              <IconMemory size={15} />
                            </div>
                            <div class="stat-val mono">
                              {selMemPct() !== null ? `${selMemPct()}% used` : '—'}
                            </div>
                            <div class="stat-sub mono">
                              {selMemTotal() !== null && selMemAvail() !== null
                                ? `${selMemAvail()} MB free / ${selMemTotal()} MB`
                                : 'No memory telemetry'}
                            </div>
                            <Show when={selMemPct() !== null}>
                              <div class="meter-bar">
                                <div class="meter-fill online" style={{ width: `${selMemPct()}%` }} />
                              </div>
                            </Show>
                          </div>

                          <div class="stat-tile">
                            <div class="stat-top">
                              <span>{selTemp() !== null ? 'CPU Temperature' : 'Platform'}</span>
                              <IconTemp size={15} />
                            </div>
                            <div
                              class="stat-val mono"
                              style={{ color: selTemp() !== null && selTemp()! >= 75 ? 'var(--accent)' : 'var(--text)' }}
                            >
                              {selTemp() !== null ? `${selTemp()!.toFixed(1)} °C` : selOsArch() || '—'}
                            </div>
                            <div class="stat-sub">{selModel() || selOsArch() || node().connection_mode}</div>
                          </div>
                        </div>

                        <div class="grid-2">
                          <div class="panel">
                            <div class="panel-head">
                              <h2>Device Controls &amp; Details</h2>
                              <button
                                type="button"
                                class="btn-sm"
                                onClick={() => {
                                  setRenameVal(node().name);
                                  setRenaming(true);
                                }}
                              >
                                <IconEdit size={13} />
                                <span>Rename</span>
                              </button>
                            </div>

                            <div style={{ display: 'flex', gap: '8px', 'flex-wrap': 'wrap', 'margin-bottom': '14px' }}>
                              <button type="button" class="primary" onClick={() => setComputerTab('terminal')}>
                                <IconTerminal size={14} />
                                <span>Open Terminal</span>
                              </button>
                              <button type="button" onClick={() => setComputerTab('desktop')}>
                                <IconDesktop size={14} />
                                <span>Launch Desktop</span>
                              </button>
                              <button type="button" onClick={() => setComputerTab('files')}>
                                <IconFolder size={14} />
                                <span>Browse Files</span>
                              </button>
                            </div>

                            <div class="kv-grid">
                              <Show when={selModel()}>
                                <div class="kv-k">Hardware</div>
                                <div class="kv-v">{selModel()}</div>
                              </Show>
                              <Show when={selOsArch()}>
                                <div class="kv-k">OS / Arch</div>
                                <div class="kv-v mono">{selOsArch()}</div>
                              </Show>
                              <div class="kv-k">Address</div>
                              <div class="kv-v mono">{selIP() || node().host || 'dial-home tunnel'}</div>
                              <div class="kv-k">SSH / VNC Port</div>
                              <div class="kv-v mono">{node().ssh_port || 22} / {node().vnc_port || 5999}</div>
                            </div>

                            <details style={{ 'margin-top': '14px' }}>
                              <summary style={{ cursor: 'pointer', 'font-size': '12px', color: 'var(--muted)' }}>
                                Raw metadata &amp; telemetry
                              </summary>
                              <pre class="pre-out" style={{ 'margin-top': '8px' }}>
                                {JSON.stringify({ metadata: node().metadata || {}, telemetry: node().telemetry || {} }, null, 2)}
                              </pre>
                            </details>
                          </div>

                          <div class="panel">
                            <h2>
                              <IconTerminal size={15} />
                              <span>Quick Command</span>
                            </h2>
                            <div class="chip-row" style={{ 'margin-bottom': '10px' }}>
                              <For each={quickPresets()}>
                                {(p) => (
                                  <button
                                    type="button"
                                    class="chip-btn mono"
                                    disabled={cmdRunning()}
                                    onClick={() => void runQuickExec(undefined, p.cmd)}
                                  >
                                    {p.label}
                                  </button>
                                )}
                              </For>
                            </div>
                            <form onSubmit={(e) => void runQuickExec(e)} style={{ display: 'flex', gap: '8px', 'margin-bottom': '12px' }}>
                              <div class="cmd-input-wrap">
                                <span class="mono" style={{ color: 'var(--accent)', 'font-weight': 600 }}>$</span>
                                <input
                                  class="mono"
                                  value={cmdInput()}
                                  onInput={(e) => setCmdInput(e.currentTarget.value)}
                                  onKeyDown={(e) => {
                                    const hist = cmdHistory();
                                    if (e.key === 'ArrowUp' && hist.length > 0) {
                                      e.preventDefault();
                                      const next = Math.min(cmdHistIdx() + 1, hist.length - 1);
                                      setCmdHistIdx(next);
                                      setCmdInput(hist[next]);
                                    } else if (e.key === 'ArrowDown') {
                                      e.preventDefault();
                                      if (cmdHistIdx() <= 0) {
                                        setCmdHistIdx(-1);
                                      } else {
                                        const next = cmdHistIdx() - 1;
                                        setCmdHistIdx(next);
                                        setCmdInput(hist[next]);
                                      }
                                    }
                                  }}
                                  placeholder="uname -a"
                                />
                              </div>
                              <button type="submit" class="primary" disabled={cmdRunning()}>
                                {cmdRunning() ? 'Running...' : 'Run'}
                              </button>
                            </form>
                            <Show when={cmdOutput()}>
                              <div>
                                <div style={{ display: 'flex', 'justify-content': 'space-between', 'align-items': 'center', 'margin-bottom': '6px' }}>
                                  <Show when={cmdMeta()} fallback={<span />}>
                                    {(m) => (
                                      <span class={['badge mono', { online: m().exitCode === 0, warn: m().exitCode !== 0 }]}>
                                        exit {m().exitCode} · {m().durationMs} ms
                                      </span>
                                    )}
                                  </Show>
                                  <button
                                    type="button"
                                    class="btn-sm"
                                    onClick={async () => {
                                      if (await copyToClipboard(cmdOutput())) {
                                        pushToast('Copied command output', 'success');
                                      }
                                    }}
                                  >
                                    <IconCopy size={12} />
                                    <span>Copy output</span>
                                  </button>
                                </div>
                                <pre class="pre-out">{cmdOutput()}</pre>
                              </div>
                            </Show>
                          </div>
                        </div>
                      </div>
                    }
                  >
                    <Match when={node().kind === 'mcu'}>
                      <div class="stage-body">
                        <MCUView node={node()} token={token()} onToast={pushToast} />
                      </div>
                    </Match>
                    <Match when={computerTab() === 'terminal'}>
                      <div class="stage-body full">
                        <TerminalView nodeId={node().id} token={token()} />
                      </div>
                    </Match>
                    <Match when={computerTab() === 'desktop'}>
                      <div class="stage-body full">
                        <DesktopView nodeId={node().id} token={token()} />
                      </div>
                    </Match>
                    <Match when={computerTab() === 'files'}>
                      <div class="stage-body full">
                        <FilesView nodeId={node().id} token={token()} onToast={pushToast} />
                      </div>
                    </Match>
                  </Switch>
                </>
              )}
            </Show>
          </main>

          <CommandPalette
            open={showPalette()}
            nodes={nodes()}
            onClose={() => setShowPalette(false)}
            onSelect={handlePaletteAction}
          />

          <Show when={showConnect()}>
            <ConnectModal
              token={token()}
              session={session()}
              initialTab={connectTab()}
              onClose={() => setShowConnect(false)}
              onCreated={() => loadNodes()}
              onToast={pushToast}
            />
          </Show>

          <ToastStack items={toasts()} onDismiss={dismissToast} />
        </div>
      </Show>
    </Show>
  );
}
