import React from 'react';
import { Icon } from './ui';
import { THEMES, useTheme } from '../theme';

// ThemeToggle is a small icon button that steps through the themes. It
// shows the active theme's icon; the label names the one it switches to.
export default function ThemeToggle({ className = '' }) {
  const { theme, cycle } = useTheme();
  const next = THEMES[(THEMES.indexOf(theme) + 1) % THEMES.length];
  const label = `Switch to ${next.label.toLowerCase()} theme`;
  return (
    <button
      type="button"
      className={`theme-toggle ${className}`.trim()}
      title={label}
      aria-label={label}
      onClick={cycle}
    >
      <Icon name={theme.icon} size={18} />
    </button>
  );
}
