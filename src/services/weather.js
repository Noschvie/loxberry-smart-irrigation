// weather.js

const { getConfig } = require('../config/loader');
const { writeWeatherLog } = require('../database/queries');

// Constants
const CONST_OpenWeatherMap = 'openweathermap';
const CONST_OpenMeteo = 'open-meteo';

const WEATHER_CACHE_TTL_MS = 20 * 60 * 1000; // 20 Minuten
const WEATHER_OUTAGE_GRACE_MS = 2 * 60 * 60 * 1000;
const GEO_CACHE_TTL_MS = 7 * 24 * 60 * 60 * 1000; // 7 Tage
const GEO_CACHE_COORD_PRECISION = 4; // ~11m Genauigkeit, reicht für Ortsname
const geoCache = new Map(); // key -> { value: string, expiresAt: number }

const WEATHER_CONDITIONS = {
    clear: { emoji: '☀️', owm_codes: [800], wmo_codes: [0, 1] },
    partly_cloudy: { emoji: '⛅', owm_codes: [801], wmo_codes: [2] },
    cloudy: { emoji: '☁️', owm_codes: [802, 803, 804], wmo_codes: [3] },
    fog: { emoji: '🌫️', owm_codes: [701, 741], wmo_codes: [45, 48] },
    drizzle: { emoji: '🌦️', owm_codes: [300, 301, 302, 310, 311, 312, 313, 314, 321], wmo_codes: [51, 53, 55, 56, 57] },
    rain: { emoji: '🌧️', owm_codes: [500, 501, 502, 503, 504, 511, 520, 521, 522, 531], wmo_codes: [61, 63, 65, 66, 67, 80, 81, 82] },
    snow: { emoji: '🌨️', owm_codes: [600, 601, 602, 611, 612, 613, 615, 616, 620, 621, 622], wmo_codes: [71, 73, 75, 77, 85, 86] },
    thunderstorm: { emoji: '⛈️', owm_codes: [200, 201, 202, 210, 211, 212, 221, 230, 231, 232], wmo_codes: [95, 96, 99] }
};

let weatherCache = null;
let weatherCacheTime = null;
let lastSuccessfulWeatherUpdate = null;
let failureSince = null;
let lastWeatherError = null;
let suspensionLogged = false;
let outageLimitLogged = false;

// ============================================
// Weather functions
// ============================================

function clearWeatherCache() {
    weatherCache = null;
    weatherCacheTime = null;
    lastSuccessfulWeatherUpdate = null;
    failureSince = null;
    lastWeatherError = null;
    suspensionLogged = false;
    outageLimitLogged = false;
}

function buildGeoCacheKey(lat, lon) {
    const latKey = Number(lat).toFixed(GEO_CACHE_COORD_PRECISION);
    const lonKey = Number(lon).toFixed(GEO_CACHE_COORD_PRECISION);
    return `${latKey},${lonKey}`;
}

function getCoordinates(weatherConfig) {
    return {
        latitude: Number(weatherConfig.location?.latitude ?? weatherConfig.lat),
        longitude: Number(weatherConfig.location?.longitude ?? weatherConfig.lon)
    };
}

function getForecastDays(weatherConfig) {
    const days = Number(weatherConfig.rain?.forecastDays ?? 1);
    return Number.isInteger(days) && days > 0 ? Math.min(days, 5) : 1;
}

async function getLocationNameCached(lat, lon) {
    const key = buildGeoCacheKey(lat, lon);
    const now = Date.now();

    const cached = geoCache.get(key);
    if (cached && cached.expiresAt > now) {
        // console.log(`📍 Geocoding: Cache hit (${key})`);
        return cached.value;
    }

    let locationName = 'Standort';
    try {
        const geoUrl = `https://nominatim.openstreetmap.org/reverse?lat=${lat}&lon=${lon}&format=json&accept-language=de`;
        const geoResponse = await fetch(geoUrl, {
            signal: AbortSignal.timeout(5000),
            headers: { 'User-Agent': 'LoxBerry-Irrigation' }
        });

        if (geoResponse.ok) {
            const data = await geoResponse.json();
            if (data && data.address) {
                const addr = data.address;
                locationName = addr.city || addr.town || addr.village || addr.suburb || 'Standort';
            }
        }
    } catch (_) {
        console.log('⚠️ Reverse Geocoding fehlgeschlagen, verwende Standard');
    }

    console.log(`📍 Geocoding: Cache miss, API call (${key} → ${locationName})`);

    geoCache.set(key, { value: locationName, expiresAt: now + GEO_CACHE_TTL_MS });
    return locationName;
}

