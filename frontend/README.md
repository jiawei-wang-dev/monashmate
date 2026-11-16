# MonashMate web

Next.js 15, React 19 and TypeScript frontend for the Go Campus API.

## Local development

Start the configured Go API from the repository root, then run:

```bash
cd frontend
npm ci
BACKEND_URL=http://127.0.0.1:8085 NEXT_PUBLIC_MONASHMATE_DEMO=true npm run dev -- --hostname 127.0.0.1 --port 3005
```

Open http://127.0.0.1:3005/. Demo cards fill the form when the matching preview users exist in MySQL.

The frontend forwards API requests to BACKEND_URL. Set it when building and running the frontend. See the root README for Campus setup, permissions and release checks.

## Source provenance

Imported from the companion frontend repository, branch migration/go-gin-eino,
commit `70e3691fb18fa68279da8f8b1cb6f2bbb0bc4eef`. Only committed frontend source was included.
