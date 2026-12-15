import React, { useCallback, useEffect, useId, useLayoutEffect, useRef, useState } from 'react';
import { createPortal } from 'react-dom';
import Icon from './Icon';

// normalize accepts ['a', 'b'] or [{ value, label, hint, icon }].
const normalize = (options) =>
  options.map((o) => (typeof o === 'object' && o !== null ? o : { value: o, label: String(o) }));

const same = (a, b) => String(a) === String(b);

// Select is the app's dropdown: a combobox button that opens a listbox
// rendered in a portal (so it is never clipped by a scrolling card). It
// supports the keyboard model of a native select: arrows, Home/End,
// Enter/Space, Escape, Tab and type-ahead.
export default function Select({
  value,
  onChange,
  options,
  disabled = false,
  id,
  className = '',
  placeholder = 'Select…',
  'aria-label': ariaLabel,
  'aria-labelledby': ariaLabelledBy,
  size = 'md',
}) {
  const items = normalize(options);
  const selectedIndex = items.findIndex((o) => same(o.value, value));
  const selected = selectedIndex >= 0 ? items[selectedIndex] : null;

  const [open, setOpen] = useState(false);
  const [active, setActive] = useState(selectedIndex);
  const [pos, setPos] = useState(null);
  const triggerRef = useRef(null);
  const listRef = useRef(null);
  const typeahead = useRef({ text: '', timer: null });
  const autoId = useId();
  const listId = `${id || autoId}-listbox`;
  const optionId = (i) => `${listId}-opt-${i}`;

  const place = useCallback(() => {
    const el = triggerRef.current;
    if (!el) return;
    const r = el.getBoundingClientRect();
    const listHeight = Math.min(280, items.length * 38 + 12);
    const below = window.innerHeight - r.bottom;
    const up = below < listHeight + 8 && r.top > below;
    setPos({
      left: r.left,
      width: r.width,
      top: up ? undefined : r.bottom + 6,
      bottom: up ? window.innerHeight - r.top + 6 : undefined,
    });
  }, [items.length]);

  const openList = useCallback(() => {
    if (disabled) return;
    setActive(selectedIndex >= 0 ? selectedIndex : 0);
    place();
    setOpen(true);
  }, [disabled, selectedIndex, place]);

  const close = useCallback((refocus = true) => {
    setOpen(false);
    if (refocus && triggerRef.current) triggerRef.current.focus();
  }, []);

  const choose = (i) => {
    const item = items[i];
    if (!item || item.disabled) return;
    if (!same(item.value, value) && onChange) onChange(item.value);
    close();
  };

  // Keep the list attached to the trigger while the page scrolls.
  useLayoutEffect(() => {
    if (!open) return undefined;
    place();
    const onMove = () => place();
    window.addEventListener('resize', onMove);
    window.addEventListener('scroll', onMove, true);
    return () => {
      window.removeEventListener('resize', onMove);
      window.removeEventListener('scroll', onMove, true);
    };
  }, [open, place]);

  // Click outside closes.
  useEffect(() => {
    if (!open) return undefined;
    const onDown = (e) => {
      if (triggerRef.current && triggerRef.current.contains(e.target)) return;
      if (listRef.current && listRef.current.contains(e.target)) return;
      close(false);
    };
    document.addEventListener('mousedown', onDown);
    return () => document.removeEventListener('mousedown', onDown);
  }, [open, close]);

  // Scroll the active option into view.
  useEffect(() => {
    if (!open || active < 0 || !listRef.current) return;
    const el = listRef.current.querySelector(`[data-index="${active}"]`);
    if (el && el.scrollIntoView) el.scrollIntoView({ block: 'nearest' });
  }, [open, active]);

  useEffect(() => () => clearTimeout(typeahead.current.timer), []);

  const move = (delta) => {
    if (items.length === 0) return;
    let i = active;
    for (let n = 0; n < items.length; n += 1) {
      i = (i + delta + items.length) % items.length;
      if (!items[i].disabled) break;
    }
    setActive(i);
  };

  const onKeyDown = (e) => {
    switch (e.key) {
      case 'ArrowDown':
        e.preventDefault();
        if (!open) openList();
        else move(1);
        break;
      case 'ArrowUp':
        e.preventDefault();
        if (!open) openList();
        else move(-1);
        break;
      case 'Home':
        if (open) {
          e.preventDefault();
          setActive(0);
        }
        break;
      case 'End':
        if (open) {
          e.preventDefault();
          setActive(items.length - 1);
        }
        break;
      case 'Enter':
      case ' ':
        e.preventDefault();
        if (open) choose(active);
        else openList();
        break;
      case 'Escape':
        if (open) {
          e.preventDefault();
          e.stopPropagation();
          close();
        }
        break;
      case 'Tab':
        if (open) close(false);
        break;
      default:
        if (e.key.length === 1 && !e.ctrlKey && !e.metaKey && !e.altKey) {
          const t = typeahead.current;
          t.text += e.key.toLowerCase();
          clearTimeout(t.timer);
          t.timer = setTimeout(() => {
            t.text = '';
          }, 600);
          const hit = items.findIndex((o) => String(o.label).toLowerCase().startsWith(t.text));
          if (hit >= 0) {
            if (open) setActive(hit);
            else if (onChange && !same(items[hit].value, value)) onChange(items[hit].value);
          }
        }
    }
  };

  return (
    <>
      <button
        ref={triggerRef}
        type="button"
        id={id}
        role="combobox"
        aria-haspopup="listbox"
        aria-expanded={open}
        aria-controls={listId}
        aria-label={ariaLabel}
        aria-labelledby={ariaLabelledBy}
        aria-activedescendant={open && active >= 0 ? optionId(active) : undefined}
        className={`ui-select ui-select-${size} ${open ? 'open' : ''} ${className}`.trim()}
        disabled={disabled}
        onClick={() => (open ? close() : openList())}
        onKeyDown={onKeyDown}
      >
        {selected && selected.icon && <Icon name={selected.icon} size={15} />}
        <span className={`ui-select-value ${selected ? '' : 'placeholder'}`}>
          {selected ? selected.label : placeholder}
        </span>
        <Icon name="chevronDown" size={16} className="ui-select-chevron" />
      </button>
      {open &&
        pos &&
        createPortal(
          <ul
            ref={listRef}
            id={listId}
            role="listbox"
            aria-label={ariaLabel}
            className="ui-select-list"
            style={{
              left: pos.left,
              minWidth: pos.width,
              top: pos.top,
              bottom: pos.bottom,
            }}
          >
            {items.map((o, i) => {
              const isSel = same(o.value, value);
              return (
                <li
                  key={String(o.value)}
                  id={optionId(i)}
                  data-index={i}
                  role="option"
                  aria-selected={isSel}
                  aria-disabled={o.disabled || undefined}
                  className={`ui-select-option ${i === active ? 'active' : ''} ${
                    isSel ? 'selected' : ''
                  } ${o.disabled ? 'disabled' : ''}`}
                  onMouseDown={(e) => e.preventDefault()}
                  onMouseEnter={() => setActive(i)}
                  onClick={() => choose(i)}
                >
                  {o.icon && <Icon name={o.icon} size={15} />}
                  <span className="ui-select-option-text">
                    <span>{o.label}</span>
                    {o.hint && <span className="ui-select-option-hint">{o.hint}</span>}
                  </span>
                  {isSel && <Icon name="check" size={15} className="ui-select-check" />}
                </li>
              );
            })}
          </ul>,
          document.body,
        )}
    </>
  );
}
