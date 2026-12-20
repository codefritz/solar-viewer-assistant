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