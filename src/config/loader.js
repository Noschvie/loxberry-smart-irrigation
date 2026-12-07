// loader.js
// Config laden/speichern

// Constants
const { CONST_IRRIGATION, CONST_DefaultRainAmountThreshold } = require('./constants');

const fs = require('fs');
const path = require('path');

const configPath = path.join(__dirname, '..', '..', 'config', 'config.json');

let config = {};

const DEFAULT_CONFIG = {
    initialized: false,
    loxone: { host: '', username: '', password: '' },
    weather: {
        provider: 'open-meteo',
        apiKey: '',
        location: { latitude: 48.70, longitude: 16.65 },
        rain: { thresholdMm: CONST_DefaultRainAmountThreshold, forecastDays: 1 },
        temperature: { minimumCelsius: 5 },
    },
    mqtt: {
        enabled: false,
        broker: 'mqtt://localhost:1883',
        username: '',
        password: '',
        baseTopic: CONST_IRRIGATION,
    },
};

function getConfig() {
    return config;
}

function normalizeWeatherConfig(weather = {}) {
    weather = weather && typeof weather === 'object' ? weather : {};
    const legacyLat = weather.lat;
    const legacyLon = weather.lon;
    const oldRainMm = weather.rainAmountThreshold;
    const currentWeather = { ...weather };
    delete currentWeather.lat;
    delete currentWeather.lon;
    delete currentWeather.rainThreshold;
    delete currentWeather.rainAmountThreshold;
    delete currentWeather.enabled;
    delete currentWeather.apiKeyConfigured;

    return {
        ...DEFAULT_CONFIG.weather,
        ...currentWeather,
        provider: weather.provider || DEFAULT_CONFIG.weather.provider,
        apiKey: weather.apiKey || '',
        location: {
            ...DEFAULT_CONFIG.weather.location,
            ...(weather.location || {}),
            latitude: weather.location?.latitude ?? legacyLat ?? DEFAULT_CONFIG.weather.location.latitude,
            longitude: weather.location?.longitude ?? legacyLon ?? DEFAULT_CONFIG.weather.location.longitude
        },
        rain: {
            ...DEFAULT_CONFIG.weather.rain,
            ...(weather.rain || {}),
            // Legacy rainAmountThreshold was measured in mm for the next 24 hours.
            thresholdMm: weather.rain?.thresholdMm ?? oldRainMm ?? DEFAULT_CONFIG.weather.rain.thresholdMm
        },
        temperature: {
            ...DEFAULT_CONFIG.weather.temperature,
            ...(weather.temperature || {})
        }
    };
}

function loadConfig() {
    try {
        if (fs.existsSync(configPath)) {
            const configData = fs.readFileSync(configPath, 'utf8');
            const loaded = JSON.parse(configData);
            const legacyWeatherConfig = Boolean(loaded.weather && (
                Object.hasOwn(loaded.weather, 'lat') ||
                Object.hasOwn(loaded.weather, 'lon') ||
                Object.hasOwn(loaded.weather, 'rainThreshold') ||
                Object.hasOwn(loaded.weather, 'rainAmountThreshold') ||
                Object.hasOwn(loaded.weather, 'enabled') ||
                !loaded.weather.location
            ));

            // Defaults + geladene Werte zusammenführen (inkl. mqtt)
            config = {
                ...DEFAULT_CONFIG,
                ...loaded,
                weather: normalizeWeatherConfig(loaded.weather),
                mqtt: {
                    ...DEFAULT_CONFIG.mqtt,
                    ...(loaded.mqtt || {})
                }
            };

            console.log('✅ Konfiguration geladen');
            if (legacyWeatherConfig) {
                console.log('🔄 Legacy-Wetterkonfiguration migriert');
                saveConfig();
            }
        } else {
            config = {
                ...DEFAULT_CONFIG,
                weather: normalizeWeatherConfig()
            };
            saveConfig();
        }
    } catch (error) {
        console.error('Fehler beim Laden der Config:', error);
    }
}

function saveConfig() {
    try {
        fs.writeFileSync(configPath, JSON.stringify(config, null, 2));
        console.log('✅ Konfiguration gespeichert');
    } catch (error) {
        console.error('Fehler beim Speichern der Config:', error);
    }
}

function updateConfig(updates) {
    config = {
        ...config,
        ...updates,
        weather: updates && updates.weather
            ? normalizeWeatherConfig({ ...(config.weather || {}), ...updates.weather })
            : normalizeWeatherConfig(config.weather),
        mqtt: updates && updates.mqtt
            ? { ...(config.mqtt || DEFAULT_CONFIG.mqtt), ...updates.mqtt }
            : (config.mqtt || DEFAULT_CONFIG.mqtt)
    };
    saveConfig();
    return config;
}

module.exports = {
    getConfig,
    loadConfig,
    saveConfig,
    updateConfig,
    normalizeWeatherConfig
};