function getWeatherIconFromOWM(weatherEntry) {
    const code = weatherEntry.id;

    // OpenWeatherMap Code → Emoji-Mapping
    for (const data of Object.values(WEATHER_CONDITIONS)) {
        if (data.owm_codes.includes(code)) {
            return data.emoji;
        }
    }

    console.warn(`⚠️ OpenWeatherMap Code ${code} nicht in WEATHER_CONDITIONS gemappt, verwende Fallback`);
    return '🌤️'; // Fallback
}

function getWeatherInfo(weatherData, provider) {
    let code, description, icon;

    if (provider === CONST_OpenMeteo) {
        code = weatherData.current.weather_code;
        const info = getWeatherInfoFromCode(code);
        return {
            code,
            description: info.description,
            icon: info.icon,
            provider: CONST_OpenMeteo
        };
    }
    else if (provider === CONST_OpenWeatherMap) {
        const weatherEntry = weatherData?.weather?.[0];

        code = weatherEntry?.id;
        description = weatherEntry?.description;
        icon = weatherEntry ? getWeatherIconFromOWM(weatherEntry) : '❓';

        return {
            code,
            description,
            icon,
            provider: CONST_OpenWeatherMap
        };
    }

    return { code: 0, description: 'Unbekannt', icon: '🌤️', provider: 'unknown' };
}

// Universelle Konvertierungs-Funktion
function normalizeWeatherCode(code, provider) {
    if (provider === CONST_OpenWeatherMap) {
        // OpenWeatherMap Code → Condition
        for (const [condition, data] of Object.entries(WEATHER_CONDITIONS)) {
            if (data.owm_codes.includes(code)) {
                return { condition, emoji: data.emoji, code };
            }
        }
        console.warn(`⚠️ OpenWeatherMap Code ${code} nicht gemappt, verwende 'unknown'`);
    } else if (provider === CONST_OpenMeteo) {
        // WMO Code → Condition
        for (const [condition, data] of Object.entries(WEATHER_CONDITIONS)) {
            if (data.wmo_codes.includes(code)) {
                return { condition, emoji: data.emoji, code };
            }
        }
        console.warn(`⚠️ OpenMeteo Code ${code} nicht gemappt, verwende 'unknown'`);
    }

    return { condition: 'unknown', emoji: '🌤️', code };
}

function getWeatherInfoFromCode(code) {
    const weatherCodes = {
        0: { description: 'Klar', icon: '☀️' },
        1: { description: 'Überwiegend klar', icon: '🌤️' },
        2: { description: 'Teilweise bewölkt', icon: '⛅' },
        3: { description: 'Bedeckt', icon: '☁️' },
        45: { description: 'Nebelig', icon: '🌫️' },
        48: { description: 'Nebel mit Reifablagerung', icon: '🌫️' },
        51: { description: 'Leichter Nieselregen', icon: '🌦️' },
        53: { description: 'Nieselregen', icon: '🌦️' },
        55: { description: 'Starker Nieselregen', icon: '🌧️' },
        61: { description: 'Leichter Regen', icon: '🌧️' },
        63: { description: 'Regen', icon: '🌧️' },
        65: { description: 'Starker Regen', icon: '🌧️' },
        71: { description: 'Leichter Schneefall', icon: '🌨️' },
        73: { description: 'Schneefall', icon: '🌨️' },
        75: { description: 'Starker Schneefall', icon: '🌨️' },
        80: { description: 'Leichte Regenschauer', icon: '🌦️' },
        81: { description: 'Regenschauer', icon: '🌧️' },
        82: { description: 'Starke Regenschauer', icon: '⛈️' },
        95: { description: 'Gewitter', icon: '⛈️' },
        96: { description: 'Gewitter mit Hagel', icon: '⛈️' },
        99: { description: 'Gewitter mit Hagel', icon: '⛈️' }
    };

    if (!weatherCodes[code]) {
        console.warn(`⚠️ Code ${code} nicht in weatherCodes gefunden, verwende Fallback`);
    }

    return weatherCodes[code] || { description: 'Unbekannt', icon: '🌤️' };
}

