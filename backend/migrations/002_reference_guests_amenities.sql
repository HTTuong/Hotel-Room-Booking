-- Public booking reference: guests look up and cancel bookings with this
-- short random code instead of the guessable numeric id.
ALTER TABLE bookings
    ADD COLUMN reference TEXT NOT NULL,
    ADD COLUMN guests    INT  NOT NULL DEFAULT 1 CHECK (guests > 0),
    ADD CONSTRAINT bookings_reference_key UNIQUE (reference);

-- Richer room details for the web page.
ALTER TABLE rooms
    ADD COLUMN description TEXT   NOT NULL DEFAULT '',
    ADD COLUMN amenities   TEXT[] NOT NULL DEFAULT '{}';

-- Speeds up "which rooms fit N guests of type X?" searches.
CREATE INDEX rooms_type_capacity_idx ON rooms (type, capacity);
