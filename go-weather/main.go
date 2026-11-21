package main

import (
	"encoding/csv"
	"encoding/json"
	"flag"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

const userAgent = "GoWeather/2.0 (personal weather CLI)"

type zipResponse struct {
	Places []struct {
		Name      string `json:"place name"`
		State     string `json:"state abbreviation"`
		Latitude  string `json:"latitude"`
		Longitude string `json:"longitude"`
	} `json:"places"`
}
type pointsResponse struct {
	Properties struct {
		Forecast string `json:"forecast"`
	} `json:"properties"`
}
type forecastResponse struct {
	Properties struct {
		Periods []struct {
			Name             string `json:"name"`
			Temperature      int    `json:"temperature"`
			TemperatureUnit  string `json:"temperatureUnit"`
			WindSpeed        string `json:"windSpeed"`
			WindDirection    string `json:"windDirection"`
			ShortForecast    string `json:"shortForecast"`
			DetailedForecast string `json:"detailedForecast"`
		} `json:"periods"`
	} `json:"properties"`
}

func fetch(client *http.Client, url string, dest any) error {
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", userAgent)
	req.Header.Set("Accept", "application/json")
	resp, err := client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("GET %s: %s", url, resp.Status)
	}
	return json.NewDecoder(resp.Body).Decode(dest)
}

// AviationWeather may encode visibility as a number or as a string such as "10+".
type metarVisibility float64

func (v *metarVisibility) UnmarshalJSON(data []byte) error {
	if string(data) == "null" {
		return nil
	}
	var number float64
	if err := json.Unmarshal(data, &number); err == nil {
		*v = metarVisibility(number)
		return nil
	}
	var value string
	if err := json.Unmarshal(data, &value); err != nil {
		return err
	}
	value = strings.TrimSpace(strings.TrimSuffix(value, "+"))
	if value == "" {
		return fmt.Errorf("unrecognized METAR visibility %q", string(data))
	}
	number, err := strconv.ParseFloat(value, 64)
	if err != nil {
		// Some METARs express visibility as a fraction (e.g. "1/2").
		parts := strings.Split(value, "/")
		if len(parts) != 2 {
			return fmt.Errorf("unrecognized METAR visibility %q: %w", value, err)
		}
		numerator, e1 := strconv.ParseFloat(parts[0], 64)
		denominator, e2 := strconv.ParseFloat(parts[1], 64)
		if e1 != nil || e2 != nil || denominator == 0 {
			return fmt.Errorf("unrecognized METAR visibility %q", value)
		}
		number = numerator / denominator
	}
	*v = metarVisibility(number)
	return nil
}
func visibilityFloat(v *metarVisibility) *float64 {
	if v == nil {
		return nil
	}
	n := float64(*v)
	return &n
}

type metarReport struct {
	ICAO       string           `json:"icaoId"`
	Latitude   *float64         `json:"lat"`
	Longitude  *float64         `json:"lon"`
	Raw        string           `json:"rawOb"`
	Observed   int64            `json:"obsTime"`
	Temp       *float64         `json:"temp"`
	Dew        *float64         `json:"dewp"`
	WindDir    *float64         `json:"wdir"`
	WindSpeed  *float64         `json:"wspd"`
	Gust       *float64         `json:"wgst"`
	Visibility *metarVisibility `json:"visib"`
	Altimeter  *float64         `json:"altim"`
	Clouds     []struct {
		Cover string   `json:"cover"`
		Base  *float64 `json:"base"`
	} `json:"clouds"`
}
type historicalResponse struct {
	Error    bool   `json:"error"`
	Reason   string `json:"reason"`
	Timezone string `json:"timezone"`
	Daily    struct {
		Time []string   `json:"time"`
		Max  []*float64 `json:"temperature_2m_max"`
		Min  []*float64 `json:"temperature_2m_min"`
		Rain []*float64 `json:"precipitation_sum"`
		Wind []*float64 `json:"wind_speed_10m_max"`
		Gust []*float64 `json:"wind_gusts_10m_max"`
	} `json:"daily"`
	Hourly struct {
		Time      []string   `json:"time"`
		Temp      []*float64 `json:"temperature_2m"`
		Dew       []*float64 `json:"dew_point_2m"`
		Humidity  []*float64 `json:"relative_humidity_2m"`
		Rain      []*float64 `json:"precipitation"`
		Wind      []*float64 `json:"wind_speed_10m"`
		Direction []*float64 `json:"wind_direction_10m"`
		Pressure  []*float64 `json:"pressure_msl"`
	} `json:"hourly"`
}

