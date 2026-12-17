# Butter Frontend

React + TypeScript + Vite dashboard for Butter, built on the
[shadcn-admin](https://github.com/satnaing/shadcn-admin) template:
TanStack Router (file-based routes in `src/routes/`), Radix-based
shadcn/ui components (`src/components/ui/`), Tailwind CSS v4,
TanStack Query, and Zustand for auth state.

## Structure

- `src/routes/` — TanStack Router file routes (`_authenticated/` requires login)
- `src/features/<name>/` — page implementations, one directory per resource
- `src/api/` — ConnectRPC clients + React Query hooks (Bearer + X-Workspace-ID interceptor)
- `src/gen/` — generated protobuf-es/Connect clients (do not edit)
- `src/components/` — shared components (`ui/` = shadcn, `layout/` = shell/sidebar)
- `src/context/`, `src/stores/` — providers (theme, workspace) and the auth store

## Local development

Start the backend first from the repository root:

```bash
cp .env.example .env
# If config/butter.yaml does not exist, set BUTTERFLY_CONFIG_FILE_PATH=./config.yaml
export $(grep -v '^#' .env | xargs)
go run ./cmd/butter
```

Verify the backend:

```bash
curl http://127.0.0.1:8080/ping
```

Then start the frontend:

```bash
cd front
cp .env.example .env.local
npm install
npm run dev
```

Open <http://localhost:5173>.

## API base URL and local proxy

The frontend supports two local API modes.

### Recommended: Vite dev proxy

For local development, keep `VITE_API_BASE_URL` empty and set the proxy target:

```env
VITE_API_BASE_URL=
VITE_DEV_PROXY_TARGET=http://localhost:8080
```

With this setup, browser requests use relative paths and go through the Vite dev server:

```text
Browser -> http://localhost:5173/api/... -> Vite proxy -> http://localhost:8080/api/...
Browser -> http://localhost:5173/ping -> Vite proxy -> http://localhost:8080/ping
```

The proxy target is read in `vite.config.ts` via `loadEnv()`. If `VITE_DEV_PROXY_TARGET` is not set, it defaults to `http://localhost:8080`.

### Direct API calls

If `VITE_API_BASE_URL` is set, browser requests call that origin directly instead of using the Vite proxy:

```env
VITE_API_BASE_URL=http://localhost:8080
```

In that mode, ConnectRPC requests are sent to:

```text
http://localhost:8080/api/...
```

Use this mode only when you intentionally want direct cross-origin requests and the backend allows them.

## Scripts

```bash
npm run dev      # Start Vite dev server
npm run build    # Type-check and build production assets
npm run lint     # Run ESLint
npm run preview  # Preview production build locally
npm run test:pwa # PWA checks against the production build (run `npm run build` first)
```

## Installable PWA

The dashboard ships a Web App Manifest (`public/manifest.webmanifest`, standalone display), icons
(`public/icons/`, regenerate with `node scripts/generate-pwa-icons.mjs`) and a service worker
(`public/sw.js`, registered by `src/lib/pwa.ts` in production builds only).

- The service worker caches **public static assets only** (`/assets/*`, icons, favicon, manifest)
  and an offline page. HTML shells, `/api/*`, auth state and chat content are never cached; requests
  with an `Authorization` header are not touched.
- A failed page navigation (offline) shows `public/offline.html`; while the app is open, a banner
  (`src/components/offline-banner.tsx`) appears when the browser goes offline.
- Installing requires a secure context (HTTPS or `localhost`). Serve `/sw.js`, `/offline.html` and the
  manifest without long-lived caching (see `nginx.conf`).
- No push notifications or offline chat.
