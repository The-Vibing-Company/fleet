import { createEffect, createSignal, Show } from 'solid-js';
import RFB from '@novnc/novnc';
import { apiFetch, authedURL, wsURL } from '../api';
import { IconCamera, IconDesktop, IconExpand, IconRefresh } from './Icons';

interface Props {
  nodeId: string;
  token: string;
}

export function DesktopView(props: Props) {
  let wrapEl: HTMLDivElement | undefined;
  let screenEl: HTMLDivElement | undefined;
  let rfbRef: RFB | null = null;

  const [status, setStatus] = createSignal<'idle' | 'connecting' | 'connected' | 'disconnected'>('idle');
  const [error, setError] = createSignal('');
  const [resolution, setResolution] = createSignal('1280x800');
  const [connectSeq, setConnectSeq] = createSignal(1);
  const [ensuring, setEnsuring] = createSignal(false);

  createEffect(
    () => [props.nodeId, props.token, connectSeq()] as const,
    ([nodeId, token]) => {
      const el = screenEl;
      if (!el) return;
      setError('');
      setStatus('connecting');
      el.innerHTML = '';

      const rfb = new RFB(el, wsURL(`/api/v1/nodes/${encodeURIComponent(nodeId)}/desktop/ws`, token));
      rfb.scaleViewport = true;
      rfb.resizeSession = false;
      rfbRef = rfb;

      rfb.addEventListener('connect', () => {
        setError('');
        setStatus('connected');
      });
      rfb.addEventListener('disconnect', (ev) => {
        setStatus('disconnected');
        const detail = (ev as CustomEvent<{ clean?: boolean }>).detail;
        if (detail && detail.clean === false) {
          setError('No VNC display is listening on this machine yet.');
        }
      });

      return () => {
        try {
          rfb.disconnect();
        } catch {
          // ignore cleanup error
        }
        rfbRef = null;
      };
    }
  );

  const ensureHeadless = async () => {
    setEnsuring(true);
    setError('');
    try {
      const [w, h] = resolution().split('x').map(Number);
      await apiFetch(`/api/v1/nodes/${encodeURIComponent(props.nodeId)}/desktop/ensure`, props.token, {
        method: 'POST',
        body: JSON.stringify({ width: w || 1280, height: h || 800 }),
      });
      setConnectSeq((s) => s + 1);
    } catch (err) {
      setError((err as Error).message);
    } finally {
      setEnsuring(false);
    }
  };

  const toggleFullscreen = () => {
    const el = wrapEl;
    if (!el) return;
    if (document.fullscreenElement) {
      void document.exitFullscreen();
    } else {
      void el.requestFullscreen();
    }
  };

  return (
    <div
      ref={(el) => (wrapEl = el)}
      style={{ display: 'flex', 'flex-direction': 'column', flex: 1, 'min-height': 0, background: '#07080a' }}
    >
      <div class="desktop-toolbar">
        <div class="toolbar-group">
          <span class={['led', { online: status() === 'connected' }]} />
          <span class="badge mono">
            <IconDesktop size={12} />
            <span>Desktop: {status()}</span>
          </span>
          <select
            value={resolution()}
            onChange={(e) => setResolution(e.currentTarget.value)}
            aria-label="Desktop resolution"
          >
            <option value="1280x800">1280x800</option>
            <option value="1920x1080">1920x1080</option>
            <option value="1024x768">1024x768</option>
          </select>
          <button type="button" class="primary" onClick={() => void ensureHeadless()} disabled={ensuring()}>
            {ensuring() ? 'Starting Display...' : 'Start Headless Display'}
          </button>
          <button type="button" onClick={() => setConnectSeq((s) => s + 1)}>
            <IconRefresh size={13} />
            <span>Reconnect</span>
          </button>
        </div>
        <div class="toolbar-group">
          <button type="button" onClick={() => rfbRef?.sendCtrlAltDel()} disabled={status() !== 'connected'}>
            Ctrl+Alt+Del
          </button>
          <a
            href={authedURL(`/api/v1/nodes/${encodeURIComponent(props.nodeId)}/desktop/screenshot`, props.token)}
            target="_blank"
            rel="noreferrer"
            style={{ 'text-decoration': 'none' }}
          >
            <button type="button">
              <IconCamera size={13} />
              <span>Snapshot PNG</span>
            </button>
          </a>
          <button type="button" onClick={toggleFullscreen}>
            <IconExpand size={13} />
            <span>Fullscreen</span>
          </button>
        </div>
      </div>

      <div class="desktop-canvas-wrap">
        <div ref={(el) => (screenEl = el)} class="desktop-canvas" />
        <Show when={status() === 'disconnected'}>
          <div class="desktop-overlay">
            <div class="panel" style={{ 'max-width': '430px', 'text-align': 'center' }}>
              <h2 style={{ 'justify-content': 'center' }}>Remote Desktop Not Connected</h2>
              <p class="node-sub" style={{ 'white-space': 'normal', 'margin-bottom': '14px' }}>
                {error() || 'Start a virtual X11/VNC desktop on this Linux host or reconnect to an existing VNC session.'}
              </p>
              <div style={{ display: 'flex', gap: '8px', 'justify-content': 'center' }}>
                <button type="button" class="primary" onClick={() => void ensureHeadless()} disabled={ensuring()}>
                  {ensuring() ? 'Starting...' : 'Start Headless Display'}
                </button>
                <button type="button" onClick={() => setConnectSeq((s) => s + 1)}>Retry</button>
              </div>
            </div>
          </div>
        </Show>
      </div>
    </div>
  );
}
