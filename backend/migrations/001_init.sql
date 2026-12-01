-- btree_gist lets a GiST index combine a plain equality (room_id =)
-- with a range operator (stay &&) in one exclusion constraint.
CREATE EXTENSION IF NOT EXISTS btree_gist;

CREATE TABLE rooms (
    id                    BIGSERIAL PRIMARY KEY,
    number                TEXT NOT NULL UNIQUE,
    type                  TEXT NOT NULL,
    capacity              INT  NOT NULL CHECK (capacity > 0),
    price_per_night_cents INT  NOT NULL CHECK (price_per_night_cents >= 0)
);

CREATE TABLE bookings (
    id          BIGSERIAL PRIMARY KEY,
    room_id     BIGINT      NOT NULL REFERENCES rooms (id),
    guest_name  TEXT        NOT NULL,
    guest_email TEXT        NOT NULL,
    -- Half-open range [check_in, check_out): a guest checking out on the 12th
    -- does not overlap with a guest checking in on the 12th.
    stay        DATERANGE   NOT NULL CHECK (NOT isempty(stay)),
    total_cents INT         NOT NULL,
    status      TEXT        NOT NULL DEFAULT 'confirmed'
                            CHECK (status IN ('confirmed', 'cancelled')),
    created_at  TIMESTAMPTZ NOT NULL DEFAULT now(),

    -- The core rule of the whole project: no two confirmed bookings for the
    -- same room may have overlapping dates. Postgres enforces this atomically,
    -- so it holds no matter how many requests or API instances run at once.
    CONSTRAINT no_double_booking
        EXCLUDE USING gist (room_id WITH =, stay WITH &&)
        WHERE (status = 'confirmed')
);
