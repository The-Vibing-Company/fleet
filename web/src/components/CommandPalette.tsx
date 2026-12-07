import { createEffect, createMemo, createSignal, For, Match, Show, Switch } from 'solid-js';
import { FleetNode } from '../api';
import type { ConnectTab } from './ConnectModal';
import {
  IconComputer,
  IconDesktop,
  IconFolder,
  IconKey,
  IconMcu,
  IconOverview,
  IconPlus,
  IconRaspberryPi,
  IconSearch,
  IconTerminal,
} from './Icons';

export type CommandAction =
  | { type: 'home' }
  | { type: 'node'; nodeId: string; tab?: 'overview' | 'terminal' | 'desktop' | 'files' }
  | { type: 'connect'; tab: ConnectTab };

interface PaletteEntry {
  id: string;
  title: string;
  subtitle: string;
  group: string;
  icon: 'overview' | 'computer' | 'pi' | 'mcu' | 'terminal' | 'desktop' | 'files' | 'add' | 'key';
  online?: boolean;
  action: CommandAction;
}

interface Props {
  open: boolean;
  nodes: FleetNode[];
  onClose: () => void;
  onSelect: (action: CommandAction) => void;
}

export function CommandPalette(props: Props) {
  const [query, setQuery] = createSignal('');
  const [cursor, setCursor] = createSignal(0);
  let inputRef: HTMLInputElement | undefined;

  createEffect(
    () => props.open,
    (isOpen) => {
      if (isOpen) {
        setQuery('');
        setCursor(0);
        setTimeout(() => inputRef?.focus(), 10);
      }
    }
  );

  const entries = createMemo<PaletteEntry[]>(() => {
    const list: PaletteEntry[] = [
      {
        id: 'go-home',
        title: 'Fleet Overview',
        subtitle: 'All computers, Raspberry Pis, and microcontrollers',
        group: 'Navigation',
        icon: 'overview',
        action: { type: 'home' },
      },
      {
        id: 'add-agent',
        title: 'Install Computer Daemon',
        subtitle: 'One-command agent for Linux, macOS, or Windows',
        group: 'Onboarding',
        icon: 'add',
        action: { type: 'connect', tab: 'agent' },
      },
      {
        id: 'add-rpi',
        title: 'Flash Raspberry Pi 4 / 5',
        subtitle: 'Zero-touch SD card, USB, or NVMe onboarding script',
        group: 'Onboarding',
        icon: 'pi',
        action: { type: 'connect', tab: 'rpi' },
      },
      {
        id: 'add-ssh',
        title: 'Add Direct SSH Computer',
        subtitle: 'Connect over SSH/SFTP with key or password',
        group: 'Onboarding',
        icon: 'computer',
        action: { type: 'connect', tab: 'ssh' },
      },
      {
        id: 'add-mcu',
        title: 'Connect Microcontroller / Simulator',
        subtitle: 'ESP32-CAM, Pico W, or virtual camera simulator',
        group: 'Onboarding',
        icon: 'mcu',
        action: { type: 'connect', tab: 'mcu' },
      },
      {
        id: 'open-keys',
        title: 'API Keys & MCP Integrations',
        subtitle: 'Generate scoped keys and copy MCP configuration',
        group: 'Onboarding',
        icon: 'key',
        action: { type: 'connect', tab: 'keys' },
      },
    ];

    for (const n of props.nodes) {
      const model = typeof n.telemetry?.model === 'string' ? n.telemetry.model : '';
      const isPi = model.toLowerCase().includes('raspberry pi');
      const ip = typeof n.telemetry?.ip === 'string' ? n.telemetry.ip : n.host || n.id;
      list.push({
        id: `node-${n.id}`,
        title: n.name,
        subtitle: `${n.kind === 'mcu' ? 'Microcontroller' : isPi ? model : 'Computer'} · ${ip}`,
        group: 'Devices',
        icon: n.kind === 'mcu' ? 'mcu' : isPi ? 'pi' : 'computer',
        online: n.status === 'online',
        action: { type: 'node', nodeId: n.id, tab: 'overview' },
      });
      if (n.kind === 'computer') {
        list.push(
          {
            id: `term-${n.id}`,
            title: `${n.name} — Terminal`,
            subtitle: 'Open interactive PTY shell',
            group: 'Quick Actions',
            icon: 'terminal',
            online: n.status === 'online',
            action: { type: 'node', nodeId: n.id, tab: 'terminal' },
          },
          {
            id: `desk-${n.id}`,
            title: `${n.name} — Desktop`,
            subtitle: 'Open noVNC / headless X11 desktop',
            group: 'Quick Actions',
            icon: 'desktop',
            online: n.status === 'online',
            action: { type: 'node', nodeId: n.id, tab: 'desktop' },
          },
          {
            id: `files-${n.id}`,
            title: `${n.name} — Files`,
            subtitle: 'Browse and edit remote files',
            group: 'Quick Actions',
            icon: 'files',
            online: n.status === 'online',
            action: { type: 'node', nodeId: n.id, tab: 'files' },
          }
        );
      }
    }
    return list;
  });

  const filtered = createMemo(() => {
    const q = query().trim().toLowerCase();
    const all = entries();
    if (!q) return all.slice(0, 14);
    return all
      .filter((e) => e.title.toLowerCase().includes(q) || e.subtitle.toLowerCase().includes(q) || e.group.toLowerCase().includes(q))
      .slice(0, 18);
  });

  createEffect(
    () => query(),
    () => {
      setCursor(0);
    }
  );

  const runItem = (entry: PaletteEntry | undefined) => {
    if (!entry) return;
    props.onSelect(entry.action);
    props.onClose();
  };

  return (
    <Show when={props.open}>
      <div class="modal-backdrop palette-backdrop" onClick={(e) => e.target === e.currentTarget && props.onClose()}>
        <div
          class="palette-box"
          role="dialog"
          aria-modal="true"
          aria-label="Quick switcher"
          onKeyDown={(e) => {
            const list = filtered();
            if (e.key === 'ArrowDown') {
              e.preventDefault();
              setCursor((c) => (list.length ? (c + 1) % list.length : 0));
            } else if (e.key === 'ArrowUp') {
              e.preventDefault();
              setCursor((c) => (list.length ? (c - 1 + list.length) % list.length : 0));
            } else if (e.key === 'Enter') {
              e.preventDefault();
              runItem(list[cursor()]);
            } else if (e.key === 'Escape') {
              e.preventDefault();
              props.onClose();
            }
          }}
        >
          <div class="palette-input-row">
            <IconSearch size={16} class="palette-search-icon" />
            <input
              ref={(el) => {
                inputRef = el;
              }}
              class="palette-input"
              placeholder="Jump to a device, terminal, files, or onboarding action..."
              value={query()}
              onInput={(e) => setQuery(e.currentTarget.value)}
            />
            <kbd class="kbd-hint mono">ESC</kbd>
          </div>
          <div class="palette-list">
            <For
              each={filtered()}
              fallback={<div class="palette-empty">No matching devices or actions for “{query()}”.</div>}
            >
              {(item, i) => (
                <button
                  type="button"
                  class={['palette-item', { selected: i() === cursor() }]}
                  onMouseEnter={() => setCursor(i())}
                  onClick={() => runItem(item)}
                >
                  <span class="palette-item-icon">
                    <Switch>
                      <Match when={item.icon === 'overview'}><IconOverview size={16} /></Match>
                      <Match when={item.icon === 'computer'}><IconComputer size={16} /></Match>
                      <Match when={item.icon === 'pi'}><IconRaspberryPi size={16} /></Match>
                      <Match when={item.icon === 'mcu'}><IconMcu size={16} /></Match>
                      <Match when={item.icon === 'terminal'}><IconTerminal size={16} /></Match>
                      <Match when={item.icon === 'desktop'}><IconDesktop size={16} /></Match>
                      <Match when={item.icon === 'files'}><IconFolder size={16} /></Match>
                      <Match when={item.icon === 'add'}><IconPlus size={16} /></Match>
                      <Match when={item.icon === 'key'}><IconKey size={16} /></Match>
                    </Switch>
                  </span>
                  <span class="palette-item-body">
                    <span class="palette-item-title">
                      <Show when={item.online !== undefined}>
                        <span class={['led', { online: Boolean(item.online) }]} />
                      </Show>
                      <span>{item.title}</span>
                    </span>
                    <span class="palette-item-sub">{item.subtitle}</span>
                  </span>
                  <span class="palette-item-group">{item.group}</span>
                </button>
              )}
            </For>
          </div>
        </div>
      </div>
    </Show>
  );
}
