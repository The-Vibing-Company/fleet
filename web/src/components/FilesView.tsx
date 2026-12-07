import { createEffect, createMemo, createSignal, For, Show } from 'solid-js';
import { apiFetch, FileEntry, formatBytes } from '../api';
import { IconArrowUp, IconCheck, IconFile, IconFolder } from './Icons';

interface Props {
  nodeId: string;
  token: string;
  onToast?: (msg: string, tone?: 'default' | 'success' | 'error') => void;
}

export function FilesView(props: Props) {
  const [dirPath, setDirPath] = createSignal('.');
  const [pathInput, setPathInput] = createSignal('.');
  const [entries, setEntries] = createSignal<FileEntry[]>([]);
  const [nameFilter, setNameFilter] = createSignal('');
  const [showHidden, setShowHidden] = createSignal(false);
  const [selectedFile, setSelectedFile] = createSignal('');
  const [content, setContent] = createSignal('');
  const [savedContent, setSavedContent] = createSignal('');
  const [status, setStatus] = createSignal('');
  const [error, setError] = createSignal('');

  const dirty = createMemo(() => Boolean(selectedFile()) && content() !== savedContent());
  const lineCount = createMemo(() => (selectedFile() ? content().split('\n').length : 0));

  let loadSeq = 0;
  const loadDir = async (target: string, nodeId = props.nodeId) => {
    const seq = ++loadSeq;
    setError('');
    try {
      const res = await apiFetch<{ path: string; entries: FileEntry[] }>(
        `/api/v1/nodes/${encodeURIComponent(nodeId)}/files?path=${encodeURIComponent(target)}`,
        props.token
      );
      if (seq !== loadSeq) return;
      const nextPath = res.path || target;
      setDirPath(nextPath);
      setPathInput(nextPath);
      setEntries(res.entries || []);
    } catch (err) {
      if (seq !== loadSeq) return;
      setError((err as Error).message);
    }
  };

  createEffect(
    () => props.nodeId,
    (nodeId) => {
      void loadDir('.', nodeId);
      setSelectedFile('');
      setContent('');
      setSavedContent('');
      setStatus('');
      setNameFilter('');
    }
  );

  const openFile = async (p: string) => {
    setError('');
    setStatus('Loading...');
    try {
      const res = await apiFetch<{ path: string; content: string }>(
        `/api/v1/nodes/${encodeURIComponent(props.nodeId)}/files?action=read&path=${encodeURIComponent(p)}`,
        props.token
      );
      setSelectedFile(res.path);
      setContent(res.content);
      setSavedContent(res.content);
      setStatus('');
    } catch (err) {
      setStatus('');
      setError((err as Error).message);
    }
  };

  const saveFile = async () => {
    if (!selectedFile()) return;
    setError('');
    setStatus('Saving...');
    try {
      await apiFetch(`/api/v1/nodes/${encodeURIComponent(props.nodeId)}/files`, props.token, {
        method: 'PUT',
        body: JSON.stringify({ path: selectedFile(), content: content() }),
      });
      setSavedContent(content());
      setStatus('Saved');
      props.onToast?.(`Saved ${selectedFile().split('/').pop() || 'file'}`, 'success');
      setTimeout(() => setStatus((s) => (s === 'Saved' ? '' : s)), 1800);
    } catch (err) {
      setStatus('');
      setError((err as Error).message);
    }
  };

  const goUp = () => {
    const cur = dirPath();
    if (cur === '/' || cur === '.') {
      void loadDir('/');
      return;
    }
    const parts = cur.replace(/\/+$/, '').split('/');
    parts.pop();
    void loadDir(parts.join('/') || '/');
  };

  const visibleEntries = createMemo(() => {
    const q = nameFilter().trim().toLowerCase();
    return entries().filter((e) => {
      if (!showHidden() && e.name.startsWith('.')) return false;
      if (q && !e.name.toLowerCase().includes(q)) return false;
      return true;
    });
  });

  const crumbs = createMemo(() => {
    const p = dirPath();
    return p.startsWith('/') ? p.split('/').filter(Boolean) : [];
  });

  return (
    <div class="files-split">
      <div class="files-pane-left">
        <form
          class="files-toolbar"
          onSubmit={(e) => {
            e.preventDefault();
            void loadDir(pathInput());
          }}
        >
          <button type="button" class="btn-sm" onClick={goUp} aria-label="Parent directory">
            <IconArrowUp size={13} />
            <span>Up</span>
          </button>
          <input
            class="mono"
            style={{ flex: 1, 'min-width': '110px' }}
            value={pathInput()}
            onInput={(e) => setPathInput(e.currentTarget.value)}
            aria-label="Remote directory path"
          />
          <button type="submit" class="btn-sm">Go</button>
        </form>

        <div class="files-toolbar" style={{ padding: '7px 14px' }}>
          <input
            style={{ flex: 1, 'min-width': '100px', 'min-height': '28px', padding: '4px 8px', 'font-size': '12px' }}
            placeholder="Filter folder..."
            value={nameFilter()}
            onInput={(e) => setNameFilter(e.currentTarget.value)}
            aria-label="Filter files in current folder"
          />
          <button
            type="button"
            class={['btn-sm', { 'btn-copied': showHidden() }]}
            onClick={() => setShowHidden((v) => !v)}
          >
            {showHidden() ? 'Hidden: On' : 'Hidden: Off'}
          </button>
        </div>

        <Show when={crumbs().length > 0}>
          <div class="files-breadcrumbs mono">
            <button type="button" class="crumb-btn mono" onClick={() => void loadDir('/')}>/</button>
            <For each={crumbs()}>
              {(seg, i) => {
                const target = () => '/' + crumbs().slice(0, i() + 1).join('/');
                return (
                  <span style={{ display: 'inline-flex', 'align-items': 'center', gap: '3px' }}>
                    <span>/</span>
                    <button type="button" class="crumb-btn mono" onClick={() => void loadDir(target())}>{seg}</button>
                  </span>
                );
              }}
            </For>
          </div>
        </Show>

        <Show when={error()}>
          <div class="notice error" style={{ margin: '10px' }}>{error()}</div>
        </Show>

        <div class="files-list">
          <For
            each={visibleEntries()}
            fallback={
              <div style={{ padding: '16px 14px', color: 'var(--muted)', 'font-size': '12px' }}>
                {entries().length > 0
                  ? 'No matching visible entries — try clearing filter or toggling Hidden.'
                  : 'Directory is empty.'}
              </div>
            }
          >
            {(entry) => (
              <button
                type="button"
                class={['file-row', { active: selectedFile() === entry.path }]}
                onClick={() => (entry.is_dir ? void loadDir(entry.path) : void openFile(entry.path))}
              >
                <span
                  class="mono"
                  style={{
                    color: entry.is_dir ? 'var(--accent)' : 'var(--text)',
                    display: 'inline-flex',
                    'align-items': 'center',
                    gap: '8px',
                    'min-width': 0,
                  }}
                >
                  <Show when={entry.is_dir} fallback={<IconFile size={14} />}>
                    <IconFolder size={14} />
                  </Show>
                  <span style={{ overflow: 'hidden', 'text-overflow': 'ellipsis', 'white-space': 'nowrap' }}>
                    {entry.is_dir ? `${entry.name}/` : entry.name}
                  </span>
                </span>
                <span class="node-sub mono" style={{ 'flex-shrink': 0 }}>
                  {entry.is_dir ? 'dir' : formatBytes(entry.size)}
                </span>
              </button>
            )}
          </For>
        </div>
      </div>

      <div class="files-pane-right">
        <div class="files-toolbar" style={{ 'justify-content': 'space-between' }}>
          <div style={{ display: 'flex', 'align-items': 'center', gap: '8px', 'min-width': 0 }}>
            <strong class="mono" style={{ 'font-size': '13px', overflow: 'hidden', 'text-overflow': 'ellipsis', 'white-space': 'nowrap' }}>
              {selectedFile() || 'Select a file to inspect or edit'}
            </strong>
            <Show when={selectedFile()}>
              <span class="badge mono">{lineCount()} lines</span>
            </Show>
            <Show when={dirty()}>
              <span class="badge warn">Unsaved</span>
            </Show>
          </div>
          <div style={{ display: 'flex', gap: '8px', 'align-items': 'center' }}>
            <Show when={status()}>
              <span class="node-sub">{status()}</span>
            </Show>
            <button
              type="button"
              class="primary btn-sm"
              onClick={() => void saveFile()}
              disabled={!selectedFile() || !dirty()}
            >
              <IconCheck size={13} />
              <span>Save File</span>
            </button>
          </div>
        </div>
        <textarea
          class="file-editor"
          value={content()}
          disabled={!selectedFile()}
          onInput={(e) => setContent(e.currentTarget.value)}
          onKeyDown={(e) => {
            if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === 's') {
              e.preventDefault();
              if (selectedFile() && dirty()) void saveFile();
            }
          }}
          placeholder="Select a file from the left pane to view or edit it (Ctrl/Cmd+S to save)..."
        />
      </div>
    </div>
  );
}
