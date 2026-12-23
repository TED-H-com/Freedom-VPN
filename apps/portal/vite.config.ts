import fs from 'node:fs';
import type { IncomingMessage, ServerResponse } from 'node:http';
import { availableParallelism } from 'node:os';
import path from 'node:path';
import { fileURLToPath } from 'node:url';
import { defineConfig } from 'vitest/config';
import react from '@vitejs/plugin-react';
import { loadEnv, type Plugin, type ViteDevServer } from 'vite';
import { en } from './src/i18n/en';
import { zhTW } from './src/i18n/zh-TW';
import { HOME_ICONS, drawHomeIcon } from './home-icons.mjs';

const __dirname = path.dirname(fileURLToPath(import.meta.url));
const repoRoot = path.resolve(__dirname, '../..');
const MOCK_WORKER_FILE = 'mockServiceWorker.js';

// Keep one source per language. Only the lazy routes import the admin text.
// The loading message and the enrollment tab title belong to the shell.
function routeDictionaries(build: boolean): Plugin {
  const shared = 'virtual:portal-shared';
  const admin = 'virtual:portal-admin';
  const adminOnly = (key: string) =>
    (key.startsWith('admin.') || key.startsWith('node.')) &&
    key !== 'admin.loading' &&
    key !== 'admin.enrollment.detail.title';

  return {
    name: 'fvpn-route-dictionaries',
    resolveId(id) {
      return id === shared || id === admin ? '\0' + id : null;
    },
    load(id) {
      if (id !== '\0' + shared && id !== '\0' + admin) return;
      const select = (words: typeof en) =>
        Object.fromEntries(
          Object.entries(words).filter(
            ([key]) =>
              (!build || !key.startsWith('app.mockSwitcher.')) &&
              adminOnly(key) === (id === '\0' + admin),
          ),
        );
      return (
        'export default ' + JSON.stringify({ en: select(en), 'zh-TW': select(zhTW) })
      );
    },
  };
}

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

export default defineConfig(({ command, mode }) => {
  const env = loadEnv(mode, __dirname, 'VITE_');
  const build = command === 'build';
  const mockEnabled = env.VITE_API_MOCK === '1' || mode === 'test';
  if (mockEnabled && (build || mode === 'production')) {
    throw new Error('TEST ONLY: VITE_API_MOCK=1 and --mode test require the dev server');
  }
  if (mockEnabled) {
    // Unhandled MSW requests must never reach an external API or sign-in service.
    for (const [name, local] of Object.entries({
      VITE_API_BASE_URL: '/api/v1',
      VITE_AUTH_BASE_URL: '/auth',
    })) {
      if (env[name] && env[name] !== local) {
        throw new Error(
          `TEST ONLY: unset ${name} when using VITE_API_MOCK or --mode test`,
        );
      }
    }
  }
  const proxyTarget =
    process.env.VITE_API_PROXY_TARGET ??
    process.env.VITE_DEV_API_ORIGIN ??
    'https://127.0.0.1:8443';

  return {
    plugins: [
      react(),
      routeDictionaries(build),
      noMockWorkerInBuild(),
      homeScreenIcons(),
    ],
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
      maxWorkers: Math.min(6, availableParallelism()),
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
