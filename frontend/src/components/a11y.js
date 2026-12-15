import { useEffect, useRef } from 'react';

// Accessibility helpers shared by pages and dialogs (WCAG 2.2 AA).

const FOCUSABLE = [
  'a[href]',
  'button:not([disabled])',
  'input:not([disabled]):not([type="hidden"])',
  'select:not([disabled])',
  'textarea:not([disabled])',
  '[tabindex]:not([tabindex="-1"])',
].join(',');

// useDocumentTitle names the browser tab after the current page (2.4.2).
export function useDocumentTitle(title) {
  useEffect(() => {
    document.title = title ? `${title} · JellyIDE` : 'JellyIDE';
  }, [title]);
}

// useDialog manages focus for a modal dialog (2.4.3, 2.1.2): while the
// dialog is open, focus moves into it (to [data-autofocus], else the first
// control, else the dialog itself), Tab and Shift+Tab cycle inside it, and
// when it closes focus returns to the element that opened it. Escape is
// left to each dialog, which already closes on it. Attach the returned ref
// to the element with role="dialog" and give it tabIndex={-1}.
export function useDialog(active = true) {
  const ref = useRef(null);

  useEffect(() => {
    const node = ref.current;
    if (!active || !node) return undefined;
    const previous = document.activeElement;
    const focusables = () =>
      Array.from(node.querySelectorAll(FOCUSABLE)).filter(
        (el) => !el.closest('[aria-hidden="true"]'),
      );

    if (!node.contains(document.activeElement)) {
      const target = node.querySelector('[data-autofocus]') || focusables()[0] || node;
      target.focus();
    }

    const onKeyDown = (e) => {
      if (e.key !== 'Tab') return;
      const list = focusables();
      if (list.length === 0) {
        e.preventDefault();
        node.focus();
        return;
      }
      const first = list[0];
      const last = list[list.length - 1];
      const current = document.activeElement;
      if (e.shiftKey && (current === first || current === node)) {
        e.preventDefault();
        last.focus();
      } else if (!e.shiftKey && current === last) {
        e.preventDefault();
        first.focus();
      }
    };
    node.addEventListener('keydown', onKeyDown);
    return () => {
      node.removeEventListener('keydown', onKeyDown);
      if (previous && typeof previous.focus === 'function' && document.contains(previous)) {
        previous.focus();
      }
    };
  }, [active]);

  return ref;
}
