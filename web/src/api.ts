export interface FleetNode {
  id: string;
  name: string;
  kind: 'computer' | 'mcu';
  connection_mode: string;
  host?: string;
  ssh_port?: number;
  ssh_user?: string;
  ssh_auth_type?: string;
  vnc_host?: string;
  vnc_port?: number;
  tags: string[];
  capabilities: {
    actions?: MCUActionSchema[];
    streams?: { name: string; format: string }[];
    telemetry?: string[];
    headless?: boolean;
  };
  telemetry: Record<string, unknown>;
  metadata: Record<string, unknown>;
  status: 'online' | 'offline';
  last_seen_at?: string;
  created_at: string;
}

export interface MCUActionSchema {
  name: string;
  description?: string;
  params?: Record<
    string,
    {
      type: 'bool' | 'int' | 'float' | 'string' | 'enum';
      required?: boolean;
      default?: unknown;
      min?: number;
      max?: number;
      options?: string[];
    }
  >;
}

export interface Recording {
  id: string;
  node_id: string;
  stream_name: string;
  format: string;
  frame_count: number;
  size_bytes: number;
  status: string;
  started_at: string;
  ended_at?: string;
}

export interface APIKeyRecord {
  id: string;
  name: string;
  prefix: string;
  scope: string;
  node_id?: string;
  created_at: string;
  last_used_at?: string;
}

export interface FileEntry {
  name: string;
  path: string;
  is_dir: boolean;
  size: number;
  mode: string;
}

export interface SessionInfo {
  authenticated: boolean;
  via: 'ingress' | 'token' | 'none';
  scope: string;
  ha_addon: boolean;
  public_url: string;
  suggested_urls: string[];
  agent_downloads: string[];
}

const TOKEN_STORAGE_KEY = 'fleet_api_token';

export function getStoredToken(): string {
  return localStorage.getItem(TOKEN_STORAGE_KEY) || '';
}

export function setStoredToken(token: string): void {
  if (token) {
    localStorage.setItem(TOKEN_STORAGE_KEY, token);
  } else {
    localStorage.removeItem(TOKEN_STORAGE_KEY);
  }
}

export function getBasePath(): string {
  const meta = document.querySelector('meta[name="fleet-base"]')?.getAttribute('content');
  if (meta) {
    return meta.endsWith('/') ? meta : `${meta}/`;
  }
  const dir = new URL('.', window.location.href).pathname;
  return dir.endsWith('/') ? dir : `${dir}/`;
}

export function resolveURL(path: string): string {
  if (/^https?:\/\//i.test(path)) return path;
  const base = getBasePath();
  const rel = path.startsWith('/') ? path.slice(1) : path;
  return `${base}${rel}`;
}

export function wsURL(path: string, token: string): string {
  const proto = location.protocol === 'https:' ? 'wss:' : 'ws:';
  const resolved = resolveURL(path);
  if (!token) return `${proto}//${location.host}${resolved}`;
  const sep = resolved.includes('?') ? '&' : '?';
  return `${proto}//${location.host}${resolved}${sep}token=${encodeURIComponent(token)}`;
}

export function authedURL(path: string, token: string): string {
  const resolved = resolveURL(path);
  if (!token) return resolved;
  const sep = resolved.includes('?') ? '&' : '?';
  return `${resolved}${sep}token=${encodeURIComponent(token)}`;
}

export async function apiFetch<T = unknown>(path: string, token: string, init?: RequestInit): Promise<T> {
  const headers = new Headers(init?.headers || {});
  if (token) {
    headers.set('Authorization', `Bearer ${token}`);
  }
  if (init?.body && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json');
  }
  const resp = await fetch(resolveURL(path), { ...init, headers });
  if (resp.status === 204) {
    return null as T;
  }
  const text = await resp.text();
  let data: unknown = null;
  try {
    data = text ? JSON.parse(text) : null;
  } catch {
    data = text;
  }
  if (!resp.ok) {
    const errMsg =
      typeof data === 'object' && data !== null && 'error' in data
        ? String((data as { error: unknown }).error)
        : `HTTP ${resp.status}`;
    throw new Error(errMsg);
  }
  return data as T;
}

export function formatBytes(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes < 0) return '0 B';
  if (bytes < 1024) return `${bytes} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  if (bytes < 1024 * 1024 * 1024) return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
  return `${(bytes / (1024 * 1024 * 1024)).toFixed(2)} GB`;
}

export function formatDuration(seconds: number): string {
  if (!Number.isFinite(seconds) || seconds < 0) return '—';
  const s = Math.floor(seconds);
  const d = Math.floor(s / 86400);
  const h = Math.floor((s % 86400) / 3600);
  const m = Math.floor((s % 3600) / 60);
  if (d > 0) return `${d}d ${h}h`;
  if (h > 0) return `${h}h ${m}m`;
  if (m > 0) return `${m}m ${s % 60}s`;
  return `${s}s`;
}

export async function copyToClipboard(text: string): Promise<boolean> {
  try {
    if (navigator.clipboard && window.isSecureContext) {
      await navigator.clipboard.writeText(text);
      return true;
    }
  } catch {
    // fallback below
  }
  try {
    const ta = document.createElement('textarea');
    ta.value = text;
    ta.style.position = 'fixed';
    ta.style.opacity = '0';
    document.body.appendChild(ta);
    ta.select();
    const ok = document.execCommand('copy');
    document.body.removeChild(ta);
    return ok;
  } catch {
    return false;
  }
}
