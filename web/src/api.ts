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

export function wsURL(path: string, token: string): string {
  const proto = location.protocol === 'https:' ? 'wss:' : 'ws:';
  const sep = path.includes('?') ? '&' : '?';
  return `${proto}//${location.host}${path}${sep}token=${encodeURIComponent(token)}`;
}

export function authedURL(path: string, token: string): string {
  const sep = path.includes('?') ? '&' : '?';
  return `${path}${sep}token=${encodeURIComponent(token)}`;
}

export async function apiFetch<T = unknown>(path: string, token: string, init?: RequestInit): Promise<T> {
  const headers = new Headers(init?.headers || {});
  headers.set('Authorization', `Bearer ${token}`);
  if (init?.body && !headers.has('Content-Type')) {
    headers.set('Content-Type', 'application/json');
  }
  const resp = await fetch(path, { ...init, headers });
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
