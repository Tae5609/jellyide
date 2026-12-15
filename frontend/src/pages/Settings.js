import React, { useCallback, useEffect, useRef, useState } from 'react';
import { useModal } from '../components/ModalContext';
import { apiFetch } from '../api';
import { useAuth } from '../auth/AuthContext';
import { Icon, Select, Checkbox, Switch, RadioGroup, Slider } from '../components/ui';

// readError returns the JSON {error} of a failed response, or fallback.
async function readError(res, fallback) {
  try {
    const data = await res.json();
    if (data && data.error) return data.error;
  } catch (_) {
    // Non-JSON error body; keep the fallback.
  }
  return fallback;
}

// CardHead is the icon + title + subtitle header every settings card uses.
function CardHead({ icon, title, subtitle, aside }) {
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
function Message({ msg }) {
  if (!msg) return null;
  const icon = { success: 'checkCircle', error: 'xCircle', warning: 'alert' }[msg.type] || 'info';
  return (
    <p className={`settings-msg ${msg.type}`} role={msg.type === 'error' ? 'alert' : 'status'}>
      <Icon name={icon} size={15} />
      <span>{msg.text}</span>
    </p>
  );
}

const fmtDate = (s) => (s ? new Date(s).toLocaleString() : 'Never');

export default function Settings() {
  const { user, providers } = useAuth();
  // With auth disabled the anonymous superuser is an admin, like the
  // backend treats it.
  const isAdmin = (providers && providers.enabled === false) || (user && user.is_admin);

  return (
    <div className="page-container fade-in-up">
      <div className="page-header">
        <h1 className="page-title">Settings</h1>
        <p className="page-subtitle">Configure platform behavior</p>
      </div>

      <div className="settings-grid">
        <DownloadsCard isAdmin={isAdmin} />
        {user && user.provider === 'local' && <ChangePasswordCard />}
        {isAdmin && <AppUpdateCard />}
        {isAdmin && <YtDlpCard />}
        {isAdmin && <RegistrationCard />}
        {isAdmin && <SyncPolicyCard />}
      </div>
    </div>
  );
}

// The slider covers the usual range; a larger configured value (the server
// accepts up to 32) widens it so the current setting is never clipped.
const LIMIT_MIN = 1;
const LIMIT_MAX = 10;

function DownloadsCard({ isAdmin }) {
  const { showAlert } = useModal();
  const [limit, setLimit] = useState(2);
  const [proxy, setProxy] = useState('');
  // The values last loaded from or saved to the server: Save stays
  // disabled until the form differs from them.
  const [saved, setSaved] = useState(null);
  const [saving, setSaving] = useState(false);

  useEffect(() => {
    apiFetch('/config')
      .then((r) => r.json())
      .then((data) => {
        const loaded = { limit: data.concurrent_limit || 2, proxy: data.proxy || '' };
        setLimit(loaded.limit);
        setProxy(loaded.proxy);
        setSaved(loaded);
      })
      .catch(() => {});
  }, []);

  const save = async () => {
    setSaving(true);
    try {
      const res = await apiFetch('/config', {
        method: 'POST',
        body: JSON.stringify({ concurrent_limit: limit, proxy }),
      });
      if (res.ok) {
        setSaved({ limit, proxy });
        showAlert('Settings Saved', 'Your configuration has been updated successfully.');
      } else {
        showAlert('Error', await readError(res, 'Failed to save the configuration.'));
      }
    } catch (e) {
      showAlert('Error', e.message);
    }
    setSaving(false);
  };

  const dirty = saved !== null && (limit !== saved.limit || proxy !== saved.proxy);

  return (
    <div className="card settings-card" data-testid="downloads-card">
      <CardHead
        icon="download"
        title="Downloads"
        subtitle="How JellyIDE fetches audio from YouTube"
      />
      <div className="settings-field">
        <div className="settings-label-row">
          <span className="settings-label" id="limit-label">
            Concurrent Downloads
          </span>
          <span className="settings-value">{limit}</span>
        </div>
        <Slider
          aria-labelledby="limit-label"
          min={LIMIT_MIN}
          max={Math.max(LIMIT_MAX, limit)}
          value={limit}
          onChange={setLimit}
          disabled={!isAdmin}
          marks
        />
        <p className="settings-hint">Number of simultaneous YouTube downloads.</p>
      </div>

      <div className="settings-field-spaced">
        <label className="settings-label" htmlFor="proxy-url">
          Proxy URL <span className="settings-optional">(Optional)</span>
        </label>
        <input
          id="proxy-url"
          className="settings-input"
          type="text"
          placeholder="http://user:pass@host:port"
          value={proxy}
          onChange={(e) => setProxy(e.target.value)}
          disabled={!isAdmin}
        />
        <p className="settings-hint">Useful for bypassing regional YouTube blocks.</p>
      </div>

      {isAdmin ? (
        <button className="btn-primary settings-save" onClick={save} disabled={saving || !dirty}>
          <Icon name="save" />
          {saving ? 'Saving...' : 'Save Configuration'}
        </button>
      ) : (
        <p className="settings-hint">
          Only administrators can modify download concurrency and proxy settings.
        </p>
      )}
    </div>
  );
}

const SYNC_POLICIES = [
  {
    value: 'ask',
    label: 'Ask (default)',
    icon: 'alert',
    hint: 'Changes made outside JellyIDE are listed on the Conflicts page and nothing is overwritten.',
  },
  {
    value: 'file_wins',
    label: 'File wins',
    icon: 'music',
    hint: 'The file is the source of truth: the database follows the file tags automatically.',
  },
  {
    value: 'db_wins',
    label: 'JellyIDE wins',
    icon: 'server',
    hint: 'The database is the source of truth: file tags are rewritten to match JellyIDE.',
  },
];

// Self-contained admin card for the sync conflict policy
// (GET/PUT /admin/settings/sync).
function SyncPolicyCard() {
  const [policy, setPolicy] = useState(null);
  const [savedPolicy, setSavedPolicy] = useState(null);
  const [saving, setSaving] = useState(false);
  const [msg, setMsg] = useState(null);

  useEffect(() => {
    apiFetch('/admin/settings/sync')
      .then((r) => (r.ok ? r.json() : null))
      .then((data) => {
        if (data && data.policy) {
          setPolicy(data.policy);
          setSavedPolicy(data.policy);
        }
      })
      .catch(() => {
        // A failed load leaves the card empty rather than broken.
      });
  }, []);

  const save = async () => {
    setSaving(true);
    setMsg(null);
    try {
      const res = await apiFetch('/admin/settings/sync', {
        method: 'PUT',
        body: JSON.stringify({ policy }),
      });
      if (res.ok) {
        setSavedPolicy(policy);
        setMsg({ type: 'success', text: 'Sync policy updated.' });
      } else {
        setMsg({ type: 'error', text: await readError(res, 'Failed to update the sync policy.') });
      }
    } catch (err) {
      setMsg({ type: 'error', text: err.message });
    }
    setSaving(false);
  };

  return (
    <div className="card settings-card">
      <CardHead
        icon="gitMerge"
        title="Sync conflicts"
        subtitle="When a file was edited outside JellyIDE"
      />
      <Message msg={msg} />
      {policy !== null && (
        <>
          <RadioGroup
            aria-label="Sync conflict policy"
            name="sync_policy"
            value={policy}
            onChange={setPolicy}
            options={SYNC_POLICIES}
          />
          <button
            className="btn-primary settings-save"
            onClick={save}
            disabled={saving || policy === savedPolicy}
          >
            <Icon name="save" />
            {saving ? 'Saving...' : 'Save Sync Policy'}
          </button>
        </>
      )}
    </div>
  );
}

const REGISTRATION_MODES = [
  {
    value: 'admin_only',
    label: 'Admin only',
    icon: 'shield',
    hint: 'No self sign-up. Only admins can create accounts.',
  },
  {
    value: 'open',
    label: 'Open',
    icon: 'globe',
    hint: 'Anyone can register and sign in immediately.',
  },
  {
    value: 'approval',
    label: 'Approval',
    icon: 'userPlus',
    hint: 'Anyone can register, but new accounts stay pending until an admin approves them.',
  },
];

function RegistrationCard() {
  const [mode, setMode] = useState(null);
  const [savedMode, setSavedMode] = useState(null);
  const [saving, setSaving] = useState(false);
  const [msg, setMsg] = useState(null);

  useEffect(() => {
    apiFetch('/admin/settings')
      .then((r) => r.json())
      .then((data) => {
        if (data && data.registration_mode) {
          setMode(data.registration_mode);
          setSavedMode(data.registration_mode);
        }
      })
      .catch(() => {
        // A failed load leaves the card empty rather than broken.
      });
  }, []);

  const save = async () => {
    setSaving(true);
    setMsg(null);
    try {
      const res = await apiFetch('/admin/settings', {
        method: 'PUT',
        body: JSON.stringify({ registration_mode: mode }),
      });
      if (res.ok) {
        setSavedMode(mode);
        setMsg({ type: 'success', text: 'Registration mode updated.' });
      } else {
        setMsg({
          type: 'error',
          text: await readError(res, 'Failed to update the registration mode.'),
        });
      }
    } catch (err) {
      setMsg({ type: 'error', text: err.message });
    }
    setSaving(false);
  };

  return (
    <div className="card settings-card">
      <CardHead icon="userPlus" title="Registration" subtitle="Who can create an account" />
      <Message msg={msg} />
      {mode !== null && (
        <>
          <RadioGroup
            aria-label="Registration mode"
            name="registration_mode"
            value={mode}
            onChange={setMode}
            options={REGISTRATION_MODES}
          />
          <button
            className="btn-primary settings-save"
            onClick={save}
            disabled={saving || mode === savedMode}
          >
            <Icon name="save" />
            {saving ? 'Saving...' : 'Save Registration Mode'}
          </button>
        </>
      )}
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

// Busy states of the JellyIDE updater (selfupdate.State*).
const APP_BUSY = ['installing', 'waiting_for_downloads', 'restarting'];

// AppUpdateCard updates JellyIDE itself (GET/POST /admin/app...). While an
// update runs it polls the status; once the restarted server answers with
// the target version the page reloads to pick up the new frontend.
function AppUpdateCard() {
  const { showConfirm } = useModal();
  const [st, setSt] = useState(null);
  const [loadError, setLoadError] = useState(false);
  const [checking, setChecking] = useState(false);
  const [force, setForce] = useState(false);
  const [msg, setMsg] = useState(null);
  const [notesOpen, setNotesOpen] = useState(false);
  // waitingFor is the version the server should come back as after a
  // restart ('' = the image version on rollback).
  const [waitingFor, setWaitingFor] = useState(null);
  const startVersion = useRef(null);

  const load = useCallback(async () => {
    try {
      const res = await apiFetch('/admin/app');
      if (!res.ok) {
        setLoadError(true);
        return null;
      }
      const json = await res.json();
      setSt(json);
      setLoadError(false);
      if (startVersion.current === null) startVersion.current = json.version;
      return json;
    } catch (_) {
      return null; // the server is restarting
    }
  }, []);

  useEffect(() => {
    load();
  }, [load]);

  const busy = (st && APP_BUSY.includes(st.state)) || waitingFor !== null;

  useEffect(() => {
    if (!busy) return undefined;
    const t = setInterval(async () => {
      const json = await load();
      if (!json) return;
      if (json.state === 'failed') {
        setWaitingFor(null);
        setMsg({ type: 'error', text: json.message || 'The update failed.' });
        return;
      }
      if (waitingFor !== null && json.version !== startVersion.current) {
        setWaitingFor(null);
        setMsg({ type: 'success', text: `JellyIDE ${json.version} is running. Reloading…` });
        setTimeout(() => window.location.reload(), 1200);
      }
    }, 2000);
    return () => clearInterval(t);
  }, [busy, load, waitingFor]);

  const check = async () => {
    setChecking(true);
    setMsg(null);
    try {
      const res = await apiFetch('/admin/app/check', { method: 'POST' });
      if (res.ok) {
        const json = await res.json();
        setSt(json);
        if (json.last_error) setMsg({ type: 'error', text: json.last_error });
        else if (json.update_available)
          setMsg({ type: 'success', text: `Update available: ${json.latest_version}` });
        else setMsg({ type: 'success', text: 'JellyIDE is up to date.' });
      } else {
        setMsg({ type: 'error', text: await readError(res, 'Failed to check for updates.') });
      }
    } catch (err) {
      setMsg({ type: 'error', text: err.message });
    }
    setChecking(false);
  };

  const update = async () => {
    const target = st && st.latest_version ? st.latest_version : 'the latest release';
    const ok = await showConfirm(
      'Update JellyIDE?',
      `JellyIDE will download ${target}, wait for running downloads to finish and restart. The page reloads when it is back.`,
    );
    if (!ok) return;
    setMsg(null);
    try {
      const res = await apiFetch('/admin/app/update', {
        method: 'POST',
        body: JSON.stringify({ force }),
      });
      if (res.status === 202) {
        const json = await res.json();
        setSt(json);
        setWaitingFor(json.target_version || '');
      } else {
        setMsg({ type: 'error', text: await readError(res, 'Failed to start the update.') });
      }
    } catch (err) {
      setMsg({ type: 'error', text: err.message });
    }
  };

  const rollback = async () => {
    const ok = await showConfirm(
      'Roll back JellyIDE?',
      `JellyIDE will restart into the version shipped with the container image (${st.image_version}).`,
    );
    if (!ok) return;
    setMsg(null);
    try {
      const res = await apiFetch('/admin/app/rollback', { method: 'POST' });
      if (res.status === 202) {
        setSt(await res.json());
        setWaitingFor('');
      } else {
        setMsg({ type: 'error', text: await readError(res, 'Failed to roll back.') });
      }
    } catch (err) {
      setMsg({ type: 'error', text: err.message });
    }
  };

  if (!st) {
    return (
      <div className="card settings-card settings-wide" data-testid="app-update-card">
        <CardHead icon="package" title="JellyIDE" subtitle="Application updates" />
        <p className="settings-hint">
          {loadError ? 'Update status is unavailable.' : 'Loading update status...'}
        </p>
      </div>
    );
  }

  const progress = busy ? st.message || 'Working…' : null;

  return (
    <div className="card settings-card settings-wide" data-testid="app-update-card">
      <CardHead
        icon="package"
        title="JellyIDE"
        subtitle="Application updates from GitHub releases"
        aside={
          st.update_available ? (
            <span className="pill pill-accent">
              <Icon name="arrowUpCircle" size={13} />
              Update available
            </span>
          ) : (
            st.latest_version && (
              <span className="pill pill-success">
                <Icon name="check" size={13} />
                Up to date
              </span>
            )
          )
        }
      />

      {progress && (
        <div className="update-progress" role="status">
          <span className="spinner" aria-hidden="true" />
          {progress}
        </div>
      )}
      <Message msg={msg} />
      {!st.supported && <Message msg={{ type: 'warning', text: st.unsupported_reason }} />}

      <div className="version-panel">
        <div className="version-stat">
          <div className="version-stat-label">
            <Icon name="server" size={12} />
            Running
          </div>
          <div className="version-stat-value">{st.version}</div>
          <div className="version-stat-sub">
            {st.running_update ? `Installed update · image ${st.image_version}` : 'Image version'}
          </div>
        </div>
        <div className="version-stat">
          <div className="version-stat-label">
            <Icon name="sparkles" size={12} />
            Latest release
          </div>
          <div className="version-stat-value">{st.latest_version || 'Unknown'}</div>
          <div className="version-stat-sub">
            {st.published_at ? new Date(st.published_at).toLocaleDateString() : st.platform}
          </div>
        </div>
        <div className="version-stat">
          <div className="version-stat-label">
            <Icon name="clock" size={12} />
            Last check
          </div>
          <div className="version-stat-value plain">{fmtDate(st.last_check)}</div>
          {st.last_error && <div className="version-stat-sub">{st.last_error}</div>}
        </div>
      </div>

      {st.release_notes && (
        <div className="release-notes">
          <button
            type="button"
            className="btn-secondary"
            aria-expanded={notesOpen}
            onClick={() => setNotesOpen((v) => !v)}
          >
            <Icon name={notesOpen ? 'chevronDown' : 'chevronRight'} />
            Release notes
          </button>
          {st.release_url && (
            <a
              className="release-link"
              href={st.release_url}
              target="_blank"
              rel="noopener noreferrer"
            >
              <Icon name="externalLink" size={14} /> View on GitHub
            </a>
          )}
          {notesOpen && <pre>{st.release_notes}</pre>}
        </div>
      )}

      <div className="settings-actions">
        <button className="btn-secondary" onClick={check} disabled={checking || busy}>
          <Icon name="refresh" />
          {checking ? 'Checking...' : 'Check for updates'}
        </button>
        <button
          className="btn-primary"
          onClick={update}
          disabled={!st.supported || busy || (!force && !st.update_available)}
        >
          <Icon name="arrowUpCircle" />
          {busy ? 'Updating...' : 'Update JellyIDE'}
        </button>
        <button
          className="btn-secondary"
          onClick={rollback}
          disabled={!st.can_rollback || busy}
          title={`Back to the image version ${st.image_version}`}
        >
          <Icon name="rotateCcw" />
          Roll back
        </button>
        <Checkbox
          checked={force}
          onChange={setForce}
          label="Reinstall latest"
          disabled={!st.supported || busy}
        />
      </div>
      <p className="settings-hint">
        Updates are kept in the data volume and survive container restarts. Pulling a newer image
        always takes precedence.
      </p>
    </div>
  );
}

const YTDLP_INTERVAL_OPTIONS = [
  { value: 6, label: '6 hours' },
  { value: 12, label: '12 hours' },
  { value: 24, label: '24 hours (1 day)' },
  { value: 72, label: '3 days' },
  { value: 168, label: '7 days (1 week)' },
];

const YTDLP_CHANNELS = [
  { value: 'stable', label: 'Stable', hint: 'Tested releases' },
  { value: 'nightly', label: 'Nightly', hint: 'Daily fixes, may be unstable' },
];

function YtDlpCard() {
  const { showAlert, showConfirm } = useModal();
  const [data, setData] = useState(null);
  const [loading, setLoading] = useState(true);
  const [checking, setChecking] = useState(false);
  const [updating, setUpdating] = useState(false);
  const [rollingBack, setRollingBack] = useState(false);
  const [savingSettings, setSavingSettings] = useState(false);
  const [force, setForce] = useState(false);
  const [msg, setMsg] = useState(null);

  const [autoUpdate, setAutoUpdate] = useState(true);
  const [intervalHours, setIntervalHours] = useState(24);
  const [channel, setChannel] = useState('stable');

  const loadStatus = async () => {
    try {
      const res = await apiFetch('/admin/ytdlp');
      if (res.ok) {
        const json = await res.json();
        setData(json);
        setAutoUpdate(json.auto_update ?? true);
        setIntervalHours(json.interval_hours ?? 24);
        setChannel(json.channel || 'stable');
        setUpdating(Boolean(json.updating));
      }
    } catch (err) {
      // quiet load error
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    loadStatus();
  }, []);

  useEffect(() => {
    if (!updating) return undefined;
    const interval = setInterval(async () => {
      try {
        const res = await apiFetch('/admin/ytdlp');
        if (res.ok) {
          const json = await res.json();
          setData(json);
          if (!json.updating) {
            setUpdating(false);
            setMsg({ type: 'success', text: 'yt-dlp update finished.' });
          }
        }
      } catch (e) {
        // ignore polling error
      }
    }, 2000);
    return () => clearInterval(interval);
  }, [updating]);

  const handleCheck = async () => {
    setChecking(true);
    setMsg(null);
    try {
      const res = await apiFetch('/admin/ytdlp/check', { method: 'POST' });
      if (res.ok) {
        const json = await res.json();
        setData(json);
        if (json.update_available) {
          setMsg({ type: 'success', text: `Update available: ${json.latest_version}` });
        } else {
          setMsg({ type: 'success', text: 'yt-dlp is up to date.' });
        }
      } else {
        setMsg({ type: 'error', text: await readError(res, 'Failed to check for updates.') });
      }
    } catch (err) {
      setMsg({ type: 'error', text: err.message });
    }
    setChecking(false);
  };

  const handleUpdate = async () => {
    setUpdating(true);
    setMsg(null);
    try {
      const res = await apiFetch('/admin/ytdlp/update', {
        method: 'POST',
        body: JSON.stringify({ force }),
      });
      if (res.ok || res.status === 202) {
        setMsg({ type: 'success', text: 'Update job started...' });
        loadStatus();
      } else if (res.status === 409) {
        setMsg({
          type: 'error',
          text: await readError(res, 'Already up to date or update in progress.'),
        });
        setUpdating(false);
      } else {
        setMsg({ type: 'error', text: await readError(res, 'Failed to start update.') });
        setUpdating(false);
      }
    } catch (err) {
      setMsg({ type: 'error', text: err.message });
      setUpdating(false);
    }
  };

  const handleRollback = async () => {
    const confirmed = await showConfirm(
      'Roll back yt-dlp?',
      'Do you want to restore the previous yt-dlp binary? This will undo the latest update.',
    );
    if (!confirmed) return;

    setRollingBack(true);
    setMsg(null);
    try {
      const res = await apiFetch('/admin/ytdlp/rollback', { method: 'POST' });
      if (res.ok) {
        const json = await res.json();
        setData(json);
        showAlert('Rollback Successful', 'yt-dlp restored to the previous binary.');
      } else {
        showAlert('Rollback Failed', await readError(res, 'Failed to roll back.'));
      }
    } catch (err) {
      showAlert('Rollback Error', err.message);
    }
    setRollingBack(false);
  };

  // Save stays disabled until the form differs from the server's settings.
  const settingsDirty =
    !!data &&
    (autoUpdate !== (data.auto_update ?? true) ||
      Number(intervalHours) !== (data.interval_hours ?? 24) ||
      channel !== (data.channel || 'stable'));

  const handleSaveSettings = async () => {
    setSavingSettings(true);
    setMsg(null);
    try {
      const res = await apiFetch('/admin/ytdlp/settings', {
        method: 'PUT',
        body: JSON.stringify({
          auto_update: autoUpdate,
          interval_hours: Number(intervalHours),
          channel,
        }),
      });
      if (res.ok) {
        const json = await res.json();
        setData(json);
        setMsg({ type: 'success', text: 'yt-dlp settings saved.' });
      } else {
        setMsg({ type: 'error', text: await readError(res, 'Failed to save settings.') });
      }
    } catch (err) {
      setMsg({ type: 'error', text: err.message });
    }
    setSavingSettings(false);
  };

  if (loading && !data) {
    return (
      <div className="card settings-card settings-wide">
        <CardHead icon="download" title="yt-dlp" subtitle="The downloader behind every job" />
        <p className="settings-hint">Loading yt-dlp status...</p>
      </div>
    );
  }

  const isUpToDate = data && !data.update_available;
  const updateDisabled = updating || (!force && isUpToDate);

  return (
    <div className="card settings-card settings-wide" data-testid="ytdlp-card">
      <CardHead
        icon="server"
        title="yt-dlp Version"
        subtitle="The downloader behind every job"
        aside={
          data &&
          (data.update_available ? (
            <span className="pill pill-accent">
              <Icon name="arrowUpCircle" size={13} />
              Update available
            </span>
          ) : (
            <span className="pill pill-success">
              <Icon name="check" size={13} />
              Up to date
            </span>
          ))
        }
      />

      <Message msg={msg} />

      {data && (
        <div className="version-panel">
          <div className="version-stat">
            <div className="version-stat-label">
              <Icon name="server" size={12} />
              Installed Version
            </div>
            <div className="version-stat-value">{data.version || 'None'}</div>
            <div className="version-stat-sub">
              {data.managed ? 'Managed' : 'System'} ({data.path})
            </div>
          </div>
          <div className="version-stat">
            <div className="version-stat-label">
              <Icon name="sparkles" size={12} />
              Latest Version
            </div>
            <div className="version-stat-value">{data.latest_version || 'Unknown'}</div>
            <div className="version-stat-sub">Channel: {data.channel}</div>
          </div>
          <div className="version-stat">
            <div className="version-stat-label">
              <Icon name="clock" size={12} />
              Last Check
            </div>
            <div className="version-stat-value plain">{fmtDate(data.last_check)}</div>
            {data.last_result && <div className="version-stat-sub">{data.last_result}</div>}
          </div>
        </div>
      )}

      <div className="settings-actions">
        <button className="btn-secondary" onClick={handleCheck} disabled={checking || updating}>
          <Icon name="refresh" />
          {checking ? 'Checking...' : 'Check for updates'}
        </button>

        <button className="btn-primary" onClick={handleUpdate} disabled={updateDisabled}>
          <Icon name="arrowUpCircle" />
          {updating ? 'Updating...' : 'Update now'}
        </button>

        <button
          className="btn-secondary"
          onClick={handleRollback}
          disabled={!data || !data.has_rollback || rollingBack || updating}
        >
          <Icon name="rotateCcw" />
          {rollingBack ? 'Rolling back...' : 'Roll back'}
        </button>

        <Checkbox checked={force} onChange={setForce} label="Force reinstall" />
      </div>

      <div className="settings-divider" />
      <h3 className="settings-subheading">
        <Icon name="calendar" size={15} />
        Auto-update
      </h3>
      <div className="settings-field">
        <Switch
          checked={autoUpdate}
          onChange={setAutoUpdate}
          label="Enable auto-update"
          hint="Check for new releases in the background and install them."
        />
      </div>

      <div className="settings-row">
        <div className="settings-field">
          <span className="settings-label" id="ytdlp-interval-label">
            Update Interval
          </span>
          <Select
            aria-labelledby="ytdlp-interval-label"
            value={intervalHours}
            onChange={(v) => setIntervalHours(Number(v))}
            options={YTDLP_INTERVAL_OPTIONS}
            disabled={!autoUpdate}
          />
        </div>

        <div className="settings-field">
          <span className="settings-label" id="ytdlp-channel-label">
            Channel
          </span>
          <Select
            aria-labelledby="ytdlp-channel-label"
            value={channel}
            onChange={setChannel}
            options={YTDLP_CHANNELS}
          />
        </div>
      </div>

      {channel === 'nightly' && (
        <Message
          msg={{
            type: 'warning',
            text: 'Warning: Nightly builds receive daily fixes but may be unstable.',
          }}
        />
      )}

      <button
        className="btn-primary settings-save"
        onClick={handleSaveSettings}
        disabled={savingSettings || !settingsDirty}
      >
        <Icon name="save" />
        {savingSettings ? 'Saving...' : 'Save Settings'}
      </button>
    </div>
  );
}
