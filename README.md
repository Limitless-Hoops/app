# Limitless Hoops Booking System 2.0

This repository contains the core booking web application (`apps/app`) and Go backend API (`apps/api`) for Limitless Hoops. Shared UI primitives, design tokens, utilities, and geographic brand assets live in the standalone [`Limitless-Hoops/lh-ui`](https://github.com/Limitless-Hoops/lh-ui) package (`@limitless-hoops/ui`, installed under the `@lh/ui` alias).

## Shared UI & Brand Consumption (`@lh/ui`)

### First-Time GitHub Packages Auth
GitHub Packages requires `read:packages` scope to install `@limitless-hoops/ui`:
```bash
gh auth refresh -h github.com -s read:packages
npm config set //npm.pkg.github.com/:_authToken "$(gh auth token)"
npm install
```

### Live Local Development (`LH_UI_PATH`)
To edit `../lh-ui` with instant Vite HMR in `apps/app` (no build or publish step):
```bash
LH_UI_PATH=../../lh-ui npm run dev --workspace=@lh/app
```
Or via Docker Compose:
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

## Project Strategy
1.  **Web-First:** Build the responsive React web app to immediately solve business bottlenecks (Shopping Cart checkout, household management, admin dashboard).
2.  **API Stabilization:** Use the React app to battle-test the Go API.
3.  **Mobile Expansion:** Once the web app is live and the API is stable, build the native mobile app in Flutter.
