# Chaturbate DVR

An automated DVR (Digital Video Recorder) for Chaturbate live streams. Monitors channels for live streams and automatically records them, with support for multi-host video uploads, thumbnail generation, and a web management UI.

## Tech Stack

- **Backend:** Go 1.23 with Gin web framework
- **Frontend:** HTML templates, HTMX, Tailwind CSS, SSE for live updates
- **Database:** Replit PostgreSQL (via `DATABASE_URL`)
- **Cloudflare bypass:** `byparr_lite.py` — a local FlareSolverr-compatible HTTP server using Playwright + system Chromium (runs on port 8191)
- **CSS build:** Tailwind CSS via Node.js

## How to Run

The workflow command is:
```
npm ci && npm run build:css && python3 byparr_lite.py > /tmp/byparr.log 2>&1 & go run . --port 5000
```

The web UI is available at port 5000.

## Database

All data is persisted in the Replit PostgreSQL database (env var `DATABASE_URL`).

Tables:
- `channels` — channel recording configurations
- `video_uploads` — upload records (GoFile, TurboViPlay, VOE.sx, Streamtape)
- `app_settings` — persisted app settings (cookies, user-agent) and recordings JSON
- `tunnel_sessions` — Cloudflare tunnel sessions (used in GitHub Actions mode)
- `heartbeats` — runner health heartbeats (used in GitHub Actions mode)

## Key Directories

- `channel/` — core recording logic (HLS capture, muxing, file rotation)
- `manager/` — channel manager (load/save config, SSE, cookie refresher)
- `router/` — Gin web routes and HTML templates
- `server/` — global config, disk info, and PostgreSQL database layer
- `uploader/` — multi-host upload clients (GoFile, Streamtape, VOE.sx, SendCM, Byse)
- `internal/` — HTTP utilities and FlareSolverr/Byparr integration
- `supabase/migrations/` — legacy SQL migration files (for reference only; schema is now in Replit PostgreSQL)

## Optional Environment Variables / Secrets

These can be set as Replit Secrets for upload integrations:

- `TURBOVIPLAY_API_KEY`
- `VOESX_API_KEY`
- `STREAMTAPE_LOGIN`
- `STREAMTAPE_API_KEY`
- `SENDCM_API_KEY`
- `BYSE_API_KEY`
- `GOFILE_API_KEY`
- `FLARESOLVERR_URL` — point to an external FlareSolverr/Byparr instance (defaults to local `byparr_lite.py` on port 8191)

## User Preferences

- Keep the Supabase migration files in `supabase/migrations/` for reference but do not use the Supabase REST client — all DB access goes through `DATABASE_URL` (Replit PostgreSQL).
