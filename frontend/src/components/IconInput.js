import React from 'react';
import { Icon } from './ui';

// An <input> with a decorative leading icon. All props go to the input;
// the icon is aria-hidden, so the <label> stays the accessible name.
export default function IconInput({ icon, ...props }) {
  return (
    <span className="input-icon">
      <Icon name={icon} size={18} className="input-icon-glyph" />
      <input {...props} />
    </span>
  );
}
