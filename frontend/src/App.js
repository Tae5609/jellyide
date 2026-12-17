import React, { useState, useEffect, useRef, useCallback } from 'react';
import {
  BrowserRouter as Router,
  Routes,
  Route,
  NavLink,
  Navigate,
  useLocation,
  useNavigate,
} from 'react-router-dom';
import { AuthProvider, useAuth } from './auth/AuthContext';
import { apiFetch } from './api';
import Downloads from './pages/Downloads';
import Library from './pages/Library';
import Metadata from './pages/metadata/MetadataPage';
import Jobs from './pages/Jobs';
import Administration from './pages/Administration';
import Profile from './pages/Profile';
import SyncPage from './pages/SyncPage';
import Login from './pages/Login';
import Register from './pages/Register';
import Users from './pages/Users';
import UsersNavLink from './components/UsersNavLink';
import Logo from './components/Logo';
import { Icon } from './components/ui';
import { useDocumentTitle } from './components/a11y';
import Setup from './pages/Setup';

const IconDownload = () => <Icon name="download" size={18} />;
const IconLibrary = () => <Icon name="library" size={18} />;
const IconJobs = () => <Icon name="clock" size={18} />;
const IconProfile = () => <Icon name="user" size={18} />;
const IconSync = () => <Icon name="alert" size={18} />;
const IconMenu = () => <Icon name="menu" size={22} />;
const getPageTitle = (pathname) => {
  if (pathname === '/downloads') return 'Downloads';
  if (pathname === '/jobs') return 'Jobs';
  if (pathname === '/sync') return 'Conflicts';
  if (pathname === '/profile') return 'Profile';
  if (pathname === '/admin/users') return 'Users';
  if (pathname.startsWith('/admin')) return 'Administration';
  if (pathname.startsWith('/library')) return 'Library';
  return 'JellyIDE';
};

// SyncBadge polls /sync/summary and shows a count on the Conflicts nav
// item while there is anything to look at (open conflicts or missing
// tracks). Failures are silent: the badge is a convenience, not data.
function SyncBadge() {
  const [count, setCount] = useState(0);
  const load = useCallback(() => {
    apiFetch('/sync/summary')
      .then((r) => (r.ok ? r.json() : null))
      .then((d) => {
        if (d) setCount((d.open_conflicts || 0) + (d.missing_tracks || 0));
      })
      .catch(() => {});
  }, []);
  useEffect(() => {
    load();
    const t = setInterval(load, 30000);
    return () => clearInterval(t);
  }, [load]);
  return count > 0 ? <span className="nav-badge">{count}</span> : null;
}

// Guard for protected pages: shows a loader while the session is being
// loaded, skips the check entirely when auth is disabled, and redirects
// to /login (remembering where the user was going) when there is no
// session.
function Guarded({ children }) {
  const { user, providers, loading } = useAuth();
  const location = useLocation();

  if (loading) {
    return (
      <div className="auth-loader">
        <span className="spinner" aria-hidden="true" />
        <span>Loading…</span>
      </div>
    );
  }
  // If setup is required, all protected routes redirect to /setup.
  if (providers && providers.setup_required) {
    return <Navigate to="/setup" replace />;
  }
  if (!providers || providers.enabled === false) return children;
  if (!user) {
    return <Navigate to="/login" state={{ from: location.pathname }} replace />;
  }
  return children;
}

// Public login route: already-logged-in users go straight to Downloads.
function LoginRoute() {
  const { user, loading } = useAuth();
  if (!loading && user) return <Navigate to="/downloads" replace />;
  return <Login />;
}

// Public registration route: already-logged-in users go straight to
// Downloads; Register itself bounces to /login when self sign-up is off.
function RegisterRoute() {
  const { user, loading } = useAuth();
  if (!loading && user) return <Navigate to="/downloads" replace />;
  return <Register />;
}

