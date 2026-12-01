# Hotel Room Booking (Go + PostgreSQL + React)

[![CI](https://github.com/HTTuong/Hotel-Room-Booking/actions/workflows/ci.yml/badge.svg)](https://github.com/HTTuong/Hotel-Room-Booking/actions/workflows/ci.yml)

A hotel room booking system: a **Go** REST API on **PostgreSQL**, with a **React** web app to search rooms, check a room's calendar, book, manage bookings, and a **staff dashboard** for occupancy and revenue. Light and dark mode.

The main feature: **a room can never be double-booked**, even when many people book the same room for the same dates at the same moment. PostgreSQL enforces this rule, and a test that fires **50 concurrent bookings** at one room shows that exactly one of them succeeds.

![Search page](docs/screenshot.png)

| Booking with live availability calendar | Confirmation with booking reference |
|---|---|
| ![Booking dialog](docs/booking-dialog.png) | ![Confirmation](docs/confirmation.png) |

| My bookings | Mobile |
|---|---|
| ![My bookings](docs/my-bookings.png) | <img src="docs/mobile.png" width="260" alt="Mobile layout"> |

**Staff dashboard** (light and dark):

![Dashboard](docs/dashboard.png)

| Dark mode dashboard | Dark mode search |
|---|---|
| ![Dashboard dark](docs/dashboard-dark.png) | ![Search dark](docs/search-dark.png) |

## Features

**For guests**
- **Search available rooms** by dates, number of guests and room type; sort by price or size
- **Room details:** description, amenities, price per night and total for the stay
- **Availability calendar** for each room: booked nights, your stay and free nights at a glance
- **Book** with name and email, and get a short **booking reference** (e.g. `K7MPQ2XA`)
- **Find a booking** by reference, and **cancel** it (with a confirm step); the room is released instantly
- **My bookings:** bookings made in this browser, kept between visits
- Clear messages when someone else books the room first (`409`), when input is invalid, or when the server is unreachable
- Responsive layout, keyboard-friendly modal dialog, reduced-motion support, **light/dark mode** (remembered, follows the system by default)

**For hotel staff**
- **Dashboard** behind an admin token: occupancy %, revenue, bookings and cancellations, average stay
- **Rooms occupied per night** chart and **occupancy by room** chart, both with hover tooltips and a table view
- **Upcoming arrivals** with guest details, and a 7 / 30 / 90-day range switch

**Under the hood**
- **Double-booking prevention** with a PostgreSQL exclusion constraint, plus a per-room row lock
- **Unguessable references:** 8 random characters from `crypto/rand`. Numeric ids are not exposed, so nobody can cancel someone else's booking by trying `1, 2, 3…`. A collision on the random code is detected and retried.
- **Capacity check:** a booking for more guests than the room fits gets `422`
- **Rate limiting** per client IP on booking, lookup and cancel (`429` + `Retry-After`): a hand-written token bucket with a cleanup goroutine. It also makes guessing booking references impractical.
- **Consistent dashboard numbers:** all stats queries run in one `REPEATABLE READ, READ ONLY` transaction, so they see the same snapshot
- **Admin token** checked with `crypto/subtle.ConstantTimeCompare`; admin endpoints answer `404` when no token is configured
- **Request IDs** (`X-Request-ID`) in every response and log line
- **Per-request timeout** (`504`), panic recovery (`500` without leaking details), graceful shutdown, structured JSON logs, security headers

## Tech stack

| Part | Technology |
|---|---|
| API | Go 1.25+, standard library `net/http` (method + path routing from Go 1.22), `log/slog`, `crypto/rand` |
| Database | PostgreSQL 17 via `pgx/v5`, `DATERANGE` + exclusion constraint, SQL migrations |
| Frontend | React 19 + TypeScript, Vite, hand-written CSS (no UI library), inline SVG icons |
| Tests | Go `testing` (table-driven, `httptest`, fuzzing, examples, `-race`), Vitest + Testing Library |
| Run | Docker Compose (Postgres, API, nginx serving the frontend) |
| CI | GitHub Actions: `gofmt`, `go vet`, `go test -race` against a real Postgres, a short fuzz run, Vitest, type-check and build |

## Quick start

```bash
docker compose up --build
```

- Web app: http://localhost:3000
- API: http://localhost:8080
- Dashboard token (demo): `demo-admin-token`, set by `ADMIN_TOKEN` in `docker-compose.yml`

The database starts with 10 sample rooms. After pulling a new migration, recreate the database with `docker compose down -v && docker compose up --build`.

### Try the API

```bash
# Rooms free from Dec 20 to Dec 22 for 2 guests, suites only
curl "localhost:8080/rooms/available?from=2026-12-20&to=2026-12-22&guests=2&type=suite"

# Book room 8
curl -X POST localhost:8080/bookings -H 'Content-Type: application/json' -d '{
  "room_id": 8, "guest_name": "An Nguyen", "guest_email": "an@example.com",
  "guests": 2, "check_in": "2026-12-20", "check_out": "2026-12-22"
}'
# → 201 {"reference":"K7MPQ2XA", "room_number":"301", "total_cents":44000, "status":"confirmed", ...}

# Book it again → 409 {"error":{"code":"room_unavailable", ...}}

curl localhost:8080/bookings/K7MPQ2XA                 # look it up
curl "localhost:8080/rooms/8/calendar?from=2026-12-01&to=2027-01-01"   # busy nights, no guest details
curl -X DELETE localhost:8080/bookings/K7MPQ2XA       # cancel → 204
```

## API

| Method | Path | Success | Errors |
|---|---|---|---|
| `GET` | `/healthz` | `200 {"status":"ok"}` | `503` database down |
| `GET` | `/rooms/available?from&to[&guests][&type]` | `200` list of rooms | `400` |
| `GET` | `/rooms/{id}/calendar?from&to` | `200` booked ranges (max 93 days) | `400`, `404` |
| `POST` | `/bookings` | `201` booking + `Location` header | `400`, `404` room, `409` room taken, `422` too many guests |
| `GET` | `/bookings/{reference}` | `200` booking | `400`, `404` |
| `DELETE` | `/bookings/{reference}` | `204` | `400`, `404` not found or already cancelled |
| `GET` | `/admin/stats[?from&to]` | `200` dashboard numbers (default: next 30 days) | `401` bad token, `404` admin disabled |

`POST /bookings` and `GET`/`DELETE /bookings/{reference}` are rate limited per client IP (`429` with `Retry-After`).

Errors always have the same shape: `{"error": {"code": "...", "message": "..."}}`. References are case-insensitive.

Stays are **half-open ranges** `[check_in, check_out)`: a guest checking out on the 12th and another checking in on the 12th do not conflict.

## How double booking is prevented

The obvious approach has a race condition:

```
Request A: is room 101 free on Dec 10–12?  → yes
Request B: is room 101 free on Dec 10–12?  → yes   (A has not saved yet)
Request A: insert booking                   → ok
Request B: insert booking                   → ok   ❌ double booking
```

Both requests check before either one writes. A mutex in Go would not fix it either, because a real deployment runs several API instances, and the mutex only exists inside one process.

So the rule lives in the database, where every write goes through it:

```sql
CONSTRAINT no_double_booking
    EXCLUDE USING gist (room_id WITH =, stay WITH &&)
    WHERE (status = 'confirmed')
```

"No two confirmed rows may have the same `room_id` **and** overlapping (`&&`) `stay` ranges." PostgreSQL checks this atomically on every insert, even one that bypasses the Go code (see `TestExclusionConstraint_RejectsRawSQL`). The losing request gets error `23P01`, which the API turns into `409 Conflict`.

On top of that, `CreateBooking` locks the room's row (`SELECT ... FOR UPDATE`) inside a transaction. Concurrent bookings for the same room then wait in line instead of piling up on the constraint. **The concurrency test is what found this:** with 50 concurrent inserts and no row lock, PostgreSQL reported `deadlock detected` (40P01) and the test took 50 s. With the lock, the result is still 1 winner and 49 clean `409`s, in under 2 s. Bookings for *different* rooms are not blocked (`TestConcurrentBooking_EachRoomHasOneWinner`).

| Option | Why it was not chosen (alone) |
|---|---|
| Check in Go, then insert | Race condition, shown failing by `TestNaiveCheckThenInsert_AllowsDoubleBooking` |
| `sync.Mutex` in Go | Only protects one process; useless with 2+ API instances |
| `SERIALIZABLE` isolation | Works, but every caller must handle retries, and the rule is invisible in the schema |
| **Exclusion constraint + row lock** ✅ | The rule is in the schema, cannot be bypassed, and contention is orderly |

## Tests

**197 test cases**, all passing locally and in CI.

| Layer | Where | Cases | What it covers |
|---|---|---|---|
| Domain rules | `backend/internal/booking` | 53 | Date and filter parsing, overlap rules, guest validation, reference generation and format, **fuzz test** (`FuzzParseStay`), runnable **examples** |
| HTTP handlers | `backend/internal/httpapi` | 60 | Every endpoint and status code, routing (405/404), security headers, **panic recovery**, **request timeout → 504**, 50 parallel requests, **admin auth** (6 cases), **rate limiting** incl. a spoofed `X-Real-IP`, request IDs. Uses `httptest` and an in-memory fake store, no database |
| Rate limiter | `backend/internal/ratelimit` | 9 | Token bucket with a fake clock (burst, refill, cap, per-client), `Retry-After`, cleanup, **no goroutine leak** on cancel, 100 concurrent callers |
| Database (integration) | `backend/internal/postgres` | 25 | Overlap rules, capacity, price, search filters, calendar, cancel, reference **collision retry**, the constraint rejecting **raw SQL**, **dashboard stats** (pro-rated revenue across the window edges), and the concurrency tests below |
| Frontend | `frontend/src` | 50 | Date/price helpers, API client errors, search bar validation, calendar, cancel confirmation, dashboard sign-in / ranges / charts / table view, theme toggle, and full flows (search, sort, filter, book, lost race, cancel, look up) against a fake API |

The headline tests, from the CI log:

```
store_test.go: 50 concurrent requests: 1 succeeded, 49 rejected with ErrRoomUnavailable
--- PASS: TestConcurrentBooking_OnlyOneWins
--- PASS: TestConcurrentBooking_EachRoomHasOneWinner     (45 goroutines, 3 rooms → 3 winners)
store_test.go: naive check-then-insert: 50 of 50 concurrent requests booked the SAME room for the SAME dates
--- PASS: TestNaiveCheckThenInsert_AllowsDoubleBooking
```

Bugs the tests caught while building:
- **Deadlocks under load** (Postgres `40P01`), fixed with the per-room row lock (see above).
- **A page crash**: clearing the check-in date field (an empty string) crashed the date maths. Found by a component test; fixed in `SearchBar`.

### Run the tests

```bash
# Backend unit + handler tests (no database needed; integration tests are skipped)
cd backend && go test -race ./...

# Backend, everything (uses the separate booking_test database)
docker compose up -d db
cd backend && TEST_DATABASE_URL='postgres://booking:booking@localhost:5433/booking_test?sslmode=disable' \
  go test -race -count=1 -v ./...

# Fuzz the date parser for a minute
cd backend && go test -run='^$' -fuzz=FuzzParseStay -fuzztime=60s ./internal/booking/

# Frontend
cd frontend && npm install && npm test
```

## Project structure

```
backend/
  cmd/api/main.go          config, DB pool, HTTP server, graceful shutdown
  internal/booking/        domain: types, sentinel errors, validation, references (no HTTP, no SQL)
  internal/httpapi/        routes, handlers, middleware, Store interface
  internal/postgres/       Store implementation with pgx, dashboard stats
  internal/ratelimit/      per-client token-bucket rate limiter
  migrations/              001 schema + exclusion constraint, 002 references/guests/amenities
  seed/                    sample rooms
frontend/
  src/api.ts               typed API client
  src/components/          SearchBar, RoomCard, AvailabilityCalendar, BookingDialog, BookingTicket, ManageBooking,
                           Dashboard, Charts, ThemeToggle, Toasts
  src/lib/                 date, money and storage helpers
  src/test/fakeApi.ts      in-memory fake of the Go API for UI tests
.github/workflows/ci.yml   CI pipeline
LEARNING.md                the Go concepts used here, explained
```

## Local development without Docker for the API

```bash
docker compose up -d db
cd backend && DATABASE_URL='postgres://booking:booking@localhost:5433/booking?sslmode=disable' go run ./cmd/api
cd frontend && npm install && npm run dev   # http://localhost:5173, proxies /api to :8080
```

## Out of scope / future work

- Guest accounts and login (the booking reference is the only credential), staff accounts instead of one shared admin token, payments
- Emails with the booking confirmation
- Admin screens to manage rooms and prices
- Timezones: "today" is computed in UTC
