# Limitless Hoops Booking System 2.0

This repository contains the next-generation booking and management system for Limitless Hoops. The architecture is designed to support a robust web-first experience, paving the way for a dedicated native mobile app in the future.

## Finalized Tech Stack

### Frontend (Web Apps & Landing Page)
*   **Framework:** React
*   **Language:** TypeScript
*   **Styling:** TailwindCSS
*   **Data Fetching/State:** TanStack Query
*   **Future Mobile App:** Flutter & Dart (to be built against the stabilized Go API)

### Backend (API & Business Logic)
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
