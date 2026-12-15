# Accessibility

JellyIDE's web UI targets **WCAG 2.2 Level AA**. This page records how each
area is met and how to keep it that way.

## How it is checked

- **Automated:** every route is audited with [axe-core](https://github.com/dequelabs/axe-core)
  (tags `wcag2a`, `wcag2aa`, `wcag21a`, `wcag21aa`, `wcag22aa`, `best-practice`)
  at 1280px, 360px and 320px wide. Target: zero violations.
- **Keyboard:** the skip link, dialog focus trapping and focus return, and
  every custom control (Select, Checkbox, Switch, RadioGroup, Slider) are
  operated with the keyboard only. `src/components/a11y.test.js` covers the
  dialog focus behaviour.
- **Reflow and text spacing:** every page is checked at 320px for horizontal
  overflow, with and without the WCAG 1.4.12 text-spacing overrides.

## Rules for new UI

| Area | Rule | WCAG |
|---|---|---|
| Colour | Body text 4.5:1, large text 3:1. Text on an `--accent` fill uses `--on-accent`. Error text uses `--danger`. | 1.4.3 |
| Control boundaries | Inputs, selects, checkboxes, radios and switches use `--border-control` (3:1). | 1.4.11 |
| Focus | Never remove the focus ring; the global `:focus-visible` outline is the indicator. | 2.4.7 |
| Headings | One `h1` per page (`.page-title`), then `h2` for sections, `h3` below them. | 1.3.1 |
| Landmarks | Page content lives in `<main id="main-content">`; the skip link targets it. | 2.4.1 |
| Page title | Call `useDocumentTitle` for any new top-level page. | 2.4.2 |
| Dialogs | `role="dialog"` (or `alertdialog`), `aria-modal="true"`, a label, `tabIndex={-1}` and the `useDialog` ref. Close on Escape. | 2.1.2, 2.4.3 |
| Controls | Use the components in `src/components/ui`; never put a control inside another control. Icon-only buttons need `aria-label`. | 4.1.2 |
| Target size | Pointer targets are at least 24×24px (`.icon-btn` already is). | 2.5.8 |
| Dragging | Anything draggable also works with a single click or a button (the cover drop zone has "Upload image"; the slider accepts a click). | 2.5.7 |
| Sticky UI | Keep focused controls clear of sticky bars (`scroll-padding`). | 2.4.11 |
| Status | Errors use `role="alert"`, progress and success use `role="status"`. | 4.1.3 |
| Forms | Visible labels; `autocomplete` on sign-in and password fields; no puzzles or copy-blocking on sign-in. | 1.3.5, 3.3.2, 3.3.8 |
| Motion | Animations stop under `prefers-reduced-motion: reduce`. | 2.3.3 (AAA, kept) |
