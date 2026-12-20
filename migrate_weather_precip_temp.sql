USE defaultdb;

-- Step 2: add precipitation (rain vs. snow vs. fog) and daytime temperature columns
-- to an existing weather_history table. Run once in MySQL 8.
ALTER TABLE weather_history
  ADD COLUMN rain_mm float NULL,
  ADD COLUMN snow_mm float NULL,
  ADD COLUMN rain_hours_pct int NULL,
  ADD COLUMN snow_hours_pct int NULL,
  ADD COLUMN fog_hours_pct int NULL,
  ADD COLUMN temp_avg float NULL;