async function fetchWeatherData() {
    const config = getConfig();
    const weatherConfig = config.weather || {};

    // Cache-Prüfung mit zentraler Konstante
    const now = Date.now();
    if (weatherCache && weatherCacheTime && (now - weatherCacheTime < WEATHER_CACHE_TTL_MS)) {
        return weatherCache;
    }

    const provider = weatherConfig.provider ?? CONST_OpenMeteo;

    try {
        const latitude = weatherConfig.location?.latitude ?? weatherConfig.lat;
        const longitude = weatherConfig.location?.longitude ?? weatherConfig.lon;
        if (!Number.isFinite(Number(latitude)) || Number(latitude) < -90 || Number(latitude) > 90 ||
            !Number.isFinite(Number(longitude)) || Number(longitude) < -180 || Number(longitude) > 180) {
            throw new Error('Wetterstandort ist ungültig');
        }
        if (provider !== CONST_OpenMeteo && provider !== CONST_OpenWeatherMap) {
            throw new Error(`Unbekannter Wetter-Provider: ${provider}`);
        }

        let weatherData;

        if (provider === CONST_OpenMeteo) {
            weatherData = await fetchOpenMeteoWeather(config);
        } else if (provider === CONST_OpenWeatherMap) {
            weatherData = await fetchOpenWeatherMapWeather(config);
        }

        validateWeatherData(weatherData);

        // Schreibe Wetter-Daten in die Datenbank über Query-Interface
        try {
            await writeWeatherLog(
                weatherData.current.temperature,
                weatherData.current.humidity,
                weatherData.forecast.rainProbability,
                weatherData.current.windSpeed,
                weatherData.current.description
            );
        } catch (error) {
            console.error('❌ Wetterdaten konnten nicht protokolliert werden:', error.message);
        }

        weatherCache = weatherData;
        weatherCacheTime = Date.now();
        lastSuccessfulWeatherUpdate = new Date().toISOString();
        const recovered = failureSince !== null;
        failureSince = null;
        lastWeatherError = null;
        suspensionLogged = false;
        outageLimitLogged = false;
        console.log(recovered ? '✅ Weather Service wieder verfügbar' : '✅ Weather update successful');

        return weatherData;
    } catch (error) {
        if (failureSince === null) failureSince = now;
        lastWeatherError = error.message;
        console.error('❌ Weather Service Fehler:', error.message);
        return weatherCache;
    }
}

function validateWeatherData(weatherData) {
    if (!weatherData || !Number.isFinite(weatherData.current?.temperature)) {
        throw new Error('Ungültige Wetterantwort: aktuelle Temperatur fehlt');
    }
    if (!Number.isFinite(weatherData.forecast?.rainAmountNext24h) ||
        !Number.isFinite(weatherData.forecast?.rainAmountForecastMm)) {
        throw new Error('Ungültige Wetterantwort: Niederschlagsprognose fehlt');
    }
}

