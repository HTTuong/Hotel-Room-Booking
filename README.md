# Hotel Room Booking API

[![CI](https://github.com/HTTuong/Hotel-Room-Booking/actions/workflows/ci.yml/badge.svg)](https://github.com/HTTuong/Hotel-Room-Booking/actions/workflows/ci.yml)

A small hotel room booking system: a **Go** REST API on **PostgreSQL** with a **React** page to search free rooms, book and cancel.

The main feature: **a room can never be double-booked**, even when many people book the same room for the same dates at the same moment. PostgreSQL enforces this rule, and a test that fires **50 concurrent bookings** at one room shows that exactly one of them succeeds.

![Screenshot](docs/screenshot.png)

## Features

- **Search available rooms** for a date range, with price per night and total price
- **Book a room** with a guest name and email
- **Cancel a booking.** The dates become free again and the booking is kept as history
- **Input validation:** check-out must be after check-in, no dates in the past, at most 30 nights, valid email
- **Double-booking prevention** at the database level
- **Clear errors:** `400` bad input, `404` not found, `409` room already taken, `504` request timed out

## Tech stack

| Part | Technology |
|---|---|
| API | Go 1.25+, standard library `net/http` (method + path routing from Go 1.22), `log/slog` |
| Database | PostgreSQL 17 via `pgx/v5`, `DATERANGE` + exclusion constraint |
| Frontend | React 19 + TypeScript, Vite |
| Run | Docker Compose (Postgres, API, nginx serving the frontend) |
| CI | GitHub Actions: `gofmt`, `go vet`, `go test -race` against a real Postgres, frontend type-check and build |

## Quick start

```bash
docker compose up --build
```

- Web app: http://localhost:3000
- API: http://localhost:8080

The database starts with 10 sample rooms.

### Try the API

```bash
# Rooms free from Dec 20 to Dec 22
curl "localhost:8080/rooms/available?from=2026-12-20&to=2026-12-22"

# Book room 1
curl -X POST localhost:8080/bookings -H 'Content-Type: application/json' -d '{
  "room_id": 1, "guest_name": "An Nguyen", "guest_email": "an@example.com",
  "check_in": "2026-12-20", "check_out": "2026-12-22"
}'

# Book it again -> 409 Conflict
# {"error":{"code":"room_unavailable","message":"This room was just booked by someone else for these dates."}}

# Cancel booking 1 -> 204 No Content
curl -X DELETE localhost:8080/bookings/1
```

## API

| Method | Path | Success | Errors |
|---|---|---|---|
| `GET` | `/healthz` | `200 {"status":"ok"}` | `503` database down |
| `GET` | `/rooms/available?from=YYYY-MM-DD&to=YYYY-MM-DD` | `200` list of rooms | `400` |
| `POST` | `/bookings` | `201` booking + `Location` header | `400`, `404` room not found, `409` room taken |
| `DELETE` | `/bookings/{id}` | `204` | `400`, `404` not found or already cancelled |

Errors always have the same shape: `{"error": {"code": "...", "message": "..."}}`.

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

"No two confirmed rows may have the same `room_id` **and** overlapping (`&&`) `stay` ranges." PostgreSQL checks this atomically on insert. The losing request gets error `23P01`, which the API turns into `409 Conflict`.

On top of that, `CreateBooking` locks the room's row (`SELECT ... FOR UPDATE`) inside a transaction. Concurrent bookings for the same room then wait in line instead of piling up on the constraint. **The concurrency test is what found this:** with 50 concurrent inserts and no row lock, PostgreSQL reported `deadlock detected` (40P01) and the test took 50 s. With the lock, the result is still 1 winner and 49 clean `409`s, in under 2 s. Bookings for *different* rooms are not blocked.

| Option | Why it was not chosen (alone) |
|---|---|
| Check in Go, then insert | Race condition, shown failing by `TestNaiveCheckThenInsert_AllowsDoubleBooking` |
| `sync.Mutex` in Go | Only protects one process; useless with 2+ API instances |
| `SERIALIZABLE` isolation | Works, but every caller must handle retries, and the rule is invisible in the schema |
| **Exclusion constraint + row lock** ✅ | The rule is in the schema, cannot be bypassed, and contention is orderly |

## Tests

**47 test cases** (15 test functions, table-driven where it fits), all run with the race detector.

| Group | Package | Cases | What it covers |
|---|---|---|---|
| Domain rules | `internal/booking` | 15 | Date parsing and validation, guest fields |
| HTTP handlers | `internal/httpapi` | 20 | Status codes and JSON for every endpoint, request timeout → 504, 50 parallel requests through the handler stack. Uses `httptest` and an in-memory fake store, no database needed |
| Database (integration) | `internal/postgres` | 12 | Overlap rules (back-to-back stays allowed), price calculation, cancel frees dates, room search |
| ⭐ Concurrency | `internal/postgres` | – | **50 goroutines book one room at once → exactly 1 success, 49 `ErrRoomUnavailable`, 1 row in the table** |
| ⭐ The bug, reproduced | `internal/postgres` | – | Naive check-then-insert on a table without the constraint → **50 of 50** requests double-book |

Sample output:

```
store_test.go: 50 concurrent requests: 1 succeeded, 49 rejected with ErrRoomUnavailable
--- PASS: TestConcurrentBooking_OnlyOneWins (1.72s)
store_test.go: naive check-then-insert: 50 of 50 concurrent requests booked the SAME room for the SAME dates
--- PASS: TestNaiveCheckThenInsert_AllowsDoubleBooking (1.59s)
```

### Run the tests

```bash
cd backend

# Unit and handler tests (no database needed; integration tests are skipped)
go test -race ./...

# Everything, including integration tests (uses the separate booking_test database)
docker compose up -d db
TEST_DATABASE_URL='postgres://booking:booking@localhost:5433/booking_test?sslmode=disable' \
  go test -race -count=1 -v ./...
```

## Project structure

```
backend/
  cmd/api/main.go          config, DB pool, HTTP server, graceful shutdown
  internal/booking/        domain types, sentinel errors, validation (no HTTP, no SQL)
  internal/httpapi/        routes, handlers, middleware, Store interface
  internal/postgres/       Store implementation with pgx
  migrations/              schema with the exclusion constraint
  seed/                    sample rooms
frontend/                  React + TypeScript (Vite), nginx config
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

- Authentication: anyone can cancel any booking by id
- Payments, room photos, hotel/room management
- A "get my bookings" endpoint (the page keeps your bookings in `localStorage`)
- Timezones: "today" is computed in UTC
