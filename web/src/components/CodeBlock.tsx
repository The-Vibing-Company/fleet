import { createSignal, Show } from 'solid-js';
import { copyToClipboard } from '../api';
import { IconCheck, IconCopy } from './Icons';

interface Props {
  code: string;
  label?: string;
  stepNumber?: string;
  onCopy?: () => void;
}

export function CodeBlock(props: Props) {
  const [copied, setCopied] = createSignal(false);

  const handleCopy = async () => {
    const ok = await copyToClipboard(props.code);
    if (ok) {
      setCopied(true);
      props.onCopy?.();
      setTimeout(() => setCopied(false), 1800);
    }
  };

  return (
    <div class="code-block">
      <div class="code-block-head">
        <span class="code-block-label">
          <Show when={props.stepNumber}>
            <span class="step-num mono">{props.stepNumber}</span>
          </Show>
          <span>{props.label || ''}</span>
        </span>
        <button type="button" class={['btn-sm', { 'btn-copied': copied() }]} onClick={handleCopy}>
          <Show when={copied()} fallback={<IconCopy size={13} />}>
            <IconCheck size={13} />
          </Show>
          <span>{copied() ? 'Copied' : 'Copy'}</span>
        </button>
      </div>
      <pre class="pre-out code-pre">{props.code}</pre>
    </div>
  );
}
