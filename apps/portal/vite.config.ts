import fs from 'node:fs';
import type { IncomingMessage, ServerResponse } from 'node:http';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { defineConfig } from 'vitest/config';
import react from '@vitejs/plugin-react';
import type { Plugin, ViteDevServer } from 'vite';
import { HOME_ICONS, drawHomeIcon } from './home-icons.mjs';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const repoRoot = path.resolve(__dirname, '../..');
const MOCK_WORKER_FILE = 'mockServiceWorker.js';

// Only the dev server registers the mock service worker (src/main.tsx skips
// it in a build), so a build leaves the copy from public/ out. A worker left
// on the site could answer the portal's requests itself if anything ever
// registered it.
function noMockWorkerInBuild(): Plugin {
  return {
    name: 'fvpn-no-mock-worker-in-build',
    apply: 'build',
    writeBundle(output) {
      if (output.dir) {
        fs.rmSync(path.join(output.dir, MOCK_WORKER_FILE), { force: true });
      }
    },
  };
}

// The home-screen icons that public/manifest.webmanifest and index.html name
// are drawn from the product mark (public/favicon.svg) by home-icons.mjs, so
// the repository keeps the one drawing and no image files. A build writes
// them beside index.html; the dev server draws them when asked.
function homeScreenIcons(): Plugin {
  const mark = () =>
    fs.readFileSync(path.join(__dirname, 'public', 'favicon.svg'), 'utf8');
  return {
    name: 'fvpn-home-screen-icons',
    generateBundle() {
      for (const icon of HOME_ICONS) {
        this.emitFile({
          type: 'asset',
          fileName: icon.fileName,
          source: drawHomeIcon(mark(), icon),
        });
      }
    },
    configureServer(server: ViteDevServer) {
      server.middlewares.use(
        (req: IncomingMessage, res: ServerResponse, next: () => void) => {
          const asked = (req.url ?? '').split('?')[0];
          const icon = HOME_ICONS.find((i) => asked === `/${i.fileName}`);
          if (!icon) {
            next();
            return;
          }
          res.setHeader('Content-Type', 'image/png');
          res.end(drawHomeIcon(mark(), icon));
        },
      );
    },
  };
}

export default defineConfig(({ mode }) => {
  const apiMockEnv = process.env.VITE_API_MOCK;
  const mockEnabled =
    mode === 'production' ? false : apiMockEnv ? apiMockEnv === '1' : mode === 'test';
  const proxyTarget =
    process.env.VITE_API_PROXY_TARGET ??
    process.env.VITE_DEV_API_ORIGIN ??
    'https://127.0.0.1:8443';

  return {
    plugins: [react(), noMockWorkerInBuild(), homeScreenIcons()],
    resolve: {
      alias: {
        '@contracts': path.resolve(repoRoot, 'contracts/ts'),
      },
    },
    define: {
      'import.meta.env.VITE_API_MOCK': JSON.stringify(mockEnabled ? '1' : '0'),
    },
    server: {
      port: 5173,
      fs: {
        allow: [repoRoot],
      },
      proxy: mockEnabled
        ? undefined
        : {
            '/api/v1': {
              target: proxyTarget,
              changeOrigin: true,
              secure: false,
              xfwd: false,
            },
            '/auth': {
              target: proxyTarget,
              changeOrigin: true,
              secure: false,
              xfwd: false,
              rewrite: (reqPath) => {
                if (reqPath.startsWith('/auth/login') && !/[?&]role=/.test(reqPath)) {
                  const decoded = decodeURIComponent(reqPath);
                  if (decoded.includes('return_to=/admin')) {
                    return `${reqPath}${reqPath.includes('?') ? '&' : '?'}role=admin`;
                  }
                }
                return reqPath;
              },
            },
          },
    },
    test: {
      globals: true,
      environment: 'jsdom',
      include: ['src/**/*.{test,spec}.{ts,tsx}'],
      exclude: ['e2e/**', 'node_modules/**'],
      environmentOptions: {
        jsdom: {
          url: 'https://portal.example.com',
        },
      },
      setupFiles: ['./src/test/setup.ts'],
      coverage: {
        provider: 'v8',
        reporter: ['text', 'html'],
        include: ['src/api/**/*.ts', 'src/lib/**/*.ts'],
        exclude: ['src/**/*.test.ts', 'src/**/*.test.tsx', 'src/api/types.ts'],
        thresholds: {
          lines: 80,
        },
      },
    },
  };
});