// Admin-only route guard: with auth enabled the user must be an admin,
// otherwise they are sent to Downloads. With auth disabled the anonymous
// superuser is treated as admin, like the backend does.
function AdminGuard({ children }) {
  const { user, providers, loading } = useAuth();
  const location = useLocation();

  if (loading) {
    return (
      <div className="auth-loader">
        <span className="spinner" aria-hidden="true" />
        <span>Loading…</span>
      </div>
    );
  }
  if (!providers || providers.enabled === false) return children;
  if (!user) {
    return <Navigate to="/login" state={{ from: location.pathname }} replace />;
  }
  if (!user.is_admin) return <Navigate to="/downloads" replace />;
  return children;
}

// Global "g then <key>" navigation (downloads / library / jobs / profile / admin).
// Ignored while typing in a field; the second key must follow within a
// second.
function useGlobalGoto() {
  const navigate = useNavigate();
  const pendingRef = useRef(false);
  const timerRef = useRef(null);

  useEffect(() => {
    const isTyping = (t) =>
      Boolean(
        t &&
        (t.tagName === 'INPUT' ||
          t.tagName === 'TEXTAREA' ||
          t.tagName === 'SELECT' ||
          t.isContentEditable),
      );
    const onKey = (e) => {
      if (e.ctrlKey || e.metaKey || e.altKey) return;
      if (isTyping(e.target)) return;
      const key = e.key.toLowerCase();
      if (pendingRef.current) {
        pendingRef.current = false;
        if (timerRef.current) clearTimeout(timerRef.current);
        const targets = { d: '/downloads', l: '/library', j: '/jobs', p: '/profile', a: '/admin' };
        if (targets[key]) navigate(targets[key]);
        return;
      }
      if (key === 'g') {
        pendingRef.current = true;
        timerRef.current = setTimeout(() => {
          pendingRef.current = false;
        }, 1000);
      }
    };
    window.addEventListener('keydown', onKey);
    return () => {
      window.removeEventListener('keydown', onKey);
      if (timerRef.current) clearTimeout(timerRef.current);
    };
  }, [navigate]);
}

