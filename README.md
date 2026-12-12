# Limitless Hoops Booking System 2.0

This repository contains the core booking web application (`apps/app`) and Go backend API (`apps/api`) for Limitless Hoops. Shared UI primitives, design tokens, utilities, and geographic brand assets live in the standalone [`Limitless-Hoops/lh-ui`](https://github.com/Limitless-Hoops/lh-ui) package (`@limitless-hoops/ui`, installed under the `@lh/ui` alias).

> **Local Workspace Setup:** Clone [`Limitless-Hoops/limitless-hoops`](https://github.com/Limitless-Hoops/limitless-hoops) **first**, and then clone all app repositories (`lh-ui`, `app`, and `landing-page`) into its `apps/` directory (e.g., via `make setup` in `limitless-hoops`). Run `make dev` or `make up` from `limitless-hoops` to start the full stack, or `npm run dev` here once `apps/lh-ui`, `apps/app`, and `apps/landing-page` are in place.

## Shared UI & Brand Consumption (`@lh/ui`)

### First-Time GitHub Packages Auth
GitHub Packages requires `read:packages` scope to install `@limitless-hoops/ui`:
```bash
gh auth refresh -h github.com -s read:packages
npm config set //npm.pkg.github.com/:_authToken "$(gh auth token)"
npm install
```

### Live Local Development
Just run `npm run dev` (from `app/` root) — Vite automatically detects the sibling `../lh-ui` checkout for instant HMR with no build or publish step:
```bash
npm run dev
```
(Use `LH_UI_PATH=false npm run dev` to force the installed `node_modules/@lh/ui` package, or `LH_UI_PATH=/custom/path npm run dev` for a custom location.)

Or run the full workspace stack (Postgres, Go API, booking app, and landing page) via `make dev` or `make up` from the parent [`Limitless-Hoops/limitless-hoops`](https://github.com/Limitless-Hoops/limitless-hoops) workspace, or run Docker Compose standalone from `app/`:
```bash
GITHUB_TOKEN=$(gh auth token) docker compose -f docker-compose.yml -f docker-compose.lh-ui.yml up
```

## Finalized Tech Stack

### Frontend (`apps/app`)
*   **Framework:** React 19 + Vite 8
*   **Language:** TypeScript
*   **Styling:** Tailwind CSS v4 (`@import "@lh/ui/globals.css"`)
*   **Shared UI & Brand:** `@lh/ui` (`npm:@limitless-hoops/ui`)
*   **Future Mobile App:** Flutter & Dart (to be built against the stabilized Go API)

### Backend (`apps/api`)
*   **Language:** Go
*   **Framework:** Fiber
*   **Database ORM:** GORM
*   **Future Caching:** Redis (deferred until scaling demands it)

### DevOps & Infrastructure
*   **Containerization:** Docker
*   **CI/CD:** GitHub Actions
*   **Infrastructure as Code:** Terraform
*   **Cloud Provider:** AWS

### Third-Party Integrations
*   **Payments:** Stripe (prioritizing ACH / Bank Transfers for recurring billing to reduce fees, with CC available)
*   **AI Enhancements:** TBD (Web helpers / support automation)

## Authentication & Local Setup

Authentication is self-hosted: email OTP sign-in, issued and verified by the Go API itself (HS256 JWT access tokens plus revocable refresh tokens stored in Postgres). No external auth provider is required — the former Supabase integration has been removed.

- **API environment:** see `apps/api/.env.example`. `JWT_SECRET` is optional in development — a random secret is auto-generated once and persisted to `.jwt_secret` (gitignored, mode 0600) next to the binary. Note: run the API as a compiled binary (`go build -o bin/api . && ./bin/api`) so the secret survives restarts; `go run` uses a throwaway temp binary. With `RESEND_API_KEY` unset, OTP codes are printed to the server log instead of emailed.
- **Frontend environment:** see `apps/app/.env.example`. `VITE_API_URL` defaults to `http://localhost:3000`.
- **Local run:** `docker compose up -d postgres`, then start the API and `npm run dev` in `apps/app`.

## Project Strategy
1.  **Web-First:** Build the responsive React web app to immediately solve business bottlenecks (Shopping Cart checkout, household management, admin dashboard).
2.  **API Stabilization:** Use the React app to battle-test the Go API.
3.  **Mobile Expansion:** Once the web app is live and the API is stable, build the native mobile app in Flutter.
