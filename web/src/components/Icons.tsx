import type { JSX } from '@solidjs/web';

export interface IconProps {
  size?: number;
  class?: string;
}

function Svg(props: IconProps & { children: JSX.Element }) {
  return (
    <svg
      width={props.size ?? 16}
      height={props.size ?? 16}
      viewBox="0 0 24 24"
      fill="none"
      stroke="currentColor"
      stroke-width={1.75}
      stroke-linecap="round"
      stroke-linejoin="round"
      class={['fleet-icon', props.class]}
      aria-hidden="true"
    >
      {props.children}
    </svg>
  );
}

export function IconFleetMark(props: IconProps) {
  return (
    <svg
      width={props.size ?? 18}
      height={props.size ?? 18}
      viewBox="0 0 24 24"
      fill="none"
      aria-hidden="true"
      class={['fleet-icon', props.class]}
    >
      <rect x="2.5" y="2.5" width="19" height="19" rx="5" fill="#f0a938" fill-opacity="0.18" stroke="#f0a938" stroke-width="1.75" />
      <rect x="7" y="7" width="4" height="4" rx="1" fill="#f0a938" />
      <rect x="13" y="7" width="4" height="4" rx="1" fill="#f0a938" fill-opacity="0.55" />
      <rect x="7" y="13" width="10" height="4" rx="1" fill="#f0a938" fill-opacity="0.75" />
    </svg>
  );
}

export function IconOverview(props: IconProps) {
  return (
    <Svg size={props.size} class={props.class}>
      <rect x="3" y="3" width="8" height="8" rx="2" fill="currentColor" fill-opacity="0.18" />
      <rect x="13" y="3" width="8" height="5" rx="1.5" />
      <rect x="13" y="11" width="8" height="10" rx="2" fill="currentColor" fill-opacity="0.18" />
      <rect x="3" y="14" width="8" height="7" rx="1.5" />
    </Svg>
  );
}

export function IconComputer(props: IconProps) {
  return (
    <Svg size={props.size} class={props.class}>
      <rect x="3" y="4" width="18" height="12" rx="2" fill="currentColor" fill-opacity="0.18" />
      <path d="M8 20h8M12 16v4" />
    </Svg>
  );
}

export function IconRaspberryPi(props: IconProps) {
  return (
    <Svg size={props.size} class={props.class}>
      <rect x="4" y="6" width="16" height="12" rx="2" fill="currentColor" fill-opacity="0.18" />
      <path d="M8 6V3.5M12 6V3.5M16 6V3.5M8 20.5V18M12 20.5V18M16 20.5V18" />
      <rect x="8.5" y="9.5" width="7" height="5" rx="1" />
    </Svg>
  );
}

export function IconMcu(props: IconProps) {
  return (
    <Svg size={props.size} class={props.class}>
      <rect x="7" y="7" width="10" height="10" rx="2" fill="currentColor" fill-opacity="0.18" />
      <path d="M9 3v4M15 3v4M9 17v4M15 17v4M3 9h4M3 15h4M17 9h4M17 15h4" />
      <circle cx="12" cy="12" r="1.5" fill="currentColor" stroke="none" />
    </Svg>
  );
}

export function IconTerminal(props: IconProps) {
  return (
    <Svg size={props.size} class={props.class}>
      <rect x="3" y="4" width="18" height="16" rx="2.5" fill="currentColor" fill-opacity="0.16" />
      <path d="m7.5 9.5 3 2.5-3 2.5M12.5 14.5h4" />
    </Svg>
  );
}

export function IconDesktop(props: IconProps) {
  return (
    <Svg size={props.size} class={props.class}>
      <rect x="3" y="4" width="18" height="13" rx="2.5" fill="currentColor" fill-opacity="0.16" />
      <path d="M7 8.5h6v4H7z" />
      <path d="M9 20h6M12 17v3" />
    </Svg>
  );
}

export function IconFolder(props: IconProps) {
  return (
    <Svg size={props.size} class={props.class}>
      <path d="M3 7a2 2 0 0 1 2-2h4.2l1.8 2H19a2 2 0 0 1 2 2v8a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V7Z" fill="currentColor" fill-opacity="0.18" />
    </Svg>
  );
}