async function fetchOpenMeteoWeather(config) {
    const { latitude: lat, longitude: lon } = getCoordinates(config.weather);
    const forecastDays = getForecastDays(config.weather);

    // Two days of history support the weather dashboard; forecast horizon is configurable.
    const url = `https://api.open-meteo.com/v1/forecast?latitude=${lat}&longitude=${lon}&current=weather_code,temperature_2m,relative_humidity_2m,wind_speed_10m&hourly=weather_code,temperature_2m,relative_humidity_2m,wind_speed_10m,precipitation,precipitation_probability&daily=weather_code,temperature_2m_max,temperature_2m_min,precipitation_sum,wind_speed_10m_max&past_days=2&forecast_days=${Math.max(forecastDays + 1, 4)}&timezone=auto`;

    const response = await fetch(url, { signal: AbortSignal.timeout(10000) });
    if (!response.ok) {
        throw new Error(`HTTP ${response.status}`);
    }
    const data = await response.json();
    if (!Number.isFinite(data.current?.temperature_2m) ||
        !Array.isArray(data.hourly?.time) ||
        !Array.isArray(data.hourly?.precipitation) ||
        !Array.isArray(data.hourly?.precipitation_probability)) {
        throw new Error('Ungültige Open-Meteo-Antwort: Pflichtfelder fehlen');
    }
    const startIndex = data.hourly.time.findIndex(time => new Date(time).getTime() >= Date.now());
    const forecastPrecipitation = data.hourly.precipitation.slice(startIndex, startIndex + forecastDays * 24);
    if (startIndex < 0 || forecastPrecipitation.length < forecastDays * 24 ||
        !forecastPrecipitation.every(Number.isFinite)) {
        throw new Error('Ungültige Open-Meteo-Antwort: Niederschlagswerte fehlen');
    }

    let rainToday = 0;
    let rainTomorrow = 0;
    let rainDay3 = 0;
    let rainDay4 = 0;

    // Regenwahrscheinlichkeit für 3 Tage berechnen (nur Zukunft)
    if (data.hourly && data.hourly.precipitation_probability) {
        const probs = data.hourly.precipitation_probability;

        const today = probs.slice(startIndex, startIndex + 24).filter(Number.isFinite);
        rainToday = today.length > 0 ? Math.max(...today) : 0;

        const tomorrow = probs.slice(startIndex + 24, startIndex + 48).filter(Number.isFinite);
        rainTomorrow = tomorrow.length > 0 ? Math.max(...tomorrow) : 0;

        const day3 = probs.slice(startIndex + 48, startIndex + 72).filter(Number.isFinite);
        rainDay3 = day3.length > 0 ? Math.max(...day3) : 0;

        const day4 = probs.slice(startIndex + 72, startIndex + 96).filter(Number.isFinite);
        rainDay4 = day4.length > 0 ? Math.max(...day4) : 0;
    }

    // Finde den aktuellen Zeitpunkt dynamisch
    // Berechne Regenmenge der letzten 24h/48h sowie der kommenden 24h (ab jetzt)
    let rainLast24h = 0;
    let rainLast48h = 0;
    let rainAmountNext24h = 0;
    let rainAmountForecastMm = 0;

    if (data.hourly && data.hourly.precipitation) {
        const precip = data.hourly.precipitation;

        // Letzte 24h: von Index 24 bis 48 (vor "jetzt")
        rainLast24h = precip.slice(24, 48).reduce((sum, val) => sum + (val || 0), 0);

        // Letzte 48h: von Index 0 bis 48
        rainLast48h = precip.slice(0, 48).reduce((sum, val) => sum + (val || 0), 0);

        // Prognostizierte Regenmenge der nächsten 24h ab jetzt (rollierendes Fenster,
        // nicht der Kalendertag!)
        rainAmountNext24h = precip.slice(startIndex, startIndex + 24).reduce((sum, val) => sum + (val || 0), 0);
        rainAmountForecastMm = precip.slice(startIndex, startIndex + forecastDays * 24)
            .reduce((sum, val) => sum + (val || 0), 0);
    }

    // console.log(`🕐 Aktueller Index: ${startIndex}, Zeit: ${data.hourly.time[startIndex]}`);

    const weatherInfo = getWeatherInfo(data, CONST_OpenMeteo);
    const normalized = normalizeWeatherCode(data.current.weather_code, CONST_OpenMeteo);
    const locationName = await getLocationNameCached(lat, lon);
    const currentTimestamp = new Date().toISOString();

    // Tägliche Vorhersage erstellen
    const dailyForecast = [];
    if (data.daily && data.daily.time) {
        const today = new Date().toISOString().split('T')[0]; // Format: "2026-02-23"

        for (let i = 0; i < data.daily.time.length; i++) {
            const date = data.daily.time[i];

            // Nur heutige und zukünftige Tage einschließen
            if (date >= today) {
                const weatherCode = data.daily.weather_code[i];
                const weatherCodeInfo = getWeatherInfoFromCode(weatherCode);

                dailyForecast.push({
                    date: date,
                    tempMin: Math.round(data.daily.temperature_2m_min[i] * 10) / 10,
                    tempMax: Math.round(data.daily.temperature_2m_max[i] * 10) / 10,
                    precipitation: Math.round(data.daily.precipitation_sum[i] * 10) / 10,
                    windSpeedMax: Math.round(data.daily.wind_speed_10m_max[i]),
                    weatherCode: weatherCode,
                    emoji: weatherCodeInfo.icon
                });
            }
        }
    }

    // console.log(`🌤️ Wetter aktualisiert (fetchOpenMeteoWeather, ${CONST_OpenMeteo}): ${result.current.temperature}°C, Regenwahrscheinlichkeit: ${result.forecast.rainProbability}%`);

    return {
        current: {
            temperature: data.current.temperature_2m,
            humidity: data.current.relative_humidity_2m,
            description: weatherInfo.description,
            icon: weatherInfo.icon,
            code: weatherInfo.code,
            windSpeed: Math.round(data.current.wind_speed_10m),
            condition: normalized.condition,
            emoji: normalized.emoji
        },
        forecast: {
            rainProbability: Math.round(rainToday),
            willRain: rainToday >= 50,
            // Prognostizierte Regenmenge (mm) der nächsten 24h ab jetzt – Basis für die
            // Bewässerungsentscheidung (siehe shouldSkipWateringDueToWeather)
            rainAmountNext24h: Math.round(rainAmountNext24h * 10) / 10,
            rainAmountForecastMm: rainAmountForecastMm,
            daily: [
                Math.round(rainToday),
                Math.round(rainTomorrow),
                Math.round(rainDay3),
                Math.round(rainDay4)
            ]
        },
        // Historische Regenmenge
        history: {
            // 1 Dezimalstelle
            rainLast24h: Math.round(rainLast24h * 10) / 10,
            rainLast48h: Math.round(rainLast48h * 10) / 10
        },
        // Vorhersage: Nächste 24 Stunden ab jetzt
        forecastHourly: {
            time: data.hourly.time.slice(startIndex, startIndex + 24),
            temperature: data.hourly.temperature_2m.slice(startIndex, startIndex + 24),
            humidity: data.hourly.relative_humidity_2m.slice(startIndex, startIndex + 24),
            windSpeed: data.hourly.wind_speed_10m.slice(startIndex, startIndex + 24),
            precipitation: data.hourly.precipitation.slice(startIndex, startIndex + 24),
            precipitationProbability: data.hourly.precipitation_probability.slice(startIndex, startIndex + 24),
            weatherCode: data.hourly.weather_code.slice(startIndex, startIndex + 24)
        },
        // Tägliche Vorhersage
        dailyForecast: dailyForecast,
        location: locationName,
        timestamp: currentTimestamp,
        provider: CONST_OpenMeteo
    };
}