function Shell() {
  const [drawerOpen, setDrawerOpen] = useState(false);
  const location = useLocation();
  useDocumentTitle(getPageTitle(location.pathname));
  const { user, providers, logout } = useAuth();
  useGlobalGoto();

  const showUser = Boolean(user) && Boolean(providers) && providers.enabled !== false;

  // Close the drawer on navigation
  useEffect(() => {
    setDrawerOpen(false);
  }, [location.pathname]);

  // Close the drawer on Escape
  useEffect(() => {
    const handleKeyDown = (e) => {
      if (e.key === 'Escape') setDrawerOpen(false);
    };
    window.addEventListener('keydown', handleKeyDown);
    return () => window.removeEventListener('keydown', handleKeyDown);
  }, []);

  return (
    <div className="app-container">
      <a className="skip-link" href="#main-content">
        Skip to main content
      </a>
      <header className="mobile-topbar">
        <button
          type="button"
          className="menu-btn"
          aria-label="Open menu"
          onClick={() => setDrawerOpen(true)}
        >
          <IconMenu />
        </button>
        <div className="topbar-logo">
          <Logo />
          JellyIDE
        </div>
        <div className="topbar-title">{getPageTitle(location.pathname)}</div>
      </header>

      <aside className={`sidebar ${drawerOpen ? 'open' : ''}`}>
        <div className="sidebar-logo">
          <Logo />
          <span className="logo-text">JellyIDE</span>
        </div>
        <nav className="sidebar-nav">
          <NavLink
            to="/downloads"
            title="Downloads"
            onClick={() => setDrawerOpen(false)}
            className={({ isActive }) => `nav-item ${isActive ? 'active' : ''}`}
          >
            <IconDownload /> <span className="nav-label">Downloads</span>
          </NavLink>
          <NavLink
            to="/library"
            title="Library"
            onClick={() => setDrawerOpen(false)}
            className={({ isActive }) => `nav-item ${isActive ? 'active' : ''}`}
          >
            <IconLibrary /> <span className="nav-label">Library</span>
          </NavLink>
          <NavLink
            to="/jobs"
            title="Jobs"
            onClick={() => setDrawerOpen(false)}
            className={({ isActive }) => `nav-item ${isActive ? 'active' : ''}`}
          >
            <IconJobs /> <span className="nav-label">Jobs</span>
          </NavLink>
          <NavLink
            to="/sync"
            title="Conflicts"
            onClick={() => setDrawerOpen(false)}
            className={({ isActive }) => `nav-item ${isActive ? 'active' : ''}`}
          >
            <IconSync /> <span className="nav-label">Conflicts</span> <SyncBadge />
          </NavLink>
          <UsersNavLink onClick={() => setDrawerOpen(false)} />
        </nav>

        <div className="sidebar-footer">
          <hr className="sidebar-divider" />
          {showUser && (
            <div className="sidebar-user">
              <div className="sidebar-user-row">
                <span className="sidebar-avatar" aria-hidden="true">
                  {(user.display_name || user.username || '?').charAt(0).toUpperCase()}
                </span>
                <div className="sidebar-user-name" title={user.username}>
                  {user.display_name || user.username}
                </div>
              </div>
              <button
                type="button"
                className="btn-secondary sidebar-logout"
                title="Logout"
                onClick={() => logout()}
              >
                <Icon name="logout" size={16} />
                <span className="nav-label">Logout</span>
              </button>
            </div>
          )}
          <NavLink
            to="/profile"
            title="Profile"
            onClick={() => setDrawerOpen(false)}
            className={({ isActive }) => `nav-item ${isActive ? 'active' : ''}`}
          >
            <IconProfile /> <span className="nav-label">Profile</span>
          </NavLink>
        </div>
      </aside>

      {drawerOpen && (
        <div className="sidebar-backdrop" onClick={() => setDrawerOpen(false)} aria-hidden="true" />
      )}

      <main className="main-content" id="main-content" tabIndex={-1}>
        <Routes>
          <Route path="/" element={<Navigate to="/downloads" replace />} />
          <Route path="/downloads" element={<Downloads />} />
          <Route path="/library" element={<Library />} />
          <Route path="/library/:artistId" element={<Library />} />
          <Route path="/library/:artistId/:albumId" element={<Metadata />} />
          <Route path="/jobs" element={<Jobs />} />
          <Route path="/sync" element={<SyncPage />} />
          <Route
            path="/admin"
            element={
              <AdminGuard>
                <Administration />
              </AdminGuard>
            }
          />
          <Route
            path="/admin/users"
            element={
              <AdminGuard>
                <Users />
              </AdminGuard>
            }
          />
          <Route path="/profile" element={<Profile />} />
          <Route path="/settings" element={<Navigate to="/profile" replace />} />
        </Routes>
      </main>
    </div>
  );
}

// PublicPage wraps the signed-out pages in the main landmark and names
// the browser tab after them.
function PublicPage({ title, children }) {
  useDocumentTitle(title);
  return (
    <main id="main-content" tabIndex={-1}>
      {children}
    </main>
  );
}

function AppRoutes() {
  return (
    <Routes>
      <Route
        path="/login"
        element={
          <PublicPage title="Sign in">
            <LoginRoute />
          </PublicPage>
        }
      />
      <Route
        path="/register"
        element={
          <PublicPage title="Create account">
            <RegisterRoute />
          </PublicPage>
        }
      />
      <Route
        path="/setup"
        element={
          <PublicPage title="First-run setup">
            <Setup />
          </PublicPage>
        }
      />
      <Route
        path="/*"
        element={
          <Guarded>
            <Shell />
          </Guarded>
        }
      />
    </Routes>
  );
}

function App() {
  return (
    <Router>
      <AuthProvider>
        <AppRoutes />
      </AuthProvider>
    </Router>
  );
}

export default App;
