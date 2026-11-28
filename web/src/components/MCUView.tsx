import { useEffect, useState } from 'preact/hooks';
import { apiFetch, authedURL, FleetNode, MCUActionSchema, Recording } from '../api';

interface Props {
  node: FleetNode;
  token: string;
}

export function MCUView({ node, token }: Props) {
  const streams = node.capabilities?.streams || [];
  const actions = node.capabilities?.actions || [];
  const primaryStream = streams[0]?.name || 'camera';

  const [streamOn, setStreamOn] = useState(true);
  const [recording, setRecording] = useState<Recording | null>(null);
  const [recordings, setRecordings] = useState<Recording[]>([]);
  const [playbackId, setPlaybackId] = useState('');
  const [actionParams, setActionParams] = useState<Record<string, Record<string, unknown>>>({});
  const [lastOutput, setLastOutput] = useState('');
  const [busyAction, setBusyAction] = useState('');

  const loadRecordings = async () => {
    try {
      const res = await apiFetch<{ items: Recording[] }>(
        `/api/v1/recordings?node_id=${encodeURIComponent(node.id)}`,
        token
      );
      setRecordings(res.items || []);
      const active = (res.items || []).find((r) => r.status === 'recording');
      setRecording(active || null);
    } catch {
      // ignore
    }
  };

  useEffect(() => {
    loadRecordings();
    setPlaybackId('');
    const init: Record<string, Record<string, unknown>> = {};
    for (const act of actions) {
      init[act.name] = {};
      if (act.params) {
        for (const [k, spec] of Object.entries(act.params)) {
          if (spec.default !== undefined) init[act.name][k] = spec.default;
          else if (spec.type === 'bool') init[act.name][k] = false;
          else if (spec.type === 'int' || spec.type === 'float') init[act.name][k] = spec.min ?? 0;
          else init[act.name][k] = '';
        }
      }
    }
    setActionParams(init);
  }, [node.id]);

  const invokeAction = async (act: MCUActionSchema, overrideParams?: Record<string, unknown>) => {
    setBusyAction(act.name);
    try {
      const params = overrideParams ?? actionParams[act.name] ?? {};
      const res = await apiFetch(`/api/v1/nodes/${encodeURIComponent(node.id)}/invoke`, token, {
        method: 'POST',
        body: JSON.stringify({ action: act.name, params }),
      });
      setLastOutput(JSON.stringify(res, null, 2));
    } catch (err) {
      setLastOutput(`Error: ${(err as Error).message}`);
    } finally {
      setBusyAction('');
    }
  };

  const toggleRecording = async () => {
    try {
      if (recording) {
        const stopped = await apiFetch<Recording>(
          `/api/v1/nodes/${encodeURIComponent(node.id)}/streams/${encodeURIComponent(primaryStream)}/record/stop`,
          token,
          { method: 'POST' }
        );
        setRecording(null);
        setLastOutput(`Recording saved: ${stopped.id} (${stopped.frame_count} frames)`);
      } else {
        const started = await apiFetch<Recording>(
          `/api/v1/nodes/${encodeURIComponent(node.id)}/streams/${encodeURIComponent(primaryStream)}/record/start`,
          token,
          { method: 'POST' }
        );
        setRecording(started);
      }
      await loadRecordings();
    } catch (err) {
      setLastOutput(`Recording error: ${(err as Error).message}`);
    }
  };

  const setParam = (actName: string, key: string, val: unknown) => {
    setActionParams((prev) => ({
      ...prev,
      [actName]: { ...(prev[actName] || {}), [key]: val },
    }));
  };

  const liveURL = authedURL(`/api/v1/nodes/${encodeURIComponent(node.id)}/streams/${encodeURIComponent(primaryStream)}/live`, token);
  const snapURL = authedURL(`/api/v1/nodes/${encodeURIComponent(node.id)}/streams/${encodeURIComponent(primaryStream)}/snapshot.jpg`, token);

  return (
    <div style={{ display: 'flex', flexDirection: 'column', gap: '16px' }}>
      {streams.length > 0 && (
        <div class="stream-box">
          <div class="stream-toolbar">
            <div style={{ display: 'flex', alignItems: 'center', gap: '8px' }}>
              <span class={`led ${recording ? 'recording' : streamOn ? 'online' : ''}`} />
              <strong class="mono">{primaryStream}</strong>
              <span class="badge mono">{recording ? 'RECORDING' : streamOn ? 'LIVE MJPEG' : 'PAUSED'}</span>
            </div>
            <div style={{ display: 'flex', gap: '8px', flexWrap: 'wrap' }}>
              <button onClick={() => setStreamOn((v) => !v)}>
                {streamOn ? 'Pause Feed' : 'Resume Feed'}
              </button>
              <a href={snapURL} target="_blank" rel="noreferrer" style={{ textDecoration: 'none' }}>
                <button type="button">Snapshot JPG</button>
              </a>
              <button class={recording ? 'danger' : 'primary'} onClick={toggleRecording}>
                {recording ? 'Stop Recording' : 'Record Stream'}
              </button>
            </div>
          </div>
          {streamOn ? (
            <img class="stream-img" src={liveURL} alt={`${node.name} live feed`} />
          ) : (
            <div style={{ padding: '48px', textAlign: 'center', color: 'var(--muted)' }}>
              Feed paused in browser.
            </div>
          )}
        </div>
      )}

      <div class="grid-2">
        <div class="panel">
          <h2>Controls ({actions.length})</h2>
          {actions.length === 0 && <div class="node-sub">This microcontroller has not declared any actions.</div>}
          {actions.map((act) => (
            <div class="action-card" key={act.name}>
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', gap: '8px' }}>
                <div>
                  <div class="mono" style={{ fontWeight: 600 }}>{act.name}</div>
                  {act.description && <div class="node-sub">{act.description}</div>}
                </div>
                <button
                  class="primary"
                  disabled={busyAction === act.name}
                  onClick={() => invokeAction(act)}
                >
                  {busyAction === act.name ? 'Running...' : 'Run'}
                </button>
              </div>
              {act.params && Object.keys(act.params).length > 0 && (
                <div style={{ marginTop: '10px', display: 'flex', flexDirection: 'column', gap: '8px' }}>
                  {Object.entries(act.params).map(([k, spec]) => {
                    const val = actionParams[act.name]?.[k];
                    if (spec.type === 'bool') {
                      return (
                        <label key={k} style={{ display: 'flex', alignItems: 'center', gap: '8px', fontSize: '13px' }}>
                          <input
                            type="checkbox"
                            checked={Boolean(val)}
                            onChange={(e) => {
                              const next = (e.target as HTMLInputElement).checked;
                              setParam(act.name, k, next);
                            }}
                          />
                          <span class="mono">{k}</span>
                        </label>
                      );
                    }
                    if (spec.type === 'int' || spec.type === 'float') {
                      return (
                        <div key={k} style={{ display: 'flex', alignItems: 'center', gap: '8px' }}>
                          <span class="mono" style={{ minWidth: '80px', fontSize: '12px' }}>{k}</span>
                          {spec.min !== undefined && spec.max !== undefined && (
                            <input
                              type="range"
                              min={spec.min}
                              max={spec.max}
                              value={Number(val ?? spec.default ?? 0)}
                              onInput={(e) => setParam(act.name, k, Number((e.target as HTMLInputElement).value))}
                              style={{ flex: 1 }}
                            />
                          )}
                          <input
                            type="number"
                            class="mono"
                            style={{ width: '80px' }}
                            value={Number(val ?? spec.default ?? 0)}
                            onInput={(e) => setParam(act.name, k, Number((e.target as HTMLInputElement).value))}
                          />
                        </div>
                      );
                    }
                    return (
                      <div key={k} style={{ display: 'flex', alignItems: 'center', gap: '8px' }}>
                        <span class="mono" style={{ minWidth: '80px', fontSize: '12px' }}>{k}</span>
                        <input
                          class="mono"
                          style={{ flex: 1 }}
                          value={String(val ?? '')}
                          onInput={(e) => setParam(act.name, k, (e.target as HTMLInputElement).value)}
                        />
                      </div>
                    );
                  })}
                </div>
              )}
            </div>
          ))}
        </div>

        <div style={{ display: 'flex', flexDirection: 'column', gap: '16px' }}>
          <div class="panel">
            <h2>Live Telemetry</h2>
            <div class="kv-grid">
              {Object.entries(node.telemetry || {}).map(([k, v]) => (
                <>
                  <div class="kv-k mono">{k}</div>
                  <div class="mono">{JSON.stringify(v)}</div>
                </>
              ))}
              {Object.keys(node.telemetry || {}).length === 0 && (
                <div class="node-sub">Waiting for telemetry...</div>
              )}
            </div>
            {lastOutput && (
              <div style={{ marginTop: '12px' }}>
                <div class="node-sub" style={{ marginBottom: '4px' }}>Last Action Output</div>
                <div class="pre-out">{lastOutput}</div>
              </div>
            )}
          </div>

          <div class="panel">
            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '10px' }}>
              <h2 style={{ margin: 0 }}>Recordings ({recordings.length})</h2>
              <button onClick={loadRecordings}>Refresh</button>
            </div>
            {playbackId && (
              <div style={{ marginBottom: '12px' }}>
                <img
                  class="stream-img"
                  style={{ maxHeight: '220px' }}
                  src={authedURL(`/api/v1/recordings/${encodeURIComponent(playbackId)}/stream`, token)}
                  alt="Recording playback"
                />
              </div>
            )}
            {recordings.map((r) => (
              <div
                key={r.id}
                style={{
                  display: 'flex',
                  justifyContent: 'space-between',
                  alignItems: 'center',
                  padding: '8px 0',
                  borderBottom: '1px solid var(--border)',
                  gap: '8px',
                }}
              >
                <div>
                  <div class="mono" style={{ fontSize: '12px' }}>{r.id} ({r.format})</div>
                  <div class="node-sub mono">{r.frame_count} frames · {(r.size_bytes / 1024).toFixed(1)} KB · {r.status}</div>
                </div>
                <div style={{ display: 'flex', gap: '6px' }}>
                  <button onClick={() => setPlaybackId(r.id)}>Play</button>
                  <a
                    href={authedURL(`/api/v1/recordings/${encodeURIComponent(r.id)}/download`, token)}
                    style={{ textDecoration: 'none' }}
                  >
                    <button type="button">Download</button>
                  </a>
                </div>
              </div>
            ))}
            {recordings.length === 0 && <div class="node-sub">No recordings saved yet.</div>}
          </div>
        </div>
      </div>
    </div>
  );
}
