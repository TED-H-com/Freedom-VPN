// Types for home-icons.mjs, which vite.config.ts imports.
export type HomeIconShape = 'rounded' | 'square' | 'maskable';

export interface HomeIcon {
  fileName: string;
  size: number;
  shape: HomeIconShape;
  purpose: 'any' | 'maskable' | 'apple';
}

export const HOME_ICONS: readonly HomeIcon[];

export function drawHomeIcon(
  svg: string,
  icon: Pick<HomeIcon, 'size' | 'shape'>,
): Uint8Array;
