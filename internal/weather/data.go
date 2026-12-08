// SPDX-License-Identifier: MIT

// Package weather fetches the forecast from Open-Meteo or OpenWeatherMap
// and decides whether the automations may water (plan 5.6). Decision,
// cache and outage rules are those of the Node backend
// (src/services/weather.js): rain in the forecast >= threshold or a
// temperature below the minimum blocks watering; without a successful
// update for two hours the automations are suspended.
package weather

import (
	"math"
	"strconv"
)

// Providers.
const (
	OpenMeteo      = "open-meteo"
	OpenWeatherMap = "openweathermap"
)

// Data is the weather as the API returns it (GET /api/weather/complete).
// History, ForecastHourly and DailyForecast exist for Open-Meteo only.
type Data struct {
	Current        Current  `json:"current"`
	Forecast       Forecast `json:"forecast"`
	History        *History `json:"history,omitempty"`
	ForecastHourly *Hourly  `json:"forecastHourly,omitempty"`
	DailyForecast  *[]Day   `json:"dailyForecast,omitempty"`
	Location       string   `json:"location"`
	Timestamp      string   `json:"timestamp"`
	Provider       string   `json:"provider"`
}

// Current weather.
type Current struct {
	Temperature float64 `json:"temperature"`
	Humidity    float64 `json:"humidity"`
	Description string  `json:"description"`
	Icon        string  `json:"icon"`
	Code        int     `json:"code"`
	WindSpeed   float64 `json:"windSpeed"`
	Condition   string  `json:"condition"`
	Emoji       string  `json:"emoji"`
}

// Forecast is the rain forecast; RainAmountForecastMm over the configured
// number of days is the basis of the decision.
type Forecast struct {
	RainProbability      float64   `json:"rainProbability"`
	WillRain             bool      `json:"willRain"`
	RainAmountNext24h    float64   `json:"rainAmountNext24h"`
	RainAmountForecastMm float64   `json:"rainAmountForecastMm"`
	Daily                []float64 `json:"daily"`
}

// History is the rain of the past days (Open-Meteo).
type History struct {
	RainLast24h float64 `json:"rainLast24h"`
	RainLast48h float64 `json:"rainLast48h"`
}

// Hourly is the forecast of the next 24 hours from now as parallel
// arrays; missing values are null.
type Hourly struct {
	Time                     []string   `json:"time"`
	Temperature              []*float64 `json:"temperature"`
	Humidity                 []*float64 `json:"humidity"`
	WindSpeed                []*float64 `json:"windSpeed"`
	Precipitation            []*float64 `json:"precipitation"`
	PrecipitationProbability []*float64 `json:"precipitationProbability"`
	WeatherCode              []*float64 `json:"weatherCode"`
}

// Day of the daily forecast.
type Day struct {
	Date          string  `json:"date"`
	TempMin       float64 `json:"tempMin"`
	TempMax       float64 `json:"tempMax"`
	Precipitation float64 `json:"precipitation"`
	WindSpeedMax  float64 `json:"windSpeedMax"`
	WeatherCode   int     `json:"weatherCode"`
	Emoji         string  `json:"emoji"`
}

// roundJS is JavaScript Math.round: halves round towards +Inf.
func roundJS(x float64) float64 { return math.Floor(x + 0.5) }

// round1 rounds to one decimal like Math.round(x * 10) / 10.
func round1(x float64) float64 { return roundJS(x*10) / 10 }

// jsNumber formats a coordinate like JavaScript's String(number).
func jsNumber(f float64) string { return strconv.FormatFloat(f, 'f', -1, 64) }

type condition struct {
	name  string
	emoji string
	owm   []int
	wmo   []int
}

// conditions maps the codes of both providers to one condition
// (WEATHER_CONDITIONS of the Node backend).
var conditions = []condition{
	{"clear", "☀️", []int{800}, []int{0, 1}},
	{"partly_cloudy", "⛅", []int{801}, []int{2}},
	{"cloudy", "☁️", []int{802, 803, 804}, []int{3}},
	{"fog", "🌫️", []int{701, 741}, []int{45, 48}},
	{"drizzle", "🌦️", []int{300, 301, 302, 310, 311, 312, 313, 314, 321}, []int{51, 53, 55, 56, 57}},
	{"rain", "🌧️", []int{500, 501, 502, 503, 504, 511, 520, 521, 522, 531}, []int{61, 63, 65, 66, 67, 80, 81, 82}},
	{"snow", "🌨️", []int{600, 601, 602, 611, 612, 613, 615, 616, 620, 621, 622}, []int{71, 73, 75, 77, 85, 86}},
	{"thunderstorm", "⛈️", []int{200, 201, 202, 210, 211, 212, 221, 230, 231, 232}, []int{95, 96, 99}},
}

// normalize returns condition and emoji of a provider code; unknown codes
// are "unknown" with 🌤️.
func normalize(code int, provider string) (string, string) {
	for _, c := range conditions {
		codes := c.wmo
		if provider == OpenWeatherMap {
			codes = c.owm
		}
		for _, x := range codes {
			if x == code {
				return c.name, c.emoji
			}
		}
	}
	return "unknown", "🌤️"
}

type wmoInfo struct{ description, icon string }

// wmoCodes are the descriptions of the WMO codes of Open-Meteo.
var wmoCodes = map[int]wmoInfo{
	0: {"Klar", "☀️"}, 1: {"Überwiegend klar", "🌤️"}, 2: {"Teilweise bewölkt", "⛅"}, 3: {"Bedeckt", "☁️"},
	45: {"Nebelig", "🌫️"}, 48: {"Nebel mit Reifablagerung", "🌫️"},
	51: {"Leichter Nieselregen", "🌦️"}, 53: {"Nieselregen", "🌦️"}, 55: {"Starker Nieselregen", "🌧️"},
	61: {"Leichter Regen", "🌧️"}, 63: {"Regen", "🌧️"}, 65: {"Starker Regen", "🌧️"},
	71: {"Leichter Schneefall", "🌨️"}, 73: {"Schneefall", "🌨️"}, 75: {"Starker Schneefall", "🌨️"},
	80: {"Leichte Regenschauer", "🌦️"}, 81: {"Regenschauer", "🌧️"}, 82: {"Starke Regenschauer", "⛈️"},
	95: {"Gewitter", "⛈️"}, 96: {"Gewitter mit Hagel", "⛈️"}, 99: {"Gewitter mit Hagel", "⛈️"},
}

func wmo(code int) wmoInfo {
	if i, ok := wmoCodes[code]; ok {
		return i
	}
	return wmoInfo{"Unbekannt", "🌤️"}
}

// owmIcon is the emoji of an OpenWeatherMap code.
func owmIcon(code int) string {
	for _, c := range conditions {
		for _, x := range c.owm {
			if x == code {
				return c.emoji
			}
		}
	}
	return "🌤️"
}
