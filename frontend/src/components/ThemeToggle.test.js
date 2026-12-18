import React from 'react';
import { render, screen, fireEvent } from '@testing-library/react';
import ThemeToggle from './ThemeToggle';

function mockSystem(light) {
  window.matchMedia = jest.fn().mockImplementation((q) => ({
    matches: light && q.includes('light'),
    media: q,
    addEventListener: jest.fn(),
    removeEventListener: jest.fn(),
  }));
}

describe('ThemeToggle', () => {
  beforeEach(() => {
    window.localStorage.clear();
    delete document.documentElement.dataset.theme;
  });

  it('follows the system theme by default', () => {
    mockSystem(true);
    render(<ThemeToggle />);
    expect(document.documentElement.dataset.theme).toBe('light');
    expect(screen.getByRole('button', { name: /switch to dark theme/i })).toBeInTheDocument();
  });

  it('switches and remembers, then returns to system', () => {
    mockSystem(false);
    render(<ThemeToggle />);
    expect(document.documentElement.dataset.theme).toBe('dark');

    fireEvent.click(screen.getByRole('button'));
    expect(document.documentElement.dataset.theme).toBe('light');
    expect(window.localStorage.getItem('jellyide.theme')).toBe('light');

    fireEvent.click(screen.getByRole('button'));
    expect(document.documentElement.dataset.theme).toBe('dark');
    // Back on the system's theme: preference resets to follow the OS.
    expect(window.localStorage.getItem('jellyide.theme')).toBeNull();
  });
});
