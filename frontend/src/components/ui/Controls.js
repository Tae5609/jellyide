import React, { useCallback, useRef } from 'react';
import Icon from './Icon';

// Checkbox is a button with role="checkbox": same semantics as a native
// checkbox (Space toggles, aria-checked, "mixed" when indeterminate) with
// the app's own look. onChange receives the next value and the event (so
// callers can read shiftKey for range selection).
export function Checkbox({
  checked,
  indeterminate = false,
  onChange,
  label,
  hint,
  disabled = false,
  className = '',
  id,
  'aria-label': ariaLabel,
  'data-field': dataField,
}) {
  const state = indeterminate ? 'mixed' : Boolean(checked);
  return (
    <button
      type="button"
      role="checkbox"
      id={id}
      aria-checked={state}
      aria-label={ariaLabel}
      data-field={dataField}
      disabled={disabled}
      className={`ui-checkbox ${checked || indeterminate ? 'on' : ''} ${className}`.trim()}
      onClick={(e) => {
        if (onChange) onChange(!checked, e);
      }}
    >
      <span className="ui-checkbox-box" aria-hidden="true">
        {indeterminate ? (
          <Icon name="minus" size={12} strokeWidth={3} />
        ) : (
          checked && <Icon name="check" size={12} strokeWidth={3} />
        )}
      </span>
      {(label || hint) && (
        <span className="ui-checkbox-text">
          {label && <span className="ui-checkbox-label">{label}</span>}
          {hint && <span className="ui-checkbox-hint">{hint}</span>}
        </span>
      )}
    </button>
  );
}

// Switch is an on/off toggle (role="switch").
export function Switch({ checked, onChange, label, hint, disabled = false, id, className = '' }) {
  return (
    <button
      type="button"
      role="switch"
      id={id}
      aria-checked={Boolean(checked)}
      disabled={disabled}
      className={`ui-switch ${checked ? 'on' : ''} ${className}`.trim()}
      onClick={() => onChange && onChange(!checked)}
    >
      <span className="ui-switch-track" aria-hidden="true">
        <span className="ui-switch-thumb" />
      </span>
      {(label || hint) && (
        <span className="ui-checkbox-text">
          {label && <span className="ui-checkbox-label">{label}</span>}
          {hint && <span className="ui-checkbox-hint">{hint}</span>}
        </span>
      )}
    </button>
  );
}

// RadioGroup renders mutually exclusive options with a roving tab stop:
// arrow keys move and select, like native radios. variant "cards" shows
// each option as a selectable card with a hint; "inline" as a compact
// row of pills.
export function RadioGroup({
  value,
  onChange,
  options,
  name,
  variant = 'cards',
  disabled = false,
  className = '',
  'aria-label': ariaLabel,
}) {
  const refs = useRef([]);
  const index = options.findIndex((o) => String(o.value) === String(value));

  const select = useCallback(
    (i) => {
      const o = options[i];
      if (!o || o.disabled) return;
      if (onChange) onChange(o.value);
      const el = refs.current[i];
      if (el) el.focus();
    },
    [options, onChange],
  );

  const onKeyDown = (e, i) => {
    let next = null;
    if (e.key === 'ArrowDown' || e.key === 'ArrowRight') next = (i + 1) % options.length;
    if (e.key === 'ArrowUp' || e.key === 'ArrowLeft')
      next = (i - 1 + options.length) % options.length;
    if (next !== null) {
      e.preventDefault();
      select(next);
    }
  };

  return (
    <div
      role="radiogroup"
      aria-label={ariaLabel}
      className={`ui-radio-group ui-radio-${variant} ${className}`.trim()}
    >
      {options.map((o, i) => {
        const on = i === index;
        return (
          <button
            key={String(o.value)}
            ref={(el) => {
              refs.current[i] = el;
            }}
            type="button"
            role="radio"
            name={name}
            aria-checked={on}
            aria-label={o.ariaLabel}
            tabIndex={on || (index < 0 && i === 0) ? 0 : -1}
            disabled={disabled || o.disabled}
            className={`ui-radio ${on ? 'on' : ''}`}
            onClick={() => select(i)}
            onKeyDown={(e) => onKeyDown(e, i)}
          >
            <span className="ui-radio-dot" aria-hidden="true" />
            {o.icon && <Icon name={o.icon} size={16} className="ui-radio-icon" />}
            <span className="ui-radio-text">
              <span className="ui-radio-label">{o.label}</span>
              {o.hint && <span className="ui-radio-hint">{o.hint}</span>}
            </span>
          </button>
        );
      })}
    </div>
  );
}

