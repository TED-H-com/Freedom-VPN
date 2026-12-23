import { useCallback, useState } from 'react';

export type CopyState = 'idle' | 'copied' | 'failed';

/**
 * Copies text to the clipboard and reports whether it worked. A browser with
 * no clipboard access, or one that refuses the write, reads as `failed`, never
 * as `copied`, so the screen can tell the reader to copy the text by hand.
 */
export function useCopyText(): {
  state: CopyState;
  copy: (text: string) => Promise<void>;
  reset: () => void;
} {
  const [state, setState] = useState<CopyState>('idle');

  const copy = useCallback(async (text: string) => {
    const clipboard = typeof navigator === 'undefined' ? undefined : navigator.clipboard;
    if (!clipboard || typeof clipboard.writeText !== 'function') {
      setState('failed');
      return;
    }
    try {
      await clipboard.writeText(text);
      setState('copied');
    } catch {
      setState('failed');
    }
  }, []);

  const reset = useCallback(() => setState('idle'), []);

  return { state, copy, reset };
}
