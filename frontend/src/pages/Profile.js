import React, { useState } from 'react';
import { apiFetch } from '../api';
import { useAuth } from '../auth/AuthContext';
import { Icon } from '../components/ui';
import { CardHead, Message, readError } from '../components/SettingsParts';

// Profile: everything about the signed-in user's own account. Platform
// settings (downloads, updates, registration) are on Administration.
export default function Profile() {
  const { user } = useAuth();

  return (
    <div className="page-container fade-in-up">
      <div className="page-header">
        <h1 className="page-title">Profile</h1>
        <p className="page-subtitle">Your account and sign-in</p>
      </div>

      <div className="settings-grid">
        {user && <AccountCard user={user} />}
        {user && user.provider === 'local' && <ChangePasswordCard />}
      </div>
    </div>
  );
}

const PROVIDER_LABELS = {
  local: 'Local account',
  oidc: 'Single sign-on (OIDC)',
  saml: 'Single sign-on (SAML)',
};

function AccountCard({ user }) {
  const rows = [
    ['Username', user.username],
    ['Display name', user.display_name],
    ['Email', user.email],
    ['Sign-in', PROVIDER_LABELS[user.provider] || user.provider],
    ['Role', user.is_admin ? 'Administrator' : 'User'],
  ].filter(([, v]) => v);
  return (
    <div className="card settings-card" data-testid="account-card">
      <CardHead icon="user" title="Account" subtitle="How you appear in JellyIDE" />
      <dl className="account-list">
        {rows.map(([k, v]) => (
          <div key={k} className="account-row">
            <dt>{k}</dt>
            <dd>{v}</dd>
          </div>
        ))}
      </dl>
    </div>
  );
}

function ChangePasswordCard() {
  const [current, setCurrent] = useState('');
  const [next, setNext] = useState('');
  const [confirm, setConfirm] = useState('');
  const [saving, setSaving] = useState(false);
  const [msg, setMsg] = useState(null);

  const submit = async (e) => {
    e.preventDefault();
    setMsg(null);
    if (!current) {
      setMsg({ type: 'error', text: 'Enter your current password.' });
      return;
    }
    if (next.length < 8) {
      setMsg({ type: 'error', text: 'New password must be at least 8 characters.' });
      return;
    }
    if (next !== confirm) {
      setMsg({ type: 'error', text: 'New passwords do not match.' });
      return;
    }
    setSaving(true);
    try {
      const res = await apiFetch('/auth/password', {
        method: 'POST',
        body: JSON.stringify({
          current_password: current,
          new_password: next,
        }),
      });
      if (res.ok) {
        setMsg({ type: 'success', text: 'Password changed successfully.' });
        setCurrent('');
        setNext('');
        setConfirm('');
      } else {
        setMsg({ type: 'error', text: await readError(res, 'Failed to change password.') });
      }
    } catch (err) {
      setMsg({ type: 'error', text: err.message });
    }
    setSaving(false);
  };

  return (
    <div className="card settings-card">
      <CardHead icon="key" title="Change password" subtitle="For your local account" />
      <form onSubmit={submit}>
        <Message msg={msg} />
        <div className="settings-field">
          <label className="settings-label" htmlFor="pw-current">
            Current password
          </label>
          <input
            id="pw-current"
            className="settings-input"
            type="password"
            autoComplete="current-password"
            value={current}
            onChange={(e) => setCurrent(e.target.value)}
          />
        </div>
        <div className="settings-field">
          <label className="settings-label" htmlFor="pw-new">
            New password
          </label>
          <input
            id="pw-new"
            className="settings-input"
            type="password"
            autoComplete="new-password"
            value={next}
            onChange={(e) => setNext(e.target.value)}
          />
          <p className="settings-hint">At least 8 characters.</p>
        </div>
        <div className="settings-field">
          <label className="settings-label" htmlFor="pw-confirm">
            Confirm new password
          </label>
          <input
            id="pw-confirm"
            className="settings-input"
            type="password"
            autoComplete="new-password"
            value={confirm}
            onChange={(e) => setConfirm(e.target.value)}
          />
        </div>
        <button
          className="btn-primary settings-save"
          type="submit"
          disabled={saving || !current || !next || !confirm}
        >
          <Icon name="key" />
          {saving ? 'Saving...' : 'Change Password'}
        </button>
      </form>
    </div>
  );
}
