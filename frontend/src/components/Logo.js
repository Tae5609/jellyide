import React from 'react';

// App mark: a play triangle with a note, drawn inline so it has no
// background box on any surface. public/logo.svg is the same drawing
// (favicon); public/logo.png is the raster fallback.
export default function Logo({ size }) {
  return (
    <svg
      className="app-logo"
      viewBox="125 108 880 880"
      role="img"
      aria-label="JellyIDE"
      width={size}
      height={size}
    >
      <path
        d="M285 155 L845 548 L285 942 Z"
        fill="#8a2be2"
        stroke="#8a2be2"
        strokeWidth="50"
        strokeLinejoin="round"
      />
      <path d="M495 374 L628 405 L628 467 L528 442 L528 673 L495 673 Z" fill="#fff" />
      <circle cx="453" cy="673" r="75" fill="#fff" />
    </svg>
  );
}