export function IconFile(props: IconProps) {
  return (
    <Svg size={props.size} class={props.class}>
      <path d="M6 3.5h7.5L18 8v12.5H6z" fill="currentColor" fill-opacity="0.14" />
      <path d="M13.5 3.5V8H18" />
    </Svg>
  );
}

export function IconPlus(props: IconProps) {
  return (
    <Svg size={props.size} class={props.class}>
      <path d="M12 5v14M5 12h14" />
    </Svg>
  );
}

export function IconSearch(props: IconProps) {
  return (
    <Svg size={props.size} class={props.class}>
      <circle cx="11" cy="11" r="6.5" fill="currentColor" fill-opacity="0.14" />
      <path d="m16 16 4.5 4.5" />
    </Svg>
  );
}

export function IconKey(props: IconProps) {
  return (
    <Svg size={props.size} class={props.class}>
      <circle cx="8" cy="14" r="4" fill="currentColor" fill-opacity="0.18" />
      <path d="M11.2 11.2 19.5 3M16.5 6l2.5 2.5M14 8.5l2 2" />
    </Svg>
  );
}

export function IconLock(props: IconProps) {
  return (
    <Svg size={props.size} class={props.class}>
      <rect x="5" y="10.5" width="14" height="10" rx="2.5" fill="currentColor" fill-opacity="0.18" />
      <path d="M8.5 10.5V7.5a3.5 3.5 0 0 1 7 0v3" />
    </Svg>
  );
}

export function IconCopy(props: IconProps) {
  return (
    <Svg size={props.size ?? 15} class={props.class}>
      <rect x="9" y="9" width="11" height="11" rx="2" fill="currentColor" fill-opacity="0.18" />
      <path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1" />
    </Svg>
  );
}

export function IconCheck(props: IconProps) {
  return (
    <Svg size={props.size ?? 15} class={props.class}>
      <path d="m5 12.5 4.5 4.5L19 7" />
    </Svg>
  );
}

export function IconRefresh(props: IconProps) {
  return (
    <Svg size={props.size ?? 15} class={props.class}>
      <path d="M20 12a8 8 0 1 1-2.3-5.65L20 8.5" />
      <path d="M20 4v4.5h-4.5" />
    </Svg>
  );
}

export function IconTrash(props: IconProps) {
  return (
    <Svg size={props.size ?? 15} class={props.class}>
      <path d="M4 7h16M9.5 4h5M7 7l1 13h8l1-13" fill="currentColor" fill-opacity="0.12" />
    </Svg>
  );
}

export function IconEdit(props: IconProps) {
  return (
    <Svg size={props.size ?? 15} class={props.class}>
      <path d="M12.5 5.5 18.5 11.5M4 20l4.5-1 10-10a2.1 2.1 0 0 0-3-3l-10 10L4 20Z" fill="currentColor" fill-opacity="0.14" />
    </Svg>
  );
}

export function IconMenu(props: IconProps) {
  return (
    <Svg size={props.size} class={props.class}>
      <path d="M4 7h16M4 12h16M4 17h12" />
    </Svg>
  );
}

export function IconClose(props: IconProps) {
  return (
    <Svg size={props.size} class={props.class}>
      <path d="m6 6 12 12M18 6 6 18" />
    </Svg>
  );
}

export function IconCamera(props: IconProps) {
  return (
    <Svg size={props.size} class={props.class}>
      <rect x="3" y="6" width="13" height="12" rx="2" fill="currentColor" fill-opacity="0.18" />
      <path d="m16 10 5-3v10l-5-3" />
    </Svg>
  );
}

export function IconRecord(props: IconProps) {
  return (
    <Svg size={props.size ?? 15} class={props.class}>
      <circle cx="12" cy="12" r="7" fill="currentColor" fill-opacity="0.22" />
      <circle cx="12" cy="12" r="3" fill="currentColor" stroke="none" />
    </Svg>
  );
}

