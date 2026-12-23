use defaultdb;

create table energy_history (
  reporting_date date,
  energy_kw float,
  PRIMARY KEY (reporting_date)
);

create table weather_history (
    reporting_date date,
    cloudiness int,
    day_minutes int,
    cloudiness_morning int NULL,
    cloudiness_afternoon int NULL,
    uvi_avg float NULL,
    visibility_avg int NULL,
    poor_weather_pct int NULL,
    rain_mm float NULL,
    snow_mm float NULL,
    rain_hours_pct int NULL,
    snow_hours_pct int NULL,
    fog_hours_pct int NULL,
    temp_avg float NULL,
    PRIMARY KEY (reporting_date)
);

create table prediction_history (
    reporting_date date,
    predicted_energy_kw float,
    predicted_low_kw float NULL,
    predicted_high_kw float NULL,
    sample_count int NULL,
    PRIMARY KEY (reporting_date)
);

-- Weather as forecast at job run time (the job also creates this table on first run if permitted).
-- Kept separate from weather_history so models can be trained on what the job actually saw.
create table weather_forecast (
    reporting_date date NOT NULL,
    issued_at datetime NOT NULL,
    hourly_points int NOT NULL,
    cloudiness int NULL,
    day_minutes int NULL,
    cloudiness_morning int NULL,
    cloudiness_afternoon int NULL,
    uvi_avg float NULL,
    visibility_avg int NULL,
    poor_weather_pct int NULL,
    rain_mm float NULL,
    snow_mm float NULL,
    rain_hours_pct int NULL,
    snow_hours_pct int NULL,
    fog_hours_pct int NULL,
    temp_avg float NULL,
    PRIMARY KEY (reporting_date)
);
