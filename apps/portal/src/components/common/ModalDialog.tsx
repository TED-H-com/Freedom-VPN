import React, { useLayoutEffect, useRef } from 'react';

interface ModalDialogProps {
  /** id of the heading that names the dialog. */
  labelledBy: string;
  testId: string;
  className?: string;
  style?: React.CSSProperties;
  /**
   * Escape calls this to close the dialog. Without it the dialog stays open on
   * Escape, because it waits for the answer its buttons give.
   */
  onCancel?: () => void;
  /** The control that takes focus when the dialog opens; the first control inside if unset. */
  initialFocus?: React.RefObject<HTMLElement | null>;
  children: React.ReactNode;
}

const FOCUSABLE =
  'button:not([disabled]), [href], input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])';

/**
 * A modal dialog that behaves like one: it opens in the browser's top layer
 * with showModal(), so the page behind it can be neither seen by a screen
 * reader nor reached with Tab; focus moves inside when it opens; Escape closes
 * it only when onCancel is given; and focus goes back to the control that had
 * it when the dialog closes. The dialog is open while it is rendered: when the
 * browser closes it by itself (Chrome does on a second Escape with no click in
 * between), it opens again and the close counts as an Escape.
 */
export function ModalDialog({
  labelledBy,
  testId,
  className = 'modal-dialog',
  style,
  onCancel,
  initialFocus,
  children,
}: ModalDialogProps): React.ReactElement {
  const ref = useRef<HTMLDialogElement>(null);

  // A layout effect, so the dialog closes while it is still in the document
  // and the browser can hand focus back before React removes it.
  useLayoutEffect(() => {
    const dialog = ref.current;
    if (!dialog) return undefined;
    const opener =
      document.activeElement instanceof HTMLElement ? document.activeElement : null;
    if (!dialog.open) dialog.showModal();
    const first = initialFocus?.current ?? dialog.querySelector<HTMLElement>(FOCUSABLE);
    first?.focus();
    return () => {
      if (dialog.open) dialog.close();
      if (opener && opener.isConnected && !dialog.contains(opener)) {
        opener.focus();
      }
    };
  }, [initialFocus]);

  return (
    <dialog
      ref={ref}
      className={className}
      style={style}
      aria-modal="true"
      aria-labelledby={labelledBy}
      data-testid={testId}
      onCancel={(event) => {
        event.preventDefault();
        onCancel?.();
      }}
      onClose={() => {
        const dialog = ref.current;
        // Closing it ourselves happens only as it leaves the document.
        if (!dialog || !dialog.isConnected || dialog.open) return;
        dialog.showModal();
        onCancel?.();
      }}
    >
      {children}
    </dialog>
  );
}