async function fetchOpenWeatherMapWeather(config) {
    const { apiKey } = config.weather;
    const { latitude: lat, longitude: lon } = getCoordinates(config.weather);
    const forecastDays = getForecastDays(config.weather);

    if (!apiKey) {
        throw new Error('OpenWeatherMap API Key fehlt');
    }

    const currentUrl = `https://api.openweathermap.org/data/2.5/weather?lat=${lat}&lon=${lon}&appid=${apiKey}&units=metric&lang=de`;
    const currentResponse = await fetch(currentUrl, { signal: AbortSignal.timeout(10000) });
    if (!currentResponse.ok) {
        throw new Error(`HTTP ${currentResponse.status}`);
    }
    const currentData = await currentResponse.json();
    if (!Number.isFinite(currentData.main?.temp)) {
        throw new Error('Ungültige OpenWeatherMap-Antwort: aktuelle Temperatur fehlt');
    }

    const forecastUrl = `https://api.openweathermap.org/data/2.5/forecast?lat=${lat}&lon=${lon}&appid=${apiKey}&units=metric&lang=de&cnt=${Math.min(forecastDays * 8, 40)}`;
    const forecastResponse = await fetch(forecastUrl, { signal: AbortSignal.timeout(10000) });
    if (!forecastResponse.ok) {
        throw new Error(`HTTP ${forecastResponse.status}`);
    }
    const forecastData = await forecastResponse.json();
    if (!Array.isArray(forecastData.list) || forecastData.list.length === 0) {
        throw new Error('Ungültige OpenWeatherMap-Antwort: Niederschlagsprognose fehlt');
    }
    if (forecastData.list.some(item => !Number.isFinite(item.dt))) {
        throw new Error('Ungültige OpenWeatherMap-Antwort: Forecast-Zeitstempel fehlen');
    }

    let maxRainProb = 0;
    let willRain = false;
    let rainAmountNext24h = 0;
    let rainAmountForecastMm = 0;

    if (forecastData.list) {
        const now = Date.now();
        const in24h = now + 24 * 60 * 60 * 1000;
        const forecastEnd = now + forecastDays * 24 * 60 * 60 * 1000;

        forecastData.list.forEach(item => {
            if (item.pop) {
                maxRainProb = Math.max(maxRainProb, item.pop * 100);
            }
            if (item.weather && item.weather[0] && item.weather[0].main === 'Rain') {
                willRain = true;
            }

            // Nur Zeitschritte innerhalb der nächsten 24h summieren (3h-Intervalle)
            const itemTime = item.dt * 1000;
            if (itemTime >= now && itemTime <= forecastEnd) {
                const rainAmount = item.rain?.['3h'] ?? 0;
                const snowAmount = item.snow?.['3h'] ?? 0;
                rainAmountForecastMm += rainAmount + snowAmount;
                if (itemTime <= in24h) rainAmountNext24h += rainAmount + snowAmount;
            }
        });
    }

    const weatherInfo = getWeatherInfo(currentData, CONST_OpenWeatherMap);

    // Übersetze herstellerspezifische Wetter-Codes in ein systemweit einheitliches Format.
    const normalized = normalizeWeatherCode(weatherInfo.code, CONST_OpenWeatherMap);

    const currentTimestamp = new Date().toISOString();
    const temperature = currentData.main.temp;

    console.log(`🌤️ Wetter aktualisiert (${CONST_OpenWeatherMap}): ${temperature}°C, Regenwahrscheinlichkeit: ${Math.round(maxRainProb)}%`);

    return {
        current: {
            temperature: temperature,
            humidity: currentData.main.humidity,
            description: weatherInfo.description,
            icon: weatherInfo.icon,
            code: weatherInfo.code,
            windSpeed: Math.round(currentData.wind.speed * 3.6),
            condition: normalized.condition, // z.B. "rain" statt Code 61
            emoji: normalized.emoji         // z.B. "🌧️"
        },
        forecast: {
            rainProbability: Math.round(maxRainProb),
            willRain: willRain,
            rainAmountNext24h: Math.round(rainAmountNext24h * 10) / 10,
            rainAmountForecastMm: rainAmountForecastMm,
            daily: [Math.round(maxRainProb), 0, 0]
        },
        location: currentData.name || 'Standort',
        timestamp: currentTimestamp,
        provider: CONST_OpenWeatherMap
    };
}

