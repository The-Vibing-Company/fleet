import { useEffect, useState } from 'preact/hooks';
import { apiFetch, FileEntry } from '../api';

interface Props {
  nodeId: string;
  token: string;
}

export function FilesView({ nodeId, token }: Props) {
  const [dirPath, setDirPath] = useState('.');
  const [entries, setEntries] = useState<FileEntry[]>([]);
  const [selectedFile, setSelectedFile] = useState('');
  const [content, setContent] = useState('');
  const [status, setStatus] = useState('');
  const [error, setError] = useState('');

  const loadDir = async (target: string) => {
    setError('');
    try {
      const res = await apiFetch<{ path: string; entries: FileEntry[] }>(
        `/api/v1/nodes/${encodeURIComponent(nodeId)}/files?path=${encodeURIComponent(target)}`,
        token
      );
      setDirPath(res.path || target);
      setEntries(res.entries || []);
    } catch (err) {
      setError((err as Error).message);
    }
  };

  useEffect(() => {
    loadDir('.');
    setSelectedFile('');
    setContent('');
  }, [nodeId]);

  const openFile = async (p: string) => {
    setError('');
    setStatus('Loading...');
    try {
      const res = await apiFetch<{ path: string; content: string }>(
        `/api/v1/nodes/${encodeURIComponent(nodeId)}/files?action=read&path=${encodeURIComponent(p)}`,
        token
      );
      setSelectedFile(res.path);
      setContent(res.content);
      setStatus('');
    } catch (err) {
      setStatus('');
      setError((err as Error).message);
    }
  };

  const saveFile = async () => {
    if (!selectedFile) return;
    setError('');
    setStatus('Saving...');
    try {
      await apiFetch(`/api/v1/nodes/${encodeURIComponent(nodeId)}/files`, token, {
        method: 'PUT',
        body: JSON.stringify({ path: selectedFile, content }),
      });
      setStatus('Saved');
    } catch (err) {
      setStatus('');
      setError((err as Error).message);
    }
  };

  const goUp = () => {
    if (dirPath === '/' || dirPath === '.') {
      loadDir('/');
      return;
    }
    const parts = dirPath.replace(/\/+$/, '').split('/');
    parts.pop();
    loadDir(parts.join('/') || '/');
  };

  return (
    <div class="grid-2">
      <div class="panel">
        <h2>Remote Directory</h2>
        <div style={{ display: 'flex', gap: '8px', marginBottom: '12px' }}>
          <button onClick={goUp}>Up</button>
          <input
            class="mono"
            style={{ flex: 1 }}
            value={dirPath}
            onInput={(e) => setDirPath((e.target as HTMLInputElement).value)}
          />
          <button class="primary" onClick={() => loadDir(dirPath)}>Go</button>
        </div>
        {error && <div style={{ color: '#ff8e8e', marginBottom: '8px' }}>{error}</div>}
        <div style={{ maxHeight: '420px', overflowY: 'auto' }}>
          {entries.map((entry) => (
            <div
              key={entry.path}
              style={{
                display: 'flex',
                justifyContent: 'space-between',
                padding: '6px 8px',
                borderBottom: '1px solid var(--border)',
                cursor: 'pointer',
              }}
              onClick={() => (entry.is_dir ? loadDir(entry.path) : openFile(entry.path))}
            >
              <span class="mono" style={{ color: entry.is_dir ? 'var(--accent)' : 'var(--text)' }}>
                {entry.is_dir ? `${entry.name}/` : entry.name}
              </span>
              <span class="node-sub mono">{entry.is_dir ? 'dir' : `${entry.size} B`}</span>
            </div>
          ))}
        </div>
      </div>

      <div class="panel">
        <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '10px' }}>
          <h2 style={{ margin: 0 }}>{selectedFile || 'Select a file to inspect/edit'}</h2>
          <div style={{ display: 'flex', gap: '8px', alignItems: 'center' }}>
            {status && <span class="node-sub">{status}</span>}
            <button class="primary" onClick={saveFile} disabled={!selectedFile}>Save File</button>
          </div>
        </div>
        <textarea
          class="mono"
          rows={18}
          style={{ width: '100%', resize: 'vertical', fontSize: '12px' }}
          value={content}
          onInput={(e) => setContent((e.target as HTMLTextAreaElement).value)}
          placeholder="File contents appear here..."
        />
      </div>
    </div>
  );
}
