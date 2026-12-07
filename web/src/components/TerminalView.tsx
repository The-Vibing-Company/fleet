import { createEffect, createSignal } from 'solid-js';
import { Terminal } from '@xterm/xterm';
import { FitAddon } from '@xterm/addon-fit';
import '@xterm/xterm/css/xterm.css';
import { wsURL } from '../api';
import { IconRefresh, IconTerminal } from './Icons';

interface Props {
  nodeId: string;
  token: string;
}

export function TerminalView(props: Props) {
  let hostEl: HTMLDivElement | undefined;
  let termRef: Terminal | null = null;
  let fitRef: FitAddon | null = null;

  const [status, setStatus] = createSignal<'connecting' | 'connected' | 'closed' | 'error'>('connecting');
  const [reconnectSeq, setReconnectSeq] = createSignal(1);
  const [fontSize, setFontSize] = createSignal(13);

  createEffect(
    () => [props.nodeId, props.token, reconnectSeq()] as const,
    ([nodeId, token]) => {
      const el = hostEl;
      if (!el) return;
      setStatus('connecting');
      el.innerHTML = '';

      const term = new Terminal({
        cursorBlink: true,
        fontFamily: "'JetBrains Mono', ui-monospace, monospace",
        fontSize: fontSize(),
        theme: {
          background: '#0b0d11',
          foreground: '#eaecef',
          cursor: '#f0a938',
        },
      });
      termRef = term;
      const fit = new FitAddon();
      fitRef = fit;
      term.loadAddon(fit);
      term.open(el);
      fit.fit();

      const ws = new WebSocket(wsURL(`/api/v1/nodes/${encodeURIComponent(nodeId)}/terminal`, token));
      ws.binaryType = 'arraybuffer';

      const sendResize = () => {
        try {
          fit.fit();
          if (ws.readyState === WebSocket.OPEN) {
            ws.send(JSON.stringify({ type: 'resize', cols: term.cols, rows: term.rows }));
          }
        } catch {
          // ignore resize before layout settles
        }
      };

      ws.onopen = () => {
        setStatus('connected');
        sendResize();
        term.focus();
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

      const ro = new ResizeObserver(() => sendResize());
      ro.observe(el);
      window.addEventListener('resize', sendResize);

      return () => {
        ro.disconnect();
        window.removeEventListener('resize', sendResize);
        dataDisp.dispose();
        ws.close();
        term.dispose();
        termRef = null;
        fitRef = null;
      };
    }
  );

  createEffect(
    () => fontSize(),
    (sz) => {
      if (termRef) {
        termRef.options.fontSize = sz;
        try {
          fitRef?.fit();
        } catch {
          // ignore
        }
      }
    }
  );

  return (
    <div style={{ display: 'flex', 'flex-direction': 'column', flex: 1, 'min-height': 0 }}>
      <div class="desktop-toolbar">
        <div class="toolbar-group">
          <span class={['led', { online: status() === 'connected', recording: status() === 'error' }]} />
          <span class="badge mono">
            <IconTerminal size={12} />
            <span>PTY: {status()}</span>
          </span>
          <span class="node-sub">Interactive SSH / Agent shell</span>
        </div>
        <div class="toolbar-group">
          <button
            type="button"
            class="btn-sm"
            aria-label="Decrease terminal font size"
            onClick={() => setFontSize((s) => Math.max(11, s - 1))}
          >
            A-
          </button>
          <span class="mono" style={{ 'font-size': '11px', color: 'var(--muted)' }}>{fontSize()}px</span>
          <button
            type="button"
            class="btn-sm"
            aria-label="Increase terminal font size"
            onClick={() => setFontSize((s) => Math.min(20, s + 1))}
          >
            A+
          </button>
          <button type="button" class="btn-sm" onClick={() => termRef?.clear()}>Clear</button>
          <button type="button" class="btn-sm" onClick={() => setReconnectSeq((s) => s + 1)}>
            <IconRefresh size={13} />
            <span>Reconnect</span>
          </button>
        </div>
      </div>
      <div ref={(el) => (hostEl = el)} class="terminal-wrap" />
    </div>
  );
}
