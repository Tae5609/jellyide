import React from 'react';

// App icon for the topbar, sidebar, and auth pages. The assets live in
// frontend/public: /logo.png (white brackets, also the favicon) for dark
// themes and /logo-light.png (dark brackets) for light ones. CSS shows
// the one that fits the active theme. It is shown whole: no rounding or
// clipping.
export default function Logo() {
  return (
    <>
      <img src="/logo.png" alt="" className="app-logo app-logo-dark" />
      <img src="/logo-light.png" alt="" className="app-logo app-logo-light" />
    </>
  );
}
