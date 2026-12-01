-- A separate, empty database for the integration tests.
-- The tests wipe and recreate its schema on every run, so they never touch your dev data.
CREATE DATABASE booking_test;