func writeCSV(path string, header []string, rows [][]string) error {
	f, err := os.Create(path)
	if err != nil {
		return fmt.Errorf("creating CSV: %w", err)
	}
	w := csv.NewWriter(f)
	if err = w.Write(header); err == nil {
		err = w.WriteAll(rows)
	}
	if err == nil {
		err = w.Error()
	}
	closeErr := f.Close()
	if err != nil {
		return fmt.Errorf("writing CSV: %w", err)
	}
	if closeErr != nil {
		return fmt.Errorf("closing CSV: %w", closeErr)
	}
	fmt.Printf("CSV saved: %s\n", path)
	return nil
}
func csvFloat(v *float64, format string) string {
	if v == nil {
		return ""
	}
	return fmt.Sprintf(format, *v)
}
func csvAt(v []*float64, i int, format string) string {
	if i >= len(v) {
		return ""
	}
	return csvFloat(v[i], format)
}

func val(xs []*float64, i int, format string) string {
	if i >= len(xs) || xs[i] == nil {
		return "N/A"
	}
	return fmt.Sprintf(format, *xs[i])
}
func nullable(x *float64, format string) string {
	if x == nil {
		return "N/A"
	}
	return fmt.Sprintf(format, *x)
}

// stationTimeZone resolves an IANA timezone from coordinates already returned
// by the METAR endpoint, avoiding a separate airport metadata request.
func stationTimeZone(client *http.Client, reports []metarReport) (*time.Location, error) {
	for _, report := range reports {
		if report.Latitude == nil || report.Longitude == nil {
			continue
		}
		q := url.Values{
			"latitude":  {strconv.FormatFloat(*report.Latitude, 'f', 5, 64)},
			"longitude": {strconv.FormatFloat(*report.Longitude, 'f', 5, 64)},
			"timezone":  {"auto"}, "forecast_days": {"1"},
			"current": {"temperature_2m"},
		}
		var result struct {
			Timezone string `json:"timezone"`
		}
		if err := fetch(client, "https://api.open-meteo.com/v1/forecast?"+q.Encode(), &result); err != nil {
			return nil, fmt.Errorf("timezone lookup: %w", err)
		}
		if result.Timezone == "" {
			return nil, fmt.Errorf("timezone lookup returned no timezone")
		}
		return time.LoadLocation(result.Timezone)
	}
	return nil, fmt.Errorf("METAR response lacks airport coordinates")
}

