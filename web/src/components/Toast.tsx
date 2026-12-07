import { For, Show } from 'solid-js';

export interface ToastItem {
  id: number;
  message: string;
  tone?: 'default' | 'success' | 'error';
}

interface Props {
  items: ToastItem[];
  onDismiss: (id: number) => void;
}

export function ToastStack(props: Props) {
  return (
    <Show when={props.items.length > 0}>
      <div class="toast-stack" aria-live="polite" aria-atomic="true">
        <For each={props.items}>
          {(item) => (
            <div class={['toast-item', item.tone || 'default']} role="status">
              <span>{item.message}</span>
              <button
                type="button"
                class="toast-close"
                aria-label="Dismiss notification"
                onClick={() => props.onDismiss(item.id)}
              >
                ×
              </button>
            </div>
          )}
        </For>
      </div>
    </Show>
  );
}
