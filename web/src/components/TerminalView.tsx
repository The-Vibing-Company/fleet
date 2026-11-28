import { useEffect, useRef, useState } from 'preact/hooks';
import { Terminal } from '@xterm/xterm';
import { FitAddon } from '@xterm/addon-fit';
import '@xterm/xterm/css/xterm.css';
import { wsURL } from '../api';

interface Props {
  nodeId: string;
  token: string;
}

export function TerminalView({ nodeId, token }: Props) {
  const hostRef = useRef<HTMLDivElement>(null);
  const [status, setStatus] = useState('connecting');

  useEffect(() => {
    const el = hostRef.current;
    if (!el) return;

    const term = new Terminal({
      cursorBlink: true,
      fontFamily: "'JetBrains Mono', ui-monospace, monospace",
      fontSize: 13,
      theme: {
        background: '#0c0e11',
        foreground: '#eaecef',
        cursor: '#e8a838',
      },
    });
    const fit = new FitAddon();
    term.loadAddon(fit);
    term.open(el);
    fit.fit();

    const ws = new WebSocket(wsURL(`/api/v1/nodes/${encodeURIComponent(nodeId)}/terminal`, token));
    ws.binaryType = 'arraybuffer';

    const sendResize = () => {
      fit.fit();
      if (ws.readyState === WebSocket.OPEN) {
        ws.send(JSON.stringify({ type: 'resize', cols: term.cols, rows: term.rows }));
      }
    };

    ws.onopen = () => {
      setStatus('connected');
      sendResize();
    };
    ws.onmessage = (ev) => {
      if (typeof ev.data === 'string') {
        term.write(ev.data);
      } else {
        term.write(new Uint8Array(ev.data as ArrayBuffer));
      }
    };
    ws.onerror = () => setStatus('error');
    ws.onclose = () => {
      setStatus('closed');
      term.write('\r\n\x1b[33m[session closed]\x1b[0m\r\n');
    };

    const dataDisp = term.onData((data) => {
      if (ws.readyState === WebSocket.OPEN) {
        ws.send(new TextEncoder().encode(data));
      }
    });

    const onWinResize = () => sendResize();
    window.addEventListener('resize', onWinResize);

    return () => {
      window.removeEventListener('resize', onWinResize);
      dataDisp.dispose();
      ws.close();
      term.dispose();
    };
  }, [nodeId, token]);

  return (
    <div style={{ display: 'flex', flexDirection: 'column', flex: 1, minHeight: 0 }}>
      <div class="desktop-toolbar">
        <span class="badge mono">PTY: {status}</span>
        <span class="node-sub">Interactive SSH / Agent shell</span>
      </div>
      <div ref={hostRef} class="terminal-wrap" />
    </div>
  );
}
