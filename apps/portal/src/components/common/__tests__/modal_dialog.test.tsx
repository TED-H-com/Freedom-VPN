import { fireEvent, render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import React, { useRef, useState } from 'react';
import { readdirSync, readFileSync, statSync } from 'node:fs';
import { dirname, join, resolve } from 'node:path';
import { fileURLToPath } from 'node:url';
import { describe, expect, it, vi } from 'vitest';
import { ApiError } from '../../../api';
import { I18nProvider } from '../../../i18n';
import { assertAccessible } from '../../../test/setup';
import { ConflictDialog } from '../ConflictDialog';
import { ModalDialog } from '../ModalDialog';

// A dialog that asks for a decision is a real modal: it opens in the top
// layer, focus moves inside it, Escape closes it only where closing is a safe
// answer, and focus goes back to the control that opened it. jsdom has no top
// layer, so these tests check what the component does; the browser checks in
// e2e/portal.spec.ts cover Tab staying inside.

const SRC = resolve(dirname(fileURLToPath(import.meta.url)), '../../..');

function sourceFiles(dir: string): string[] {
  const files: string[] = [];
  for (const name of readdirSync(dir)) {
    const path = join(dir, name);
    if (statSync(path).isDirectory()) {
      if (name !== '__tests__') files.push(...sourceFiles(path));
    } else if (name.endsWith('.tsx') && !name.endsWith('.test.tsx')) {
      files.push(path);
    }
  }
  return files;
}

// The browser sends `cancel` to an open modal when the reader presses Escape.
function pressEscapeOn(dialog: HTMLElement): void {
  fireEvent(dialog, new Event('cancel', { cancelable: true }));
}

interface HarnessProps {
  onCancel?: () => void;
  focusField?: boolean;
}

function Harness({ onCancel, focusField = false }: HarnessProps): React.ReactElement {
  const [open, setOpen] = useState(false);
  const field = useRef<HTMLInputElement>(null);
  return (
    <main>
      <button type="button" onClick={() => setOpen(true)}>
        Remove node
      </button>
      {open && (
        <ModalDialog
          labelledBy="harness-title"
          testId="harness-dialog"
          initialFocus={focusField ? field : undefined}
          onCancel={
            onCancel
              ? () => {
                  onCancel();
                  setOpen(false);
                }
              : undefined
          }
        >
          <h2 id="harness-title">Remove this node?</h2>
          <label htmlFor="harness-reason">Reason</label>
          <input id="harness-reason" ref={field} />
          <button type="button" onClick={() => setOpen(false)}>
            Keep it
          </button>
          <button type="button">Remove</button>
        </ModalDialog>
      )}
    </main>
  );
}

describe('Dialogs are real modals (§18)', () => {
  it('Test18_ADialogOpensNamedWithFocusInside', async () => {
    const user = userEvent.setup();
    const { container } = render(<Harness />);
    await user.click(screen.getByRole('button', { name: 'Remove node' }));

    const dialog = screen.getByRole('dialog', { name: 'Remove this node?' });
    expect(dialog).toBe(screen.getByTestId('harness-dialog'));
    expect(dialog).toHaveAttribute('open');
    expect(dialog).toHaveAttribute('aria-modal', 'true');
    expect(dialog.className).toBe('modal-dialog');
    // With no control named, the first one the reader can use takes focus.
    expect(screen.getByRole('textbox', { name: 'Reason' })).toHaveFocus();
    await assertAccessible(container);
  });

  it('Test18_ADialogFocusesTheControlItNames', async () => {
    const user = userEvent.setup();
    render(<Harness focusField />);
    await user.click(screen.getByRole('button', { name: 'Remove node' }));
    expect(screen.getByRole('textbox', { name: 'Reason' })).toHaveFocus();
  });

  it('Test18_ClosingADialogReturnsFocusToItsOpener', async () => {
    const user = userEvent.setup();
    render(<Harness />);
    const opener = screen.getByRole('button', { name: 'Remove node' });
    await user.click(opener);
    await user.click(screen.getByRole('button', { name: 'Keep it' }));
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(opener).toHaveFocus();
  });

  it('Test18_EscapeClosesADialogThatAllowsIt', async () => {
    const user = userEvent.setup();
    const onCancel = vi.fn();
    render(<Harness onCancel={onCancel} />);
    const opener = screen.getByRole('button', { name: 'Remove node' });
    await user.click(opener);

    const cancel = new Event('cancel', { cancelable: true });
    fireEvent(screen.getByTestId('harness-dialog'), cancel);
    // The component closes the dialog itself, so React state stays the record.
    expect(cancel.defaultPrevented).toBe(true);
    expect(onCancel).toHaveBeenCalledTimes(1);
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(opener).toHaveFocus();
  });

  it('Test18_EscapeLeavesADialogWithoutACancelOpen', async () => {
    const user = userEvent.setup();
    render(<Harness />);
    await user.click(screen.getByRole('button', { name: 'Remove node' }));
    const dialog = screen.getByTestId('harness-dialog');
    pressEscapeOn(dialog);
    expect(dialog).toBeInTheDocument();
    expect(dialog).toHaveAttribute('open');
  });

  it('Test18_ADialogTheBrowserClosesOpensAgain', async () => {
    const user = userEvent.setup();
    render(<Harness />);
    await user.click(screen.getByRole('button', { name: 'Remove node' }));
    const dialog = screen.getByTestId('harness-dialog');
    // Chrome closes a modal by itself on a second Escape with no click between.
    dialog.removeAttribute('open');
    fireEvent(dialog, new Event('close'));
    expect(dialog).toHaveAttribute('open');
    expect(screen.getByRole('dialog', { name: 'Remove this node?' })).toBe(dialog);
  });

  it('Test18_ABrowserCloseCountsAsEscape', async () => {
    const user = userEvent.setup();
    const onCancel = vi.fn();
    render(<Harness onCancel={onCancel} />);
    const opener = screen.getByRole('button', { name: 'Remove node' });
    await user.click(opener);
    const dialog = screen.getByTestId('harness-dialog');
    dialog.removeAttribute('open');
    fireEvent(dialog, new Event('close'));
    expect(onCancel).toHaveBeenCalledTimes(1);
    expect(screen.queryByRole('dialog')).toBeNull();
    expect(opener).toHaveFocus();
  });

  it('Test18_TheConflictDialogOffersOnlyTheReload', async () => {
    const onReload = vi.fn();
    const error = new ApiError({
      status: 412,
      code: 'RESOURCE_VERSION_CONFLICT',
      userMessage: { 'zh-TW': '資料已被更新', en: 'The record changed' },
      serverMessage: 'Node configuration was modified by another process.',
      requestId: 'req_modal_dialog_test',
      retryable: false,
      retryAfterSeconds: null,
      details: { current_resource_version: '7' },
    });
    const { container } = render(
      <I18nProvider initialLocale="en">
        <main>
          <ConflictDialog error={error} onReload={onReload} />
        </main>
      </I18nProvider>,
    );
    const dialog = screen.getByTestId('conflict-dialog');
    expect(dialog.tagName).toBe('DIALOG');
    expect(dialog).toHaveAttribute('open');
    expect(dialog).toHaveTextContent('7');
    expect(screen.getByTestId('conflict-reload-btn')).toHaveFocus();

    // Escape cannot dismiss it: the edit is stale until the record reloads.
    pressEscapeOn(dialog);
    expect(dialog).toHaveAttribute('open');
    expect(onReload).not.toHaveBeenCalled();
    await assertAccessible(container);
  });

  it('Test18_EveryDialogTheScreensDrawIsAModalDialog', () => {
    const files = sourceFiles(SRC);
    expect(files.length).toBeGreaterThan(30);
    const drawers: string[] = [];
    let dialogs = 0;
    for (const path of files) {
      const text = readFileSync(path, 'utf8');
      const name = path.slice(SRC.length + 1);
      dialogs += text.match(/<ModalDialog\b/g)?.length ?? 0;
      if (name === join('components', 'common', 'ModalDialog.tsx')) continue;
      if (
        /<dialog\b/.test(text) ||
        /role=["'](alert)?dialog["']/.test(text) ||
        /aria-modal/.test(text) ||
        text.includes('modal-backdrop')
      ) {
        drawers.push(name);
      }
    }
    expect(drawers).toEqual([]);
    expect(dialogs).toBeGreaterThanOrEqual(3);
  });
});
