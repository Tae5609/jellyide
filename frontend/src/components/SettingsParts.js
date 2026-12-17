import React from 'react';
import { Icon } from './ui';

// readError returns the JSON {error} of a failed response, or fallback.
export async function readError(res, fallback) {
  try {
    const data = await res.json();
    if (data && data.error) return data.error;
  } catch (_) {
    // Non-JSON error body; keep the fallback.
  }
  return fallback;
}

// CardHead is the icon + title + subtitle header every settings card uses.
export function CardHead({ icon, title, subtitle, aside }) {
  return (
    <div className="card-head">
      <span className="card-head-icon" aria-hidden="true">
        <Icon name={icon} size={18} />
      </span>
      <div className="card-head-text">
        <h2 className="card-head-title settings-card-title">{title}</h2>
        {subtitle && <p className="card-head-subtitle">{subtitle}</p>}
      </div>
      {aside && <div className="card-head-aside">{aside}</div>}
    </div>
  );
}

// Message is an inline success/error/warning line with a matching icon.
export function Message({ msg }) {
  if (!msg) return null;
  const icon = { success: 'checkCircle', error: 'xCircle', warning: 'alert' }[msg.type] || 'info';
  return (
    <p className={`settings-msg ${msg.type}`} role={msg.type === 'error' ? 'alert' : 'status'}>
      <Icon name={icon} size={15} />
      <span>{msg.text}</span>
    </p>
  );
}

export const fmtDate = (s) => (s ? new Date(s).toLocaleString() : 'Never');
