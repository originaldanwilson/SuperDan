# Go Weather CLI

A standalone Go command-line weather tool using the National Weather Service (forecast), Aviation Weather Center (METAR), and Open-Meteo (historical weather). No API keys or third-party Go packages required. Internet access is required when running.

## Build

Requires Go installed on Linux:

```bash
go build -o weather main.go
```

## Examples

```bash
./weather                                 # Current NWS forecast for ZIP 60013
./weather -zip 60601 -days 5             # Multi-day forecast
./weather -lat 42.2114 -lon -88.2381     # Coordinates instead of ZIP
./weather -metar KPWK                    # Recent METAR in airport local time
./weather -metar KORD -utc               # UTC timestamps
./weather -metar KORD -est               # Eastern time (EST/EDT)
./weather -metar KORD -cst               # Central time (CST/CDT)
./weather -metar KORD -pst               # Pacific time (PST/PDT)
./weather -metar KORD -hours 24 -raw     # Raw METAR reports
./weather -date 2024-07-04               # Historical daily summary
./weather -start 2024-07-01 -end 2024-07-07 -hourly
```

## CSV export

Add `-csv filename.csv` to any mode. Console output remains visible, and the CSV file is created or overwritten.

```bash
./weather -days 5 -csv forecast.csv
./weather -metar KORD -hours 24 -csv metar.csv
./weather -start 2024-07-01 -end 2024-07-07 -csv history.csv
./weather -date 2024-07-04 -hourly -csv history.csv
```

Historical `-hourly -csv history.csv` creates **two** files: `history.csv` (hourly observations/reanalysis) and `history_daily.csv` (daily summaries). CSV includes column headers, proper quoting, and blank cells for unavailable measurements. METAR timestamps default to the airport’s local time (including daylight saving time), with UTC available via `-utc`. The `-tz America/Chicago` option overrides timezone detection. Historical hourly times use the location’s local time.

## Notes

- `-days` accepts 1–7; default is the next NWS forecast period.
- `-hours` accepts 1–720 and requires `-metar`.
- `-date` or `-start`/`-end` requests historical data; `-hourly` adds hourly records.
- Historical requests are limited to 366 days per call.
- Open-Meteo historical data are model-based reanalysis, **not direct station observations**.
- NWS forecasts are available for US locations. ZIP lookup uses Zippopotam.us.
- For all flags, run `./weather -h`.

Timezone lookup uses coordinates from the METAR response and Open-Meteo. If coordinates are absent or the timezone service is unavailable, use `-tz America/Chicago` (for Chicago-area stations) or `-utc`.

## American timezone shortcuts (METAR)

METAR defaults to the airport local timezone. Override with `-est`, `-cst`, `-mst`, `-pst`, `-akst`, or `-hst`. All mainland/Alaska shortcuts automatically observe daylight saving time where applicable. Hawaii remains HST year-round. `-utc` shows UTC and `-tz America/Chicago` permits an arbitrary IANA timezone. Only one timezone option may be used per command. Both console and CSV timestamps use the selected timezone.
