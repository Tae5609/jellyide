import React from 'react';
import { NavLink } from 'react-router-dom';

// Tab bar shared by the admin pages: Platform settings and Users.
export default function AdminTabs() {
  const cls = ({ isActive }) => `admin-tab ${isActive ? 'active' : ''}`;
  return (
    <nav className="admin-tabs" aria-label="Administration sections">
      <NavLink to="/admin" end className={cls}>
        Platform
      </NavLink>
      <NavLink to="/admin/users" className={cls}>
        Users
      </NavLink>
    </nav>
  );
}