function evaluateWeatherRestrictions(config, weather) {
    const rainThresholdMm = Number(config.weather?.rain?.thresholdMm ?? config.weather?.rainAmountThreshold ?? 2);
    const rainForecastMm = Number(weather?.forecast?.rainAmountForecastMm ?? weather?.forecast?.rainAmountNext24h);
    const forecastDays = Number(config.weather?.rain?.forecastDays ?? 1);
    const minimumCelsius = Number(config.weather?.temperature?.minimumCelsius ?? 5);
    if (!Number.isFinite(rainThresholdMm) || rainThresholdMm < 0 ||
        !Number.isInteger(forecastDays) || forecastDays < 1 || forecastDays > 5 ||
        !Number.isFinite(minimumCelsius) || !Number.isFinite(rainForecastMm) ||
        !Number.isFinite(weather?.current?.temperature)) {
        return { allowed: false, reason: 'invalid' };
    }
    if (rainForecastMm >= rainThresholdMm) {
        return { allowed: false, reason: 'rain', rainForecastMm, rainThresholdMm };
    }
    if (weather.current.temperature < minimumCelsius) {
        return { allowed: false, reason: 'temperature', temperature: weather.current.temperature, minimumCelsius };
    }
    return { allowed: true };
}

async function shouldSkipWateringDueToWeather() {
    const config = getConfig();
    const weather = await fetchWeatherData();
    const status = getWeatherStatus();

    if (config.initialized !== true) {
        console.error('Automatic irrigation suspended: setup has not been completed');
        return true;
    }

    if (!weather || !status.weatherServiceAvailable) {
        if (!suspensionLogged) {
            const duration = status.failureDurationMinutes === null
                ? 'no successful update since startup'
                : `unavailable for ${Math.floor(status.failureDurationMinutes / 60)}h ${status.failureDurationMinutes % 60}m`;
            console.error(`Automatic irrigation suspended: Weather Service ${duration}`);
            suspensionLogged = true;
        }
        return true;
    }

    const restriction = evaluateWeatherRestrictions(config, weather);
    if (restriction.reason === 'invalid') {
        console.error('Automatic irrigation suspended: weather restrictions are not configured with valid values');
        return true;
    }
    if (restriction.reason === 'rain') {
        console.log(`Automatic irrigation skipped: rain forecast ${restriction.rainForecastMm} mm >= configured threshold ${restriction.rainThresholdMm} mm`);
        return true;
    }
    if (restriction.reason === 'temperature') {
        console.log(`Automatic irrigation skipped: temperature ${restriction.temperature}°C < configured minimum ${restriction.minimumCelsius}°C`);
        return true;
    }

    console.log('Automatic irrigation allowed');
    return false;
}