func metarMode(client *http.Client, station string, hours int, raw bool, csvPath string, utc bool, timezone string) error {
	if !regexp.MustCompile(`^[A-Z0-9]{4}$`).MatchString(station) {
		return fmt.Errorf("-metar requires a four-character ICAO station identifier")
	}
	if hours < 1 || hours > 720 {
		return fmt.Errorf("-hours must be between 1 and 720 (30 days)")
	}
	params := url.Values{"ids": {station}, "format": {"json"}, "hours": {strconv.Itoa(hours)}}
	var reports []metarReport
	if err := fetch(client, "https://aviationweather.gov/api/data/metar?"+params.Encode(), &reports); err != nil {
		return fmt.Errorf("retrieving METAR: %w", err)
	}
	if len(reports) == 0 {
		return fmt.Errorf("no METAR observations returned for %s", station)
	}
	loc := time.UTC
	if !utc {
		var err error
		if timezone != "" {
			loc, err = time.LoadLocation(timezone)
		} else {
			loc, err = stationTimeZone(client, reports)
		}
		if err != nil {
			return fmt.Errorf("airport local time unavailable (%v); use -utc or -tz America/Chicago", err)
		}
	}
	observedHeader := "observed_local"
	if utc {
		observedHeader = "observed_utc"
	}
	if csvPath != "" {
		rows := make([][]string, 0, len(reports))
		for _, r := range reports {
			clouds := make([]string, 0, len(r.Clouds))
			for _, c := range r.Clouds {
				clouds = append(clouds, c.Cover+" "+csvFloat(c.Base, "%.0f")+" ft")
			}
			temp, dew, alt := "", "", ""
			if r.Temp != nil {
				temp = fmt.Sprintf("%.1f", *r.Temp*9/5+32)
			}
			if r.Dew != nil {
				dew = fmt.Sprintf("%.1f", *r.Dew*9/5+32)
			}
			if r.Altimeter != nil {
				alt = fmt.Sprintf("%.2f", *r.Altimeter/33.8639)
			}
			rows = append(rows, []string{r.ICAO, time.Unix(r.Observed, 0).In(loc).Format(time.RFC3339), temp, dew, csvFloat(r.WindDir, "%.0f"), csvFloat(r.WindSpeed, "%.0f"), csvFloat(r.Gust, "%.0f"), csvFloat(visibilityFloat(r.Visibility), "%.1f"), alt, strings.Join(clouds, "; "), r.Raw})
		}
		if err := writeCSV(csvPath, []string{"station", observedHeader, "temperature_f", "dew_point_f", "wind_direction_deg", "wind_speed_kt", "wind_gust_kt", "visibility_mi", "altimeter_inhg", "clouds", "raw_metar"}, rows); err != nil {
			return err
		}
	}
	fmt.Printf("METAR observations — %s (past %d hours, %d reports)\n", station, hours, len(reports))
	for _, r := range reports {
		fmt.Println("----------------------------------------")
		fmt.Printf("Observed: %s\n", time.Unix(r.Observed, 0).In(loc).Format("2006-01-02 15:04 MST"))
		if !raw {
			if r.Temp != nil {
				fmt.Printf("Temperature: %.1f°F\n", *r.Temp*9/5+32)
			}
			if r.Dew != nil {
				fmt.Printf("Dew point: %.1f°F\n", *r.Dew*9/5+32)
			}
			fmt.Printf("Wind: %s° at %s kt", nullable(r.WindDir, "%.0f"), nullable(r.WindSpeed, "%.0f"))
			if r.Gust != nil {
				fmt.Printf(" gusting %.0f kt", *r.Gust)
			}
			fmt.Println()
			fmt.Printf("Visibility: %s mi\n", nullable(visibilityFloat(r.Visibility), "%.1f"))
			if r.Altimeter != nil {
				fmt.Printf("Altimeter: %.2f inHg\n", *r.Altimeter/33.8639)
			}
			for _, c := range r.Clouds {
				fmt.Printf("Clouds: %s base %s ft\n", c.Cover, nullable(c.Base, "%.0f"))
			}
		}
		fmt.Printf("Raw: %s\n", r.Raw)
	}
	return nil
}
func historyMode(client *http.Client, latitude, longitude float64, label, start, end string, hourly bool, csvPath string) error {
	first, err := time.Parse("2006-01-02", start)
	if err != nil {
		return fmt.Errorf("invalid start date %q: use YYYY-MM-DD", start)
	}
	last, err := time.Parse("2006-01-02", end)
	if err != nil {
		return fmt.Errorf("invalid end date %q: use YYYY-MM-DD", end)
	}
	if last.Before(first) {
		return fmt.Errorf("end date must not precede start date")
	}
	if last.After(time.Now().UTC()) {
		return fmt.Errorf("historical dates cannot be in the future")
	}
	if last.Sub(first) > 366*24*time.Hour {
		return fmt.Errorf("historical range limited to 366 days per request")
	}
	params := url.Values{
		"latitude": {strconv.FormatFloat(latitude, 'f', 5, 64)}, "longitude": {strconv.FormatFloat(longitude, 'f', 5, 64)},
		"start_date": {start}, "end_date": {end}, "timezone": {"auto"}, "temperature_unit": {"fahrenheit"},
		"wind_speed_unit": {"mph"}, "precipitation_unit": {"inch"},
		"daily": {"temperature_2m_max,temperature_2m_min,precipitation_sum,wind_speed_10m_max,wind_gusts_10m_max"},
	}
	if hourly {
		params.Set("hourly", "temperature_2m,dew_point_2m,relative_humidity_2m,precipitation,wind_speed_10m,wind_direction_10m,pressure_msl")
	}
	var data historicalResponse
	if err := fetch(client, "https://archive-api.open-meteo.com/v1/archive?"+params.Encode(), &data); err != nil {
		return fmt.Errorf("retrieving historical weather: %w", err)
	}
	if data.Error {
		return fmt.Errorf("Open-Meteo: %s", data.Reason)
	}
	if len(data.Daily.Time) == 0 {
		return fmt.Errorf("no historical data available; recent days may not yet be published")
	}
	if csvPath != "" {
		rows := [][]string{}
		if hourly {
			for i, t := range data.Hourly.Time {
				rows = append(rows, []string{t, csvAt(data.Hourly.Temp, i, "%.1f"), csvAt(data.Hourly.Dew, i, "%.1f"), csvAt(data.Hourly.Humidity, i, "%.0f"), csvAt(data.Hourly.Rain, i, "%.2f"), csvAt(data.Hourly.Wind, i, "%.1f"), csvAt(data.Hourly.Direction, i, "%.0f"), csvAt(data.Hourly.Pressure, i, "%.1f")})
			}
			if err := writeCSV(csvPath, []string{"local_time", "temperature_f", "dew_point_f", "relative_humidity_pct", "precipitation_in", "wind_speed_mph", "wind_direction_deg", "pressure_hpa"}, rows); err != nil {
				return err
			}
			dailyPath := strings.TrimSuffix(csvPath, ".csv") + "_daily.csv"
			dailyRows := [][]string{}
			for i, d := range data.Daily.Time {
				dailyRows = append(dailyRows, []string{d, csvAt(data.Daily.Max, i, "%.1f"), csvAt(data.Daily.Min, i, "%.1f"), csvAt(data.Daily.Rain, i, "%.2f"), csvAt(data.Daily.Wind, i, "%.1f"), csvAt(data.Daily.Gust, i, "%.1f")})
			}
			if err := writeCSV(dailyPath, []string{"date", "high_f", "low_f", "precipitation_in", "max_wind_mph", "max_gust_mph"}, dailyRows); err != nil {
				return err
			}
		} else {
			for i, d := range data.Daily.Time {
				rows = append(rows, []string{d, csvAt(data.Daily.Max, i, "%.1f"), csvAt(data.Daily.Min, i, "%.1f"), csvAt(data.Daily.Rain, i, "%.2f"), csvAt(data.Daily.Wind, i, "%.1f"), csvAt(data.Daily.Gust, i, "%.1f")})
			}
			if err := writeCSV(csvPath, []string{"date", "high_f", "low_f", "precipitation_in", "max_wind_mph", "max_gust_mph"}, rows); err != nil {
				return err
			}
		}
	}
	fmt.Printf("Historical weather — %s (%s through %s)\nSource: Open-Meteo reanalysis; time zone: %s\n", label, start, end, data.Timezone)
	for i, d := range data.Daily.Time {
		fmt.Printf("%s  High %s°F  Low %s°F  Precip %s in  Max wind %s mph  Gust %s mph\n", d, val(data.Daily.Max, i, "%.1f"), val(data.Daily.Min, i, "%.1f"), val(data.Daily.Rain, i, "%.2f"), val(data.Daily.Wind, i, "%.1f"), val(data.Daily.Gust, i, "%.1f"))
	}
	if hourly {
		fmt.Println("\nHourly weather (local station time; pressure in hPa):")
		fmt.Println("Time              Temp°F Dew°F RH% Rain(in) Wind(mph) Dir° Pressure")
		for i, t := range data.Hourly.Time {
			fmt.Printf("%-17s %6s %5s %3s %8s %9s %4s %8s\n", t, val(data.Hourly.Temp, i, "%.1f"), val(data.Hourly.Dew, i, "%.1f"), val(data.Hourly.Humidity, i, "%.0f"), val(data.Hourly.Rain, i, "%.2f"), val(data.Hourly.Wind, i, "%.1f"), val(data.Hourly.Direction, i, "%.0f"), val(data.Hourly.Pressure, i, "%.1f"))
		}
	}
	return nil
}
func run() error {
	zip := flag.String("zip", "60013", "US ZIP code (default: 60013)")
	days := flag.Int("days", 1, "number of forecast days (1-7; default: 1)")
	metar := flag.String("metar", "", "ICAO airport identifier for METAR observations (e.g. KPWK)")
	hours := flag.Int("hours", 1, "hours of METAR observations (1-720; default: 1)")
	raw := flag.Bool("raw", false, "display raw METAR reports without decoded fields")
	utc := flag.Bool("utc", false, "display METAR timestamps in UTC instead of airport local time")
	tz := flag.String("tz", "", "override airport timezone with IANA zone (e.g. America/Chicago)")
	est := flag.Bool("est", false, "Eastern time (EST/EDT automatically)")
	cst := flag.Bool("cst", false, "Central time (CST/CDT automatically)")
	mst := flag.Bool("mst", false, "Mountain time (MST/MDT automatically)")
	pst := flag.Bool("pst", false, "Pacific time (PST/PDT automatically)")
	akst := flag.Bool("akst", false, "Alaska time (AKST/AKDT automatically)")
	hst := flag.Bool("hst", false, "Hawaii time (HST, no daylight saving)")
	date := flag.String("date", "", "historical date (YYYY-MM-DD)")
	start := flag.String("start", "", "historical range start (YYYY-MM-DD)")
	end := flag.String("end", "", "historical range end (YYYY-MM-DD)")
	csvPath := flag.String("csv", "", "write CSV file to this path (historical -hourly also writes _daily.csv)")
	hourly := flag.Bool("hourly", false, "include hourly historical weather alongside daily summaries")
	lat := flag.Float64("lat", 0, "latitude; requires -lon")
	lon := flag.Float64("lon", 0, "longitude; requires -lat")
	flag.Usage = func() {
		fmt.Fprintf(flag.CommandLine.Output(), "Usage: %s [-zip ZIP | -lat LAT -lon LON] [-days 1-7 | -date YYYY-MM-DD | -start DATE -end DATE]\n       %s -metar KPWK [-hours 24] [-raw]\n\n", os.Args[0], os.Args[0])
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() != 0 {
		return fmt.Errorf("unexpected positional arguments: %v (use -h for help)", flag.Args())
	}
	zoneFlags := []struct {
		enabled bool
		zone    string
	}{
		{*est, "America/New_York"}, {*cst, "America/Chicago"},
		{*mst, "America/Denver"}, {*pst, "America/Los_Angeles"},
		{*akst, "America/Anchorage"}, {*hst, "Pacific/Honolulu"},
	}
	selectedZones := 0
	selectedZone := *tz
	for _, zone := range zoneFlags {
		if zone.enabled {
			selectedZones++
			selectedZone = zone.zone
		}
	}
	if selectedZones > 1 || (selectedZones > 0 && (*tz != "" || *utc)) || (*utc && *tz != "") {
		return fmt.Errorf("choose only one timezone option: -utc, -tz, -est, -cst, -mst, -pst, -akst or -hst")
	}
	if *metar != "" {
		if *date != "" || *start != "" || *end != "" || *hourly {
			return fmt.Errorf("METAR and historical options cannot be combined")
		}
		return metarMode(&http.Client{Timeout: 20 * time.Second}, strings.ToUpper(*metar), *hours, *raw, *csvPath, *utc, selectedZone)
	}
	if *hours != 1 || *raw || *utc || *tz != "" || selectedZones > 0 {
		return fmt.Errorf("METAR observation and timezone flags require -metar")
	}
	if *date != "" && (*start != "" || *end != "") {
		return fmt.Errorf("use either -date or -start/-end")
	}
	if (*start == "") != (*end == "") {
		return fmt.Errorf("-start and -end must be specified together")
	}
	historical := *date != "" || *start != ""
	if *hourly && !historical {
		return fmt.Errorf("-hourly requires -date or -start/-end")
	}
	if historical && *days != 1 {
		return fmt.Errorf("-days is for forecasts, not historical weather")
	}
	if *days < 1 || *days > 7 {
		return fmt.Errorf("-days must be between 1 and 7")
	}
	client := &http.Client{Timeout: 15 * time.Second}
	var latitude, longitude float64
	var label string
	latSet, lonSet := false, false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "lat" {
			latSet = true
		}
		if f.Name == "lon" {
			lonSet = true
		}
	})
	if latSet != lonSet {
		return fmt.Errorf("-lat and -lon must be specified together")
	}
	if latSet {
		if latitude = *lat; latitude < -90 || latitude > 90 {
			return fmt.Errorf("latitude must be between -90 and 90")
		}
		if longitude = *lon; longitude < -180 || longitude > 180 {
			return fmt.Errorf("longitude must be between -180 and 180")
		}
		label = fmt.Sprintf("%.4f, %.4f", latitude, longitude)
	} else {
		if !regexp.MustCompile(`^[0-9]{5}$`).MatchString(*zip) {
			return fmt.Errorf("ZIP must contain exactly five digits")
		}
		var location zipResponse
		if err := fetch(client, "https://api.zippopotam.us/us/"+*zip, &location); err != nil {
			return fmt.Errorf("resolving ZIP %s: %w", *zip, err)
		}
		if len(location.Places) == 0 {
			return fmt.Errorf("no location found for ZIP %s", *zip)
		}
		place := location.Places[0]
		if _, err := fmt.Sscan(place.Latitude, &latitude); err != nil {
			return fmt.Errorf("invalid latitude from ZIP service: %w", err)
		}
		if _, err := fmt.Sscan(place.Longitude, &longitude); err != nil {
			return fmt.Errorf("invalid longitude from ZIP service: %w", err)
		}
		label = fmt.Sprintf("%s, %s (%s)", place.Name, place.State, *zip)
	}
	if historical {
		from, to := *start, *end
		if *date != "" {
			from, to = *date, *date
		}
		return historyMode(client, latitude, longitude, label, from, to, *hourly, *csvPath)
	}
	var points pointsResponse
	if err := fetch(client, fmt.Sprintf("https://api.weather.gov/points/%.4f,%.4f", latitude, longitude), &points); err != nil {
		return fmt.Errorf("locating NWS forecast grid: %w", err)
	}
	if points.Properties.Forecast == "" {
		return fmt.Errorf("NWS returned no forecast URL (NWS forecasts cover US locations)")
	}
	var forecast forecastResponse
	if err := fetch(client, points.Properties.Forecast, &forecast); err != nil {
		return fmt.Errorf("retrieving NWS forecast: %w", err)
	}
	if len(forecast.Properties.Periods) == 0 {
		return fmt.Errorf("NWS returned no forecast periods")
	}
	// NWS provides alternating daytime and nighttime forecast periods.
	// For the default one-day view, preserve the original single-period output.
	count := 1
	if *days > 1 {
		count = *days * 2
	}
	if count > len(forecast.Properties.Periods) {
		count = len(forecast.Properties.Periods)
	}
	if *csvPath != "" {
		rows := [][]string{}
		for _, p := range forecast.Properties.Periods[:count] {
			rows = append(rows, []string{label, p.Name, strconv.Itoa(p.Temperature), p.TemperatureUnit, p.ShortForecast, p.WindDirection, p.WindSpeed, p.DetailedForecast})
		}
		if err := writeCSV(*csvPath, []string{"location", "period", "temperature", "temperature_unit", "conditions", "wind_direction", "wind_speed", "detailed_forecast"}, rows); err != nil {
			return err
		}
	}
	fmt.Printf("%s — Forecast\n", label)
	for i, p := range forecast.Properties.Periods[:count] {
		if i > 0 {
			fmt.Println("\n----------------------------------------")
		}
		fmt.Printf("Period: %s\nTemperature: %d°%s\nConditions: %s\nWind: %s %s\n\n%s\n", p.Name, p.Temperature, p.TemperatureUnit, p.ShortForecast, p.WindDirection, p.WindSpeed, p.DetailedForecast)
	}
	return nil
}
func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "Error:", err)
		os.Exit(1)
	}
}