export function IconStop(props: IconProps) {
  return (
    <Svg size={props.size ?? 15} class={props.class}>
      <rect x="6" y="6" width="12" height="12" rx="2" fill="currentColor" fill-opacity="0.28" />
    </Svg>
  );
}

export function IconDownload(props: IconProps) {
  return (
    <Svg size={props.size ?? 15} class={props.class}>
      <path d="M12 4v11m0 0-4-4m4 4 4-4M4 19h16" />
    </Svg>
  );
}

export function IconPlay(props: IconProps) {
  return (
    <Svg size={props.size ?? 15} class={props.class}>
      <path d="M7 5.5v13l11-6.5-11-6.5Z" fill="currentColor" fill-opacity="0.22" />
    </Svg>
  );
}

export function IconExpand(props: IconProps) {
  return (
    <Svg size={props.size ?? 15} class={props.class}>
      <path d="M4 9V4h5M20 9V4h-5M4 15v5h5M20 15v5h-5" />
    </Svg>
  );
}

export function IconChevronRight(props: IconProps) {
  return (
    <Svg size={props.size ?? 14} class={props.class}>
      <path d="m9 6 6 6-6 6" />
    </Svg>
  );
}

export function IconArrowUp(props: IconProps) {
  return (
    <Svg size={props.size ?? 15} class={props.class}>
      <path d="M12 19V5m0 0-5 5m5-5 5 5" />
    </Svg>
  );
}

export function IconCpu(props: IconProps) {
  return (
    <Svg size={props.size} class={props.class}>
      <rect x="6" y="6" width="12" height="12" rx="2" fill="currentColor" fill-opacity="0.18" />
      <path d="M9 2v4M15 2v4M9 18v4M15 18v4M2 9h4M2 15h4M18 9h4M18 15h4" />
    </Svg>
  );
}

export function IconMemory(props: IconProps) {
  return (
    <Svg size={props.size} class={props.class}>
      <rect x="3" y="7" width="18" height="10" rx="2" fill="currentColor" fill-opacity="0.18" />
      <path d="M7 11v2M10.5 11v2M14 11v2M17.5 11v2" />
    </Svg>
  );
}

export function IconTemp(props: IconProps) {
  return (
    <Svg size={props.size} class={props.class}>
      <path d="M14 14.76V5a2 2 0 1 0-4 0v9.76a4 4 0 1 0 4 0Z" fill="currentColor" fill-opacity="0.18" />
      <circle cx="12" cy="17.5" r="1.2" fill="currentColor" stroke="none" />
    </Svg>
  );
}

export function IconClock(props: IconProps) {
  return (
    <Svg size={props.size} class={props.class}>
      <circle cx="12" cy="12" r="8.5" fill="currentColor" fill-opacity="0.16" />
      <path d="M12 7.5V12l3 2" />
    </Svg>
  );
}

export function IconHomeAssistant(props: IconProps) {
  return (
    <Svg size={props.size ?? 15} class={props.class}>
      <path d="M4 11.5 12 4l8 7.5V20H4v-8.5Z" fill="currentColor" fill-opacity="0.18" />
      <path d="M12 20v-7M12 13l-3-2.5M12 15l3-2.5" />
    </Svg>
  );
}

export interface ToggleProps {
  checked: boolean;
  onChange: (next: boolean) => void;
  label?: string;
  sub?: string;
  disabled?: boolean;
}

export function ToggleSwitch(props: ToggleProps) {
  return (
    <button
      type="button"
      role="switch"
      aria-checked={props.checked ? 'true' : 'false'}
      disabled={props.disabled}
      class={['toggle-row', { on: props.checked }]}
      onClick={() => props.onChange(!props.checked)}
    >
      <span class="toggle-track" aria-hidden="true">
        <span class="toggle-thumb" />
      </span>
      {(props.label || props.sub) && (
        <span class="toggle-copy">
          {props.label && <span class="toggle-label">{props.label}</span>}
          {props.sub && <span class="toggle-sub">{props.sub}</span>}
        </span>
      )}
    </button>
  );
}
