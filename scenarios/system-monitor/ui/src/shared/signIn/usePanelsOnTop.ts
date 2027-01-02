import { layerManager } from '@vrooli/react-component-library/LayerManager/2';
import { useEffect } from 'react';

const PANEL = ':scope > .vc-layer:not([hidden])';

/**
 * A shared panel can open over one of this app's own dialogs, to sign in for
 * what the dialog needs. The dialog then leaves the panel usable, and Escape
 * closes the panel only.
 */
export function usePanelsOnTop(): void {
  useEffect(() => {
    let leave: (() => void) | undefined;
    const look = () => {
      const panel = document.body.querySelector<HTMLElement>(PANEL);
      if (panel && !leave) {
        leave = layerManager.push({ id: 'shared-panel', kind: 'dialog', modal: false });
        panel.inert = false;
        panel.removeAttribute('aria-hidden');
      } else if (!panel && leave) {
        // After the key press that closed the panel, or the same press closes the dialog too.
        setTimeout(leave, 0);
        leave = undefined;
      }
    };
    const watch = new MutationObserver(look);
    watch.observe(document.body, { childList: true });
    look();
    return () => {
      watch.disconnect();
      leave?.();
    };
  }, []);
}
