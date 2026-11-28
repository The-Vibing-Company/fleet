import { useEffect, useRef, useState } from 'preact/hooks';
import RFB from '@novnc/novnc';
import { apiFetch, authedURL, wsURL } from '../api';

interface Props {
  nodeId: string;
  token: string;
}

export function DesktopView({ nodeId, token }: Props) {
  const screenRef = useRef<HTMLDivElement>(null);
  const rfbRef = useRef<RFB | null>(null);
  const [status, setStatus] = useState<'idle' | 'connecting' | 'connected' | 'disconnected'>('idle');
  const [error, setError] = useState('');
  const [resolution, setResolution] = useState('1280x800');
  const [connectSeq, setConnectSeq] = useState(1);
  const [ensuring, setEnsuring] = useState(false);

  useEffect(() => {
    const el = screenRef.current;
    if (!el) return;
    setError('');
    setStatus('connecting');
    el.innerHTML = '';

    const rfb = new RFB(el, wsURL(`/api/v1/nodes/${encodeURIComponent(nodeId)}/desktop/ws`, token));
    rfb.scaleViewport = true;
    rfb.resizeSession = false;
    rfbRef.current = rfb;

    rfb.addEventListener('connect', () => setStatus('connected'));
    rfb.addEventListener('disconnect', (ev) => {
      setStatus('disconnected');
      const detail = (ev as CustomEvent<{ clean?: boolean }>).detail;
      if (detail && detail.clean === false) {
        setError('VNC disconnected unexpectedly. Click "Start Headless Display" if no display is running.');
      }
    });

    return () => {
      try {
        rfb.disconnect();
      } catch {
        // ignore cleanup error
      }
      rfbRef.current = null;
    };
  }, [nodeId, token, connectSeq]);

  const ensureHeadless = async () => {
    setEnsuring(true);
    setError('');
    try {
      const [w, h] = resolution.split('x').map(Number);
      await apiFetch(`/api/v1/nodes/${encodeURIComponent(nodeId)}/desktop/ensure`, token, {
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

  return (
    <div style={{ display: 'flex', flexDirection: 'column', flex: 1, minHeight: 0 }}>
      <div class="desktop-toolbar">
        <span class="badge mono">Desktop: {status}</span>
        <select value={resolution} onChange={(e) => setResolution((e.target as HTMLSelectElement).value)}>
          <option value="1280x800">1280x800</option>
          <option value="1920x1080">1920x1080</option>
          <option value="1024x768">1024x768</option>
        </select>
        <button class="primary" onClick={ensureHeadless} disabled={ensuring}>
          {ensuring ? 'Starting Display...' : 'Start Headless Display'}
        </button>
        <button onClick={() => setConnectSeq((s) => s + 1)}>Reconnect</button>
        <button onClick={() => rfbRef.current?.sendCtrlAltDel()} disabled={status !== 'connected'}>
          Ctrl+Alt+Del
        </button>
        <a
          href={authedURL(`/api/v1/nodes/${encodeURIComponent(nodeId)}/desktop/screenshot`, token)}
          target="_blank"
          rel="noreferrer"
          style={{ textDecoration: 'none' }}
        >
          <button type="button">Open Snapshot PNG</button>
        </a>
        {error && <span style={{ color: '#ff8e8e', fontSize: '12px' }}>{error}</span>}
      </div>
      <div ref={screenRef} class="desktop-canvas" />
    </div>
  );
}
