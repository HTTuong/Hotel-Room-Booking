# LEARNING.md: the Go concepts in this project

This file explains the five ideas this project is built on. Each section has a short explanation, a link to where the idea lives in the code, and a sample interview question with an answer.

---

## 1. Error handling: errors are values

Go has no exceptions. A function that can fail returns an `error` as its last value, and the caller checks it right away:

```go
stay, err := booking.ParseStay(q.Get("from"), q.Get("to"), s.now())
if err != nil {
    s.writeError(w, r, err)
    return
}
```

Three patterns used in this project:

| Pattern | Where | Why |
|---|---|---|
| **Sentinel errors**: `var ErrRoomUnavailable = errors.New(...)` | [booking.go:20](backend/internal/booking/booking.go#L20) | Named errors that other packages can recognize |
| **Wrapping** with `%w`: `fmt.Errorf("room %d: %w", id, booking.ErrRoomUnavailable)` | [store.go:147](backend/internal/postgres/store.go#L147) | Adds context to the message ("room 1: room is not available…") but keeps the original error inside |
| **Checking** with `errors.Is` / `errors.As` | [handlers.go:249](backend/internal/httpapi/handlers.go#L249), [store.go:147](backend/internal/postgres/store.go#L147) | `errors.Is` looks through the wrapping layers. `errors.As` pulls out a typed error (`*pgconn.PgError`) to read its code |

How an error travels in this project:

```
Postgres: ERROR 23P01 exclusion_violation
  → postgres.Store:  errors.As finds *pgconn.PgError with code 23P01
                     returns fmt.Errorf("room 1: %w", booking.ErrRoomUnavailable)
  → httpapi:         errors.Is(err, booking.ErrRoomUnavailable) → 409 Conflict
```

The HTTP layer never sees SQL, and the database layer never knows about HTTP status codes. Unknown errors become a `500` with a generic message, and the real error is only logged, so internal details never leak to clients.

> **Q: Why does Go use `if err != nil` instead of exceptions?**
> Errors are part of the function's signature, so you can see which calls can fail just by reading the code, and you decide right there what to do. There are no hidden jumps up the call stack. It is more verbose, but the control flow is explicit. `panic` exists, but it is only for real bugs. This project recovers from panics in middleware ([middleware.go](backend/internal/httpapi/middleware.go)) so one bad request cannot crash the server.

---

## 2. Goroutines and context

### Goroutines

A goroutine is a very cheap thread managed by the Go runtime (it starts with a few KB of stack). `net/http` **starts a new goroutine for every connection**, so the handlers in this project already run concurrently. Nothing extra was needed to serve many users at once.

Goroutines are written explicitly in two places:

- [main.go:67](backend/cmd/api/main.go#L67): `ListenAndServe` blocks, so it runs in its own goroutine while `main` waits for either a server error or a shutdown signal (`select`).
- [store_test.go:365](backend/internal/postgres/store_test.go#L365): the concurrency test starts 50 goroutines. They use three tools from the standard library:
  - `sync.WaitGroup` waits until all 50 have finished.
  - A **start gate**, `start := make(chan struct{})`. Every goroutine blocks on `<-start`. `close(start)` releases all of them at the same instant, which gives the best chance of a real collision.
  - `atomic.Int32` counts successes and conflicts safely from many goroutines without a mutex.

### Context

`context.Context` carries a **deadline and a cancel signal** through a chain of calls. Every database call in this project receives `r.Context()`:

- If the client disconnects, the request's context is cancelled, and pgx stops the running query.
- [middleware.go:12](backend/internal/httpapi/middleware.go#L12) adds a 5-second deadline to every request with `context.WithTimeout`. If the deadline passes, the database call returns `context.DeadlineExceeded`, and the API answers `504` ([handlers.go:267](backend/internal/httpapi/handlers.go#L267)).
- [main.go:40](backend/cmd/api/main.go#L40): `signal.NotifyContext` gives a context that is cancelled on Ctrl+C or `SIGTERM` (what Docker sends). Then `srv.Shutdown` stops taking new requests and waits up to 10 seconds for the running ones to finish: a **graceful shutdown**.

`TestRequestTimeout` ([handlers_test.go:453](backend/internal/httpapi/handlers_test.go#L453)) proves this works: the fake store blocks until the context is done, the server is configured with a 50 ms timeout, and the test checks that the answer is `504` and arrives fast.

> **Q: How does your API handle many requests at once, and what happens to a slow request?**
> `net/http` runs each connection on its own goroutine, so requests are handled in parallel. Each request has a context with a 5 s deadline. I pass that context to every database call, so when the deadline passes or the client leaves, the query is cancelled instead of holding a connection for nothing.

---

## 3. Interfaces

An interface lists methods. Any type that has those methods satisfies it **automatically**: there is no `implements` keyword.

The HTTP layer declares what it needs from storage ([server.go:17](backend/internal/httpapi/server.go#L17)):

```go
type Store interface {
    AvailableRooms(ctx context.Context, f booking.RoomFilter) ([]booking.Room, error)
    RoomCalendar(ctx context.Context, roomID int64, window booking.Stay) ([]booking.Stay, error)
    CreateBooking(ctx context.Context, nb booking.NewBooking) (booking.Booking, error)
    GetBooking(ctx context.Context, ref string) (booking.Booking, error)
    CancelBooking(ctx context.Context, ref string) error
    Ping(ctx context.Context) error
}
```

Two types satisfy it:

- `postgres.Store`, the real one, used in `main.go`.
- `fakeStore` ([handlers_test.go:23](backend/internal/httpapi/handlers_test.go#L23)), an in-memory map used by the handler tests. The 46 handler test cases run in about a second with **no database**.

Two Go idioms worth naming:

- **"Accept interfaces, return structs."** `NewServer` accepts a `Store` interface, while `postgres.New` returns a concrete `*postgres.Store`.
- **Define the interface where it is used** (in `httpapi`), not where it is implemented. The consumer decides what it needs, and the interface stays small.

> **Q: How do you test HTTP handlers without a database?**
> The handlers depend on a small `Store` interface, not on Postgres. In tests I pass an in-memory fake that satisfies the same interface, and use `httptest.NewRecorder` to call the handlers directly and check the status code and JSON. The real Postgres code is tested separately with integration tests.

---

## 4. Why double booking is blocked in the database, not only in Go

This is the most important idea in the project.

### The bug: check-then-act

The natural code is:

```go
free := isRoomFree(room, dates)   // 1. check
if free {
    insertBooking(room, dates)     // 2. act
}
```

Between steps 1 and 2, another request can run step 1, also see "free", and also insert. Both succeed, and the room is double-booked. This is a **race condition** of the *check-then-act* kind. It is the same class of bug as a duplicate alert in an IoT system, where two events both check "has an alert been raised?", both see "no", and both raise one.

`TestNaiveCheckThenInsert_AllowsDoubleBooking` ([store_test.go:465](backend/internal/postgres/store_test.go#L465)) reproduces it with a real database. Result: **50 of 50** concurrent requests booked the same room for the same dates.

### Why a Go mutex is not enough

A `sync.Mutex` around check and insert would fix it inside **one** process. In production you run 2+ API instances behind a load balancer, and each has its own mutex. The database is the one thing they all share, so the rule has to live there.

### The fix: an exclusion constraint

```sql
CONSTRAINT no_double_booking
    EXCLUDE USING gist (room_id WITH =, stay WITH &&)
    WHERE (status = 'confirmed')
```

In plain words: "no two confirmed rows may have equal `room_id` and overlapping `stay`". Postgres checks this atomically on every insert, whoever sends it. The code does not check first: it just inserts and handles error `23P01` → `409 Conflict`.

### What the concurrency test discovered

The first version had only the constraint. Under 50 concurrent inserts for one room, Postgres reported **`deadlock detected` (40P01)**: the inserts were waiting on each other, and Postgres had to break each cycle, roughly one per second. The test took 50 s and failed.

The fix ([store.go:118](backend/internal/postgres/store.go#L118)) is to lock the room row first, inside a transaction:

```sql
SELECT number, type, capacity, price_per_night_cents FROM rooms WHERE id = $1 FOR UPDATE
```

Now bookings for the same room wait in line, one after another, while bookings for different rooms run in parallel. The constraint is still the final guarantee. The lock just makes waiting orderly. Result: 1 success, 49 clean conflicts, in under 2 s.

> **Q: How do you prevent double booking?**
> Checking availability in code and then inserting is a race: two requests can both see the room as free. A Go mutex only covers one instance. So I put the rule in Postgres as an exclusion constraint on `(room_id, date range)`, which no insert can bypass. I also lock the room row with `SELECT … FOR UPDATE` so concurrent bookings for one room queue up; my concurrency test found that without it, Postgres had to resolve deadlocks. The test fires 50 goroutines at one room and checks that exactly one wins.

---

## 5. The race detector (`go test -race`)

`-race` builds the program with extra instrumentation that watches every memory access at run time. It reports a **data race**: two goroutines touching the same variable at the same time, with at least one writing, and no synchronization (mutex, channel, atomic) between them.

Try it: delete the `f.mu.Lock()` / `defer f.mu.Unlock()` lines in `fakeStore` ([handlers_test.go:23](backend/internal/httpapi/handlers_test.go#L23)) and run:

```
$ go test -race -run TestConcurrentRequests ./internal/httpapi/
WARNING: DATA RACE
Read at 0x00c00008b1a0 by goroutine 34:
      handlers_test.go:53     ← reading the bookings map
Previous write at 0x00c00008b1a0 by goroutine 24:
      handlers_test.go:115    ← writing the bookings map
--- FAIL: TestConcurrentRequests
```

It points to the exact lines: one goroutine reads the bookings map while another writes it.

**What it cannot find**, and why that matters here:

- It only sees races in **Go memory**. The double-booking race happens **inside PostgreSQL**, between two separate database connections, so `-race` cannot see it. That bug is caught by a different tool: the concurrency test that counts the results.
- It only finds races in code that **actually runs** during the test. If no test runs two goroutines through a code path at once, a race there goes unreported. That is why `TestConcurrentRequests` exists.
- It slows code down by about 2–20×, so it is used in tests and CI, not in production.

> **Q: What does `go test -race` detect?**
> Data races: unsynchronized concurrent access to the same memory in the Go process, at least one being a write. It reports both stack traces. It does not detect logical races such as two requests double-booking through the database. For that I wrote a test that runs 50 concurrent bookings and checks the outcome. CI runs every test with `-race`.

---

## Bonus: other Go testing tools used here

| Tool | Where | What it shows |
|---|---|---|
| **Fuzzing** (`func FuzzXxx(f *testing.F)`) | [stay_test.go:109](backend/internal/booking/stay_test.go#L109) | Go generates millions of random inputs for `ParseStay`. The test checks it never panics and never accepts a stay that breaks a rule. CI runs it for 15 s on every push |
| **Examples** (`func ExampleXxx()`) | [example_test.go](backend/internal/booking/example_test.go) | Documentation that is compiled and run: `go test` fails if the printed output stops matching the `// Output:` comment |
| **Generics in tests** | `decode[T any]` in [handlers_test.go](backend/internal/httpapi/handlers_test.go) | One helper decodes any JSON response type |
| **Test doubles via a function field** | `Store.newReference` in [store.go](backend/internal/postgres/store.go) | Tests swap the random reference generator for a fixed sequence to force a collision and prove the retry works |

> **Q: How do you make booking references safe?**
> Numeric ids are guessable, so the public API uses an 8-character code from `crypto/rand` (not `math/rand`, which is predictable). The alphabet has 32 characters, so `byte % 32` is unbiased, and it leaves out 0/O and 1/I. A unique constraint catches the rare collision; the store retries with a new code up to 3 times. A test forces the collision with a fake generator.

---

## Bonus: more Go in the newer features

| Feature | Where | Go idea |
|---|---|---|
| **Rate limiter** | [ratelimit.go](backend/internal/ratelimit/ratelimit.go) | A `map` guarded by a `sync.Mutex`; a clock passed in as `func() time.Time` so tests never sleep; a background goroutine (`RunCleanup`) with `time.Ticker` + `select` that **stops when its context is cancelled**. `TestRunCleanup_StopsWhenContextIsCancelled` proves there is no goroutine leak |
| **Middleware chain** | [server.go](backend/internal/httpapi/server.go), [middleware.go](backend/internal/httpapi/middleware.go) | Every middleware is `func(http.Handler) http.Handler`. Request ID → recover → log → headers → timeout → router. The rate limiter wraps only the routes that need it |
| **Values in a context** | `withRequestID` in [middleware.go](backend/internal/httpapi/middleware.go) | `context.WithValue` with an unexported key type (`type ctxKey int`), so no other package can collide with the key |
| **Constant-time compare** | `adminOnly` in [middleware.go](backend/internal/httpapi/middleware.go) | `subtle.ConstantTimeCompare` so the admin token can't be guessed byte by byte from response times |
| **Snapshot transaction** | [stats.go](backend/internal/postgres/stats.go) | `BeginTx` with `RepeatableRead` + `ReadOnly`: four queries, one consistent snapshot |
| **Functional options** | `WithAdminToken`, `WithRateLimit`, `WithTrustProxy` | `NewServer(store, log, opts...)` stays readable as settings grow, and tests turn on only what they need |

> **Q: Your rate limiter keys on the client IP. What goes wrong behind a proxy?**
> Behind nginx every request comes from nginx's IP, so all users would share one bucket. nginx passes the real IP in `X-Real-IP`, and the server reads it only when `TRUST_PROXY=true`. If the server trusted that header without a proxy in front, a client could send a different fake IP each time and never be limited. `TestRateLimit_ProxyHeader` checks both cases.
