import React, { useEffect, useRef, useState } from 'react';

interface TableRegionProps {
  // What the table lists, in the chosen language. A screen reader names the
  // table with it, and names the scrolling region with it when there is one.
  label: string;
  testId?: string;
  // The table's classes; a table that needs more than the shared look passes
  // them together with data-table.
  className?: string;
  style?: React.CSSProperties;
  children: React.ReactNode;
}

// True while the box's content is wider than the box, so it scrolls sideways.
function useScrollsSideways(ref: React.RefObject<HTMLElement>): boolean {
  const [scrolls, setScrolls] = useState(false);
  useEffect(() => {
    const box = ref.current;
    if (!box) return undefined;
    const measure = (): void => setScrolls(box.scrollWidth > box.clientWidth);
    measure();
    if (typeof ResizeObserver === 'undefined') return undefined;
    const observer = new ResizeObserver(measure);
    observer.observe(box);
    if (box.firstElementChild) observer.observe(box.firstElementChild);
    return () => observer.disconnect();
  }, [ref]);
  return scrolls;
}

// A data table inside its sideways-scrolling box. The table always carries its
// name. When the table is wider than the screen, the box becomes a named region
// that takes keyboard focus, so a reader without a mouse can reach it and scroll
// it with the arrow keys; a table that fits adds no extra stop to the Tab order.
export function TableRegion({
  label,
  testId,
  className = 'data-table',
  style,
  children,
}: TableRegionProps): React.ReactElement {
  const box = useRef<HTMLDivElement>(null);
  const scrolls = useScrollsSideways(box);
  return (
    <div
      ref={box}
      className="table-wrapper"
      style={style}
      role={scrolls ? 'region' : undefined}
      aria-label={scrolls ? label : undefined}
      tabIndex={scrolls ? 0 : undefined}
    >
      <table className={className} aria-label={label} data-testid={testId}>
        {children}
      </table>
    </div>
  );
}
