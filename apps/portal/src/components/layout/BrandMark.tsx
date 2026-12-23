import React from 'react';

// The product's mark, drawn the same as the browser tab icon
// (public/favicon.svg). It sits beside the product name, which already says
// what it is, so screen readers skip it.
export function BrandMark(): React.ReactElement {
  return (
    <svg
      className="brand-mark"
      data-testid="brand-mark"
      xmlns="http://www.w3.org/2000/svg"
      viewBox="0 0 32 32"
      width="24"
      height="24"
      fill="none"
      aria-hidden="true"
      focusable="false"
    >
      <rect width="32" height="32" rx="6" fill="#1d4ed8" />
      <path d="M9 24V9h15M9 16h11" stroke="#fff" strokeWidth="3" />
      <circle cx="24" cy="9" r="2.5" fill="#fff" />
      <circle cx="20" cy="16" r="2.5" fill="#fff" />
    </svg>
  );
}
