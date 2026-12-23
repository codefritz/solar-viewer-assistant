# How the daily energy prediction works

The daily job predicts the day's energy yield in kWh in two steps: it reduces the OpenWeather
hourly forecast to a few daytime figures, then averages the yield of the most similar past days.
Code: `modules/weather/weather.go` (step 1), `modules/analytics/analytics.go` (step 2).

## 1. Weather summary

`weather.FetchWeather()` calls OpenWeather One Call 3.0 for a fixed point in Pankow, Berlin, and keeps only
the hourly points between today's sunrise and sunset. From them it computes (`domain.Weather`):

| Value | Meaning |
|---|---|
| `Cloudiness` | mean cloud cover over the daytime hours |
| `CloudinessMorning` | sunrise to solar noon (the east-facing modules) |
| `CloudinessAfternoon` | solar noon to sunset (the west-facing modules) |
| `VisibilityAvg` | mean visibility in metres (max 10000) |
| `PoorWeatherPct` | share of hours whose weather code is below 800 (storm, drizzle, rain, snow, fog) |
| `RainHoursPct`, `SnowHoursPct`, `FogHoursPct` | share of hours per condition (codes 200-599, 600-699, 700-799) |
| `RainMM`, `SnowMM` | summed hourly precipitation |
| `UVIAvg`, `TempAvg` | mean UV index and temperature in °C |
| `DayTimeMinutes` | sunset minus sunrise |
| `HourlyPoints` | number of daytime hourly points the values are based on |

With no hourly points left (for example a run after sunset), cloudiness falls back to the daily value
and the other values stay empty.

## 2. Energy prediction (distance-weighted k-NN)

`analytics.ForecastDailyEnergy()`:

1. **Candidates.** Days from `energy_history` joined with `weather_history` where `energy_kw > 0`,
   cloudiness is within 40 points and daylight is within 75 minutes of today.
2. **Distance.** A weighted squared distance over several features, each divided by a scale so that a
   typical difference counts as one:

   | Feature | Scale | Weight |
   |---|---|---|
   | cloudiness | 15 % | 1.0 |
   | daylight minutes | 45 min | 1.0 |
   | morning cloudiness | 20 % | 0.5 |
   | afternoon cloudiness | 20 % | 0.5 |
   | poor-weather share | 25 % | 0.75 |
   | visibility | 2500 m | 0.5 |

   The detail features count only when both days have values. The sum is divided by the weight of the features
   actually used, so rows with NULL details are neither favoured nor penalised.
3. **Result.** The 15 closest days are averaged with Gaussian weights `exp(-0.5 × distance)`.
   The range is the 25th and 75th percentile of the energy of those 15 days. The sample count is stored too.

Not used in matching: UV index (historic values only exist for about 5 days), rain and snow mm, fog share,
temperature. They are stored for later use. For precipitation, prefer the hour shares over `snow_mm`,
because OpenWeather often reports `snow_mm = 0` on snow days.

## 3. Fallback

With no matching days or a DB error, `fallbackPredictEnergy` runs:

```
seasonal    = clamp((daylight - 455) / (1015 - 455), 0, 1)
clearSkyKWh = 6 + 84 * seasonal^1.5
prediction  = clearSkyKWh * (1 - 0.75 * cloudiness / 100)
```

It is tuned for a 40-module east/west array.

## Storage and output

- The prediction goes to `prediction_history` (low, high, sample count) to be compared with `energy_history` later.
- The weather the job saw at run time is archived in `weather_forecast` (with `issued_at` and
  `hourly_points`). A rerun only replaces a day's row when it has at least as many hourly points.
  Training models on this table avoids the gap between observed history and the forecast used in production.
- `telegram.SendWeatherOutlook` sends the weather and the expected kWh.

## Known limits

- `energy_kw > 0` also excludes genuine zero-energy snow days.
- `weather_history` for days the job ran holds the weather forecast at run time. Only backfilled days hold values from
  `timemachine`. A late rerun of the day can overwrite the row with fewer hourly points.
- The `ml/` folder holds an offline experiment that compares this k-NN with scikit-learn models.
