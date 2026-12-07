// weather.js
// Weather-API Routes

const express = require('express');
const { fetchWeatherData, clearWeatherCache, getWeatherStatus, testWeatherConfiguration } = require('../services/weather');

function createWeatherRouter(deps) {
    const router = express.Router();
    const { config } = deps;

    router.get('/status', (req, res) => {
        res.json(getWeatherStatus());
    });

    router.post('/test', async (req, res) => {
        try {
            const weatherConfig = { ...(req.body?.weather || {}) };
            if (!weatherConfig.apiKey &&
                weatherConfig.provider === config.weather?.provider) {
                weatherConfig.apiKey = config.weather.apiKey || '';
            }
            const weather = await testWeatherConfiguration(weatherConfig);
            res.json({
                success: true,
                provider: weather.provider,
                currentTemperature: weather.current.temperature,
                forecastRainMm: weather.forecast.rainAmountForecastMm ?? weather.forecast.rainAmountNext24h
            });
        } catch (error) {
            res.status(400).json({ success: false, error: error.message });
        }
    });

    // Nur aktuelle Wetterdaten (für Dashboard-Übersicht)
    router.get('/current', async (req, res) => {
        try {
            const weather = await fetchWeatherData();

            if (!weather) {
                return res.status(503).json({
                    error: 'Wetterdaten nicht verfügbar',
                    configured: Boolean(config.weather && config.weather.provider)
                });
            }

            // Nur current und history, ohne forecast
            res.json({
                current: weather.current,
                history: weather.history,
                location: weather.location,
                timestamp: weather.timestamp,
                provider: weather.provider
            });
        } catch (error) {
            console.error('Fehler beim Abrufen der Wetterdaten:', error);
            res.status(500).json({ error: error.message });
        }
    });

    // Vorhersage-Daten (für Dashboard-Kacheln)
    router.get('/forecast', async (req, res) => {
        try {
            const weather = await fetchWeatherData();

            if (!weather) {
                return res.status(503).json({
                    error: 'Wetterdaten nicht verfügbar',
                    configured: Boolean(config.weather && config.weather.provider)
                });
            }

            res.json({
                forecast: weather.forecast,
                dailyForecast: weather.dailyForecast,
                forecastHourly: weather.forecastHourly,
                location: weather.location,
                timestamp: weather.timestamp,
                provider: weather.provider
            });
        } catch (error) {
            console.error('Fehler beim Abrufen der Wetterdaten:', error);
            res.status(500).json({ error: error.message });
        }
    });

    // Stündliche Vorhersage (für Regenvorhersage-Seite)
    router.get('/forecast-hourly', async (req, res) => {
        try {
            const weather = await fetchWeatherData();

            if (!weather || !weather.forecastHourly) {
                return res.status(503).json({
                    error: 'Stündliche Vorhersagedaten nicht verfügbar',
                    configured: Boolean(config.weather && config.weather.provider)
                });
            }

            res.json({
                forecastHourly: weather.forecastHourly,
                current: weather.current,
                location: weather.location,
                timestamp: weather.timestamp,
                provider: weather.provider
            });
        } catch (error) {
            console.error('Fehler beim Abrufen der stündlichen Wetterdaten:', error);
            res.status(500).json({ error: error.message });
        }
    });

    // Komplette Wetterdaten (für Dashboard mit allen Infos)
    router.get('/complete', async (req, res) => {
        try {
            const weather = await fetchWeatherData();

            if (!weather) {
                return res.status(503).json({
                    error: 'Wetterdaten nicht verfügbar',
                    configured: Boolean(config.weather && config.weather.provider)
                });
            }

            // Alles zurückgeben
            res.json(weather);
        } catch (error) {
            console.error('Fehler beim Abrufen der Wetterdaten:', error);
            res.status(500).json({ error: error.message });
        }
    });

    router.post('/refresh', async (req, res) => {
        try {
            const weather = await fetchWeatherData();

            if (!weather) {
                return res.status(503).json({
                    success: false,
                    error: 'Wetterdaten konnten nicht abgerufen werden'
                });
            }

            res.json({
                success: true,
                message: 'Wetterdaten aktualisiert',
                data: weather
            });
        } catch (error) {
            res.status(500).json({
                success: false,
                error: error.message
            });
        }
    });

    router.post('/clear-cache', (req, res) => {
        clearWeatherCache();
        res.json({ success: true, message: 'Wetter-Cache geleert' });
    });

    return router;
}

module.exports = createWeatherRouter;