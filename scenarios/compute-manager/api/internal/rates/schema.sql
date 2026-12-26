-- The European Central Bank's reference rates, one row for each currency and
-- day. How much of the currency one euro buys.
CREATE TABLE IF NOT EXISTS exchange_rates (
  day TEXT NOT NULL,
  currency TEXT NOT NULL,
  per_euro TEXT NOT NULL,
  PRIMARY KEY (day, currency)
);