function getWeatherStatus() {
    const config = getConfig();
    const now = Date.now();
    const lastUpdate = lastSuccessfulWeatherUpdate ? new Date(lastSuccessfulWeatherUpdate).getTime() : null;
    const failureDurationMinutes = lastUpdate === null
        ? failureSince === null
            ? 0
            : Math.max(0, Math.floor((now - failureSince) / 60000))
        : lastWeatherError
            ? Math.max(0, Math.floor((now - lastUpdate) / 60000))
            : 0;
    const weatherServiceAvailable = Boolean(
        config.initialized === true && weatherCache && lastUpdate !== null &&
        now - lastUpdate < WEATHER_OUTAGE_GRACE_MS
    );
    const restrictions = weatherServiceAvailable
        ? evaluateWeatherRestrictions(config, weatherCache)
        : { allowed: false };
    const automaticIrrigationAllowed = weatherServiceAvailable && restrictions.allowed;
    let status;
    if (config.initialized !== true) {
        status = 'unavailable';
    } else if (lastUpdate === null) {
        status = failureSince !== null && now - failureSince >= WEATHER_OUTAGE_GRACE_MS
            ? 'suspended'
            : 'unavailable';
    } else if (now - lastUpdate >= WEATHER_OUTAGE_GRACE_MS) {
        status = 'suspended';
    } else {
        status = lastWeatherError ? 'degraded' : 'healthy';
    }
    let automaticIrrigation = 'suspended';
    if (weatherServiceAvailable && restrictions.allowed) {
        automaticIrrigation = 'allowed';
    } else if (weatherServiceAvailable && restrictions.reason !== 'invalid') {
        automaticIrrigation = 'blocked';
    }

    if (failureDurationMinutes >= 120 && !outageLimitLogged) {
        console.error(`Automatic irrigation suspended: Weather Service unavailable for ${Math.floor(failureDurationMinutes / 60)}h ${failureDurationMinutes % 60}m`);
        console.error('Weather Service outage exceeded the 2-hour safety limit');
        outageLimitLogged = true;
    }

    return {
        status,
        provider: config.weather?.provider ?? CONST_OpenMeteo,
        lastSuccessfulUpdate: lastSuccessfulWeatherUpdate,
        failureDurationMinutes,
        automaticIrrigation,
        weatherServiceAvailable,
        automaticIrrigationAllowed,
        lastError: lastWeatherError
    };
}

async function testWeatherConfiguration(weatherConfig) {
    const config = { weather: weatherConfig };
    const provider = weatherConfig.provider ?? CONST_OpenMeteo;
    const { latitude, longitude } = getCoordinates(weatherConfig);
    if (!Number.isFinite(latitude) || latitude < -90 || latitude > 90 ||
        !Number.isFinite(longitude) || longitude < -180 || longitude > 180) {
        throw new Error('Ungültige Koordinaten');
    }
    const forecastDays = Number(weatherConfig.rain?.forecastDays);
    const rainThresholdMm = Number(weatherConfig.rain?.thresholdMm);
    const minimumCelsius = Number(weatherConfig.temperature?.minimumCelsius);
    if (!Number.isInteger(forecastDays) || forecastDays < 1 || forecastDays > 5 ||
        !Number.isFinite(rainThresholdMm) || rainThresholdMm < 0 ||
        !Number.isFinite(minimumCelsius)) {
        throw new Error('Regen- und Temperatureinstellungen sind ungültig');
    }

    const weather = provider === CONST_OpenMeteo
        ? await fetchOpenMeteoWeather(config)
        : provider === CONST_OpenWeatherMap
            ? await fetchOpenWeatherMapWeather(config)
            : null;
    if (!weather) throw new Error(`Unbekannter Wetter-Provider: ${provider}`);
    validateWeatherData(weather);
    return weather;
}

module.exports = {
    clearWeatherCache,
    fetchWeatherData,
    shouldSkipWateringDueToWeather,
    getWeatherStatus,
    testWeatherConfiguration,
};
