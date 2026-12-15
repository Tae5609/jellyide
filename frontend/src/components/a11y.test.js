import React, { useState } from 'react';
import { render, screen } from '@testing-library/react';
import userEvent from '@testing-library/user-event';
import { useDialog, useDocumentTitle } from './a11y';

function Dialog({ onClose }) {
  const ref = useDialog();
  return (
    <div ref={ref} tabIndex={-1} role="dialog" aria-modal="true" aria-label="Test">
      <button type="button">First</button>
      <button type="button" onClick={onClose}>
        Last
      </button>
    </div>
  );
}

function Harness() {
  const [open, setOpen] = useState(false);
  return (
    <>
      <button type="button" onClick={() => setOpen(true)}>
        Open
      </button>
      {open && <Dialog onClose={() => setOpen(false)} />}
    </>
  );
}

describe('useDialog', () => {
  test('moves focus in, traps Tab and restores focus on close', async () => {
    const user = userEvent.setup();
    render(<Harness />);
    const opener = screen.getByRole('button', { name: 'Open' });
    await user.click(opener);

    const first = screen.getByRole('button', { name: 'First' });
    const last = screen.getByRole('button', { name: 'Last' });
    expect(first).toHaveFocus();

    await user.tab();
    expect(last).toHaveFocus();
    await user.tab();
    expect(first).toHaveFocus();
    await user.tab({ shift: true });
    expect(last).toHaveFocus();

    await user.keyboard('{Enter}');
    expect(screen.queryByRole('dialog')).not.toBeInTheDocument();
    expect(opener).toHaveFocus();
  });
});

describe('useDocumentTitle', () => {
  function Page({ title }) {
    useDocumentTitle(title);
    return null;
  }

  test('names the tab after the page', () => {
    const { rerender } = render(<Page title="Settings" />);
    expect(document.title).toBe('Settings · JellyIDE');
    rerender(<Page title="" />);
    expect(document.title).toBe('JellyIDE');
  });
});
