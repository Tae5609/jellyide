import React, { useEffect, useState } from 'react';
import { NavLink, useLocation } from 'react-router-dom';
import { useAuth } from '../auth/AuthContext';
import { apiFetch } from '../api';
import { Icon } from './ui';

const IconAdmin = () => <Icon name="settings" size={18} />;

// Sidebar link to the admin-only Administration area, with a badge showing how many
// accounts are waiting for approval. The count is refetched whenever the
// visible route changes.
export default function UsersNavLink({ onClick }) {
  const { user, providers } = useAuth();
  const location = useLocation();
  const [pending, setPending] = useState(0);

  // Auth disabled means the anonymous superuser, like the backend treats
  // it; otherwise the signed-in user must be an admin.
  const isAdmin = (providers && providers.enabled === false) || (user && user.is_admin);

  useEffect(() => {
    if (!isAdmin) return undefined;
    let cancelled = false;
    (async () => {
      try {
        const res = await apiFetch('/admin/users');
        if (!res.ok || cancelled) return;
        const users = await res.json();
        if (!cancelled) {
          setPending(users.filter((u) => u.status === 'pending').length);
        }
      } catch (err) {
        // Keep the last count (or 0) on a failed refresh.
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [isAdmin, location.pathname]);

  if (!isAdmin) return null;

  return (
    <NavLink
      to="/admin"
      title="Administration"
      onClick={onClick}
      className={({ isActive }) => `nav-item ${isActive ? 'active' : ''}`}
    >
      <IconAdmin /> <span className="nav-label">Administration</span>
      {pending > 0 && <span className="nav-badge">{pending}</span>}
    </NavLink>
  );
}
