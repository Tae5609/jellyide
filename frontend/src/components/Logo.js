import React from 'react';

// App icon for the topbar, sidebar, and auth pages. The asset lives in
// frontend/public and is served at /logo.png (the same file index.html
// uses as its favicon). It is shown whole: no rounding or clipping.
export default function Logo() {
  return <img src="/logo.png" alt="" className="app-logo" />;
}
