import { createEffect, createMemo, createSignal, For, Match, Show, Switch } from 'solid-js';
import { apiFetch, authedURL, FleetNode, formatBytes, MCUActionSchema, Recording } from '../api';
import {
  IconCamera,
  IconCheck,
  IconDownload,
  IconPlay,
  IconRecord,
  IconRefresh,
  IconStop,
  IconTrash,
  ToggleSwitch,
} from './Icons';

interface Props {
  node: FleetNode;
  token: string;
  onToast?: (msg: string, tone?: 'default' | 'success' | 'error') => void;
}

function formatTelemetryValue(key: string, val: unknown): string {
  if (val === null || val === undefined) return '—';
  if (typeof val === 'string') return val;
  if (typeof val === 'number') {
    if (key.endsWith('_c') || key.includes('temp')) return `${val} °C`;
    if (key === 'rssi') return `${val} dBm`;
    if (key === 'fps') return `${val} fps`;
    return String(val);
  }
  if (typeof val === 'boolean') return val ? 'true' : 'false';
  return JSON.stringify(val);
}

export function MCUView(props: Props) {
  const streams = createMemo(() => props.node.capabilities?.streams || []);
  const actions = createMemo(() => props.node.capabilities?.actions || []);
  const primaryStream = createMemo(() => streams()[0]?.name || 'camera');
  const telemetryEntries = createMemo(() => Object.entries(props.node.telemetry || {}));

  const [streamOn, setStreamOn] = createSignal(true);
  const [recording, setRecording] = createSignal<Recording | null>(null);
  const [recordings, setRecordings] = createSignal<Recording[]>([]);
  const [playbackId, setPlaybackId] = createSignal('');
  const [confirmDeleteId, setConfirmDeleteId] = createSignal('');
  const [actionParams, setActionParams] = createSignal<Record<string, Record<string, unknown>>>({});
  const [lastOutput, setLastOutput] = createSignal('');
  const [lastActionStatus, setLastActionStatus] = createSignal<{ name: string; ok: boolean } | null>(null);
  const [busyAction, setBusyAction] = createSignal('');

  const loadRecordings = async (nodeId = props.node.id) => {
    try {
      const res = await apiFetch<{ items: Recording[] }>(
        `/api/v1/recordings?node_id=${encodeURIComponent(nodeId)}`,
        props.token
      );
      setRecordings(res.items || []);
      const active = (res.items || []).find((r) => r.status === 'recording');
      setRecording(active || null);
    } catch {
      // ignore
    }
  };

  createEffect(
    () => props.node.id,
    (nodeId) => {
      void loadRecordings(nodeId);
      setPlaybackId('');
      setConfirmDeleteId('');
      setLastActionStatus(null);
      const init: Record<string, Record<string, unknown>> = {};
      for (const act of props.node.capabilities?.actions || []) {
        init[act.name] = {};
        if (act.params) {
          for (const [k, spec] of Object.entries(act.params)) {
            if (spec.default !== undefined) init[act.name][k] = spec.default;
            else if (spec.type === 'bool') init[act.name][k] = false;
            else if (spec.type === 'int' || spec.type === 'float') init[act.name][k] = spec.min ?? 0;
            else if (spec.type === 'enum' && spec.options?.length) init[act.name][k] = spec.options[0];
            else init[act.name][k] = '';
          }
        }
      }
      setActionParams(init);
    }
  );

  const invokeAction = async (act: MCUActionSchema, overrideParams?: Record<string, unknown>) => {
    setBusyAction(act.name);
    setLastActionStatus(null);
    try {
      const params = overrideParams ?? actionParams()[act.name] ?? {};
      const res = await apiFetch(`/api/v1/nodes/${encodeURIComponent(props.node.id)}/invoke`, props.token, {
        method: 'POST',
        body: JSON.stringify({ action: act.name, params }),
      });
      setLastActionStatus({ name: act.name, ok: true });
      setLastOutput(JSON.stringify(res, null, 2));
      props.onToast?.(`Ran ${act.name}`, 'success');
    } catch (err) {
      setLastActionStatus({ name: act.name, ok: false });
      setLastOutput(`Error: ${(err as Error).message}`);
    } finally {
      setBusyAction('');
    }
  };

  const toggleRecording = async () => {
    try {
      if (recording()) {
        const stopped = await apiFetch<Recording>(
          `/api/v1/nodes/${encodeURIComponent(props.node.id)}/streams/${encodeURIComponent(primaryStream())}/record/stop`,
          props.token,
          { method: 'POST' }
        );
        setRecording(null);
        setLastOutput(`Recording saved: ${stopped.id} (${stopped.frame_count} frames)`);
        props.onToast?.(`Saved recording (${stopped.frame_count} frames)`, 'success');
      } else {
        const started = await apiFetch<Recording>(
          `/api/v1/nodes/${encodeURIComponent(props.node.id)}/streams/${encodeURIComponent(primaryStream())}/record/start`,
          props.token,
          { method: 'POST' }
        );
        setRecording(started);
        props.onToast?.('Recording started');
      }
      await loadRecordings();
    } catch (err) {
      setLastOutput(`Recording error: ${(err as Error).message}`);
    }
  };

  const deleteRecording = async (id: string) => {
    try {
      await apiFetch(`/api/v1/recordings/${encodeURIComponent(id)}`, props.token, { method: 'DELETE' });
      if (playbackId() === id) setPlaybackId('');
      setConfirmDeleteId('');
      props.onToast?.('Recording deleted');
      await loadRecordings();
    } catch (err) {
      setLastOutput(`Delete error: ${(err as Error).message}`);
    }
  };

  const setParam = (actName: string, key: string, val: unknown) => {
    setActionParams((prev) => ({
      ...prev,
      [actName]: { ...(prev[actName] || {}), [key]: val },
    }));
  };

  const liveURL = createMemo(() =>
    authedURL(
      `/api/v1/nodes/${encodeURIComponent(props.node.id)}/streams/${encodeURIComponent(primaryStream())}/live`,
      props.token
    )
  );
  const snapURL = createMemo(() =>
    authedURL(
      `/api/v1/nodes/${encodeURIComponent(props.node.id)}/streams/${encodeURIComponent(primaryStream())}/snapshot.jpg`,
      props.token
    )
  );

  return (
    <div style={{ display: 'flex', 'flex-direction': 'column', gap: '16px' }}>
      <Show when={streams().length > 0}>
        <div class="stream-box">
          <div class="stream-toolbar">
            <div style={{ display: 'flex', 'align-items': 'center', gap: '8px' }}>
              <span class={['led', { recording: Boolean(recording()), online: !recording() && streamOn() }]} />
              <strong class="mono">{primaryStream()}</strong>
              <span class={['badge mono', { danger: Boolean(recording()), online: !recording() && streamOn() }]}>
                {recording() ? 'RECORDING' : streamOn() ? 'LIVE MJPEG' : 'PAUSED'}
              </span>
            </div>
            <div style={{ display: 'flex', gap: '8px', 'flex-wrap': 'wrap' }}>
              <button type="button" onClick={() => setStreamOn((v) => !v)}>
                <Show when={streamOn()} fallback={<IconPlay size={14} />}>
                  <IconStop size={14} />
                </Show>
                <span>{streamOn() ? 'Pause Feed' : 'Resume Feed'}</span>
              </button>
              <a href={snapURL()} target="_blank" rel="noreferrer" style={{ 'text-decoration': 'none' }}>
                <button type="button">
                  <IconCamera size={14} />
                  <span>Snapshot JPG</span>
                </button>
              </a>
              <button
                type="button"
                class={recording() ? 'danger' : 'primary'}
                onClick={() => void toggleRecording()}
              >
                <Show when={recording()} fallback={<IconRecord size={14} />}>
                  <IconStop size={14} />
                </Show>
                <span>{recording() ? 'Stop Recording' : 'Record Stream'}</span>
              </button>
            </div>
          </div>
          <Show
            when={streamOn()}
            fallback={
              <div style={{ padding: '48px', 'text-align': 'center', color: 'var(--muted)' }}>
                Feed paused in browser.
              </div>
            }
          >
            <img class="stream-img" src={liveURL()} alt={`${props.node.name} live feed`} />
          </Show>
        </div>
      </Show>

      <div class="grid-2">
        <div class="panel">
          <h2>Controls ({actions().length})</h2>
          <Show when={actions().length === 0}>
            <div class="node-sub">This microcontroller has not declared any actions.</div>
          </Show>
          <div class="action-list">
            <For each={actions()}>
              {(act) => {
                const paramEntries = () => (act.params ? Object.entries(act.params) : []);
                return (
                  <div class="action-row">
                    <div style={{ display: 'flex', 'justify-content': 'space-between', 'align-items': 'center', gap: '8px' }}>
                      <div style={{ 'min-width': 0 }}>
                        <div class="mono" style={{ 'font-weight': 600 }}>{act.name}</div>
                        <Show when={act.description}>
                          <div class="node-sub" style={{ 'white-space': 'normal' }}>{act.description}</div>
                        </Show>
                      </div>
                      <div style={{ display: 'flex', 'align-items': 'center', gap: '8px' }}>
                        <Show when={lastActionStatus()?.name === act.name}>
                          <span class={['badge', { online: Boolean(lastActionStatus()?.ok), warn: !lastActionStatus()?.ok }]}>
                            <Show when={lastActionStatus()?.ok}>
                              <IconCheck size={12} />
                            </Show>
                            <span>{lastActionStatus()?.ok ? 'OK' : 'Error'}</span>
                          </span>
                        </Show>
                        <button
                          type="button"
                          class="btn-sm"
                          disabled={busyAction() === act.name}
                          onClick={() => void invokeAction(act)}
                        >
                          {busyAction() === act.name ? 'Running...' : 'Run'}
                        </button>
                      </div>
                    </div>

                    <Show when={paramEntries().length > 0}>
                      <div style={{ 'margin-top': '10px', display: 'flex', 'flex-direction': 'column', gap: '8px' }}>
                        <For each={paramEntries()}>
                          {([k, spec]) => {
                            const val = () => actionParams()[act.name]?.[k];
                            return (
                              <Switch
                                fallback={
                                  <div style={{ display: 'flex', 'align-items': 'center', gap: '8px' }}>
                                    <span class="mono" style={{ 'min-width': '80px', 'font-size': '12px', color: 'var(--muted)' }}>{k}</span>
                                    <input
                                      class="mono"
                                      style={{ flex: 1 }}
                                      value={String(val() ?? '')}
                                      onInput={(e) => setParam(act.name, k, e.currentTarget.value)}
                                    />
                                  </div>
                                }
                              >
                                <Match when={spec.type === 'bool'}>
                                  <ToggleSwitch
                                    checked={Boolean(val())}
                                    onChange={(next) => setParam(act.name, k, next)}
                                    label={k}
                                  />
                                </Match>
                                <Match when={spec.type === 'enum' && Boolean(spec.options?.length)}>
                                  <div style={{ display: 'flex', 'align-items': 'center', gap: '8px' }}>
                                    <span class="mono" style={{ 'min-width': '80px', 'font-size': '12px', color: 'var(--muted)' }}>{k}</span>
                                    <select
                                      class="mono"
                                      style={{ flex: 1 }}
                                      value={String(val() ?? spec.options?.[0] ?? '')}
                                      onChange={(e) => setParam(act.name, k, e.currentTarget.value)}
                                    >
                                      <For each={spec.options || []}>
                                        {(opt) => <option value={opt}>{opt}</option>}
                                      </For>
                                    </select>
                                  </div>
                                </Match>
                                <Match when={spec.type === 'int' || spec.type === 'float'}>
                                  <div style={{ display: 'flex', 'align-items': 'center', gap: '8px' }}>
                                    <span class="mono" style={{ 'min-width': '80px', 'font-size': '12px', color: 'var(--muted)' }}>{k}</span>
                                    <Show when={spec.min !== undefined && spec.max !== undefined}>
                                      <input
                                        type="range"
                                        min={spec.min}
                                        max={spec.max}
                                        step={spec.type === 'float' ? '0.1' : '1'}
                                        value={Number(val() ?? spec.default ?? 0)}
                                        onInput={(e) => setParam(act.name, k, Number(e.currentTarget.value))}
                                        style={{ flex: 1 }}
                                      />
                                    </Show>
                                    <input
                                      type="number"
                                      class="mono"
                                      style={{ width: '80px' }}
                                      value={Number(val() ?? spec.default ?? 0)}
                                      onInput={(e) => setParam(act.name, k, Number(e.currentTarget.value))}
                                    />
                                  </div>
                                </Match>
                              </Switch>
                            );
                          }}
                        </For>
                      </div>
                    </Show>
                  </div>
                );
              }}
            </For>
          </div>
        </div>

        <div style={{ display: 'flex', 'flex-direction': 'column', gap: '16px' }}>
          <div class="panel">
            <h2>Live Telemetry</h2>
            <div class="kv-grid">
              <For
                each={telemetryEntries()}
                fallback={
                  <div class="node-sub" style={{ 'grid-column': '1 / -1' }}>Waiting for telemetry...</div>
                }
              >
                {([k, v]) => (
                  <>
                    <div class="kv-k mono">{k}</div>
                    <div class="kv-v mono">{formatTelemetryValue(k, v)}</div>
                  </>
                )}
              </For>
            </div>
            <Show when={lastOutput()}>
              <div style={{ 'margin-top': '12px' }}>
                <div class="node-sub" style={{ 'margin-bottom': '4px' }}>Last Action Output</div>
                <pre class="pre-out">{lastOutput()}</pre>
              </div>
            </Show>
          </div>

          <div class="panel">
            <div class="panel-head">
              <h2>Recordings ({recordings().length})</h2>
              <button type="button" class="btn-sm" onClick={() => void loadRecordings()}>
                <IconRefresh size={13} />
                <span>Refresh</span>
              </button>
            </div>
            <Show when={playbackId()}>
              <div style={{ 'margin-bottom': '12px' }}>
                <img
                  class="stream-img"
                  style={{ 'max-height': '220px' }}
                  src={authedURL(`/api/v1/recordings/${encodeURIComponent(playbackId())}/stream`, props.token)}
                  alt="Recording playback"
                />
              </div>
            </Show>
            <div class="action-list">
              <For
                each={recordings()}
                fallback={
                  <div class="node-sub" style={{ 'white-space': 'normal' }}>
                    No recordings saved yet. Click Record Stream above to capture frames.
                  </div>
                }
              >
                {(r) => (
                  <div
                    class="action-row"
                    style={{ display: 'flex', 'justify-content': 'space-between', 'align-items': 'center', gap: '8px' }}
                  >
                    <div style={{ 'min-width': 0 }}>
                      <div class="mono" style={{ 'font-size': '12px', overflow: 'hidden', 'text-overflow': 'ellipsis' }}>
                        {r.id} ({r.format})
                      </div>
                      <div class="node-sub mono">
                        {r.frame_count} frames · {formatBytes(r.size_bytes)} · {r.status}
                      </div>
                    </div>
                    <div style={{ display: 'flex', gap: '6px', 'flex-shrink': 0 }}>
                      <button
                        type="button"
                        class="btn-sm"
                        onClick={() => setPlaybackId(playbackId() === r.id ? '' : r.id)}
                      >
                        <IconPlay size={13} />
                        <span>{playbackId() === r.id ? 'Hide' : 'Play'}</span>
                      </button>
                      <a
                        href={authedURL(`/api/v1/recordings/${encodeURIComponent(r.id)}/download`, props.token)}
                        style={{ 'text-decoration': 'none' }}
                      >
                        <button type="button" class="btn-sm" aria-label={`Download ${r.id}`}>
                          <IconDownload size={13} />
                        </button>
                      </a>
                      <Show
                        when={confirmDeleteId() === r.id}
                        fallback={
                          <button type="button" class="danger btn-sm" aria-label={`Delete ${r.id}`} onClick={() => setConfirmDeleteId(r.id)}>
                            <IconTrash size={13} />
                          </button>
                        }
                      >
                        <button type="button" class="danger btn-sm" onClick={() => void deleteRecording(r.id)}>Delete</button>
                        <button type="button" class="btn-sm" onClick={() => setConfirmDeleteId('')}>Cancel</button>
                      </Show>
                    </div>
                  </div>
                )}
              </For>
            </div>
          </div>
        </div>
      </div>
    </div>
  );
}