// Slider is a range input (role="slider") with pointer dragging, a filled
// track, optional tick marks and the full keyboard model (arrows, Page
// Up/Down, Home/End).
export function Slider({
  value,
  onChange,
  min = 0,
  max = 100,
  step = 1,
  disabled = false,
  marks = false,
  id,
  'aria-label': ariaLabel,
  'aria-labelledby': ariaLabelledBy,
  format = (v) => String(v),
}) {
  const trackRef = useRef(null);
  const clamp = (v) => Math.min(max, Math.max(min, Math.round((v - min) / step) * step + min));
  const pct = max > min ? ((clamp(value) - min) / (max - min)) * 100 : 0;

  const fromPointer = (clientX) => {
    const el = trackRef.current;
    if (!el) return value;
    const r = el.getBoundingClientRect();
    const ratio = r.width > 0 ? (clientX - r.left) / r.width : 0;
    return clamp(min + ratio * (max - min));
  };

  const set = (v) => {
    const next = clamp(v);
    if (next !== value && onChange) onChange(next);
  };

  const onPointerDown = (e) => {
    if (disabled) return;
    e.preventDefault();
    const target = e.currentTarget;
    if (target.setPointerCapture) target.setPointerCapture(e.pointerId);
    target.focus();
    set(fromPointer(e.clientX));
  };
  const onPointerMove = (e) => {
    if (disabled) return;
    if (e.currentTarget.hasPointerCapture && e.currentTarget.hasPointerCapture(e.pointerId)) {
      set(fromPointer(e.clientX));
    }
  };

  const onKeyDown = (e) => {
    if (disabled) return;
    const big = Math.max(step, (max - min) / 10);
    const keys = {
      ArrowRight: value + step,
      ArrowUp: value + step,
      ArrowLeft: value - step,
      ArrowDown: value - step,
      PageUp: value + big,
      PageDown: value - big,
      Home: min,
      End: max,
    };
    if (e.key in keys) {
      e.preventDefault();
      set(keys[e.key]);
    }
  };

  const ticks = [];
  if (marks) {
    for (let v = min; v <= max; v += step) ticks.push(v);
  }

  return (
    <div className={`ui-slider ${disabled ? 'disabled' : ''}`}>
      <div
        ref={trackRef}
        id={id}
        role="slider"
        tabIndex={disabled ? -1 : 0}
        aria-valuemin={min}
        aria-valuemax={max}
        aria-valuenow={clamp(value)}
        aria-valuetext={format(clamp(value))}
        aria-label={ariaLabel}
        aria-labelledby={ariaLabelledBy}
        aria-disabled={disabled || undefined}
        className="ui-slider-track"
        onPointerDown={onPointerDown}
        onPointerMove={onPointerMove}
        onKeyDown={onKeyDown}
      >
        <span className="ui-slider-fill" style={{ width: `${pct}%` }} />
        <span className="ui-slider-thumb" style={{ left: `${pct}%` }} />
      </div>
      {ticks.length > 0 && (
        <div className="ui-slider-marks" aria-hidden="true">
          {ticks.map((t) => (
            <span
              key={t}
              className={t <= value ? 'on' : ''}
              style={{ left: `${((t - min) / (max - min)) * 100}%` }}
            >
              {format(t)}
            </span>
          ))}
        </div>
      )}
    </div>
  );
}
