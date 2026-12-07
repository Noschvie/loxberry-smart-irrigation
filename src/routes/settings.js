// settings.js
// Settings-API Routes

const { DB_SETTINGS_KEYS } = require('../config/constants');
const { getBaseTopic } = require('../services/mqtt');
const { clearWeatherCache } = require('../services/weather');
const { normalizeWeatherConfig } = require('../config/loader');

const express = require("express");
const {
    updateZoneNamesBatch,
    getSettingsByPattern,
    updateDailyCheckSettings,
    getWinterMode,
    updateWinterMode
} = require('../database/queries');

function createSettingsRouter(deps) {
    const router = express.Router();
    const { config, saveConfig, mqttConfig, isMqttConnected, publishMqtt, scheduleDailyCheck } = deps;

    // Gesamte Konfiguration abrufen
    router.get('/config', (req, res) => {
        try {    // Kopie der Config für die Antwort
            const responseConfig = JSON.parse(JSON.stringify(config));

            // Sensible Daten entfernen
            if (responseConfig.loxone) {
                delete responseConfig.loxone.password;
            }
            if (responseConfig.mqtt) {
                delete responseConfig.mqtt.password;
                // Live-Status hinzufügen
                responseConfig.mqtt.connected = isMqttConnected();
            }
            if (responseConfig.weather) {
                responseConfig.weather.apiKeyConfigured = Boolean(responseConfig.weather.apiKey);
                delete responseConfig.weather.apiKey;
            }

            res.json(responseConfig);
        } catch (error) {
            console.error('Fehler beim Abrufen der Config:', error);
            res.status(500).json({ success: false, error: 'Konfiguration konnte nicht geladen werden' });
        }
    });

    // Konfiguration speichern
    router.post('/config', async (req, res) => {
        try {
            const { loxone, weather, zones } = req.body;

            if (loxone) config.loxone = loxone;

            if (weather) {
                const submittedWeather = { ...weather };
                if (!submittedWeather.apiKey &&
                    submittedWeather.provider === config.weather?.provider) {
                    submittedWeather.apiKey = config.weather.apiKey || '';
                }
                config.weather = normalizeWeatherConfig(submittedWeather);
                clearWeatherCache();
            }

            if (zones && Array.isArray(zones)) {
                await updateZoneNamesBatch(zones);
            }

            config.initialized = true;
            saveConfig();

            res.json({ success: true, message: 'Konfiguration gespeichert' });
        } catch (error) {
            console.error('Fehler beim Speichern der Konfiguration:', error);
            res.status(500).json({ success: false, error: error.message });
        }
    });

    // Wintersperre abrufen
    router.get('/winter-mode', async (req, res) => {
        try {
            res.json(await getWinterMode());
        } catch (error) {
            console.error('Fehler beim Abrufen der Wintersperre:', error);
            res.status(500).json({success: false, error: 'Wintersperre konnte nicht geladen werden'});
        }
    });

    // Wintersperre aktivieren/deaktivieren
    router.post('/winter-mode', async (req, res) => {
        const {enabled} = req.body;

        if (typeof enabled !== 'boolean') {
            return res.status(400).json({success: false, error: 'enabled muss ein Boolean sein'});
        }

        try {
            await updateWinterMode(enabled);
            const winterMode = await getWinterMode();

            if (publishMqtt) {
                const baseTopic = getBaseTopic();
                publishMqtt(`${baseTopic}/status/winter-mode`, enabled ? 'active' : 'inactive', {retain: true})
                    .catch(err => console.error('Fehler beim Publizieren des Winter-Modus:', err));
            }

            res.json({
                success: true,
                message: enabled ? '❄️ Wintersperre aktiviert' : '🌱 Wintersperre deaktiviert',
                winterMode
            });
        } catch (error) {
            console.error('Fehler beim Ändern der Wintersperre:', error);
            res.status(500).json({success: false, error: 'Wintersperre konnte nicht gespeichert werden'});
        }
    });

    // Daily Check mit Modus abrufen
    router.get('/daily-check', async (req, res) => {
        try {
            const rows = await getSettingsByPattern(DB_SETTINGS_KEYS.DAILY_CHECK_WILDCARD);

            const settings = {};
            rows.forEach(row => {
                const key = row.key.replace('daily_check_', '');
                settings[key] = row.value;
            });

            res.json({
                enabled: settings.enabled === '1',
                time: settings.time || '04:00',
                mode: settings.mode || 'zones',
                sequence_id: settings.sequence_id ? parseInt(settings.sequence_id) : null
            });
        } catch (err) {
            res.status(500).json({ error: err.message });
        }
    });

    // Daily Check mit Modus speichern
    router.post('/daily-check', async (req, res) => {
        try {
            const { enabled, time, mode, sequence_id } = req.body;

            await updateDailyCheckSettings(enabled, time, mode, sequence_id);

            scheduleDailyCheck();

            res.json({
                success: true,
                message: 'Einstellungen gespeichert',
                config: { enabled, time, mode, sequence_id }
            });
        } catch (err) {
            res.status(500).json({ error: err.message });
        }
    });

    // Control Methods auflisten
    router.get('/control-methods', (req, res) => {
        res.json({
            methods: [
                { value: 'loxone', label: 'Loxone Miniserver', requires_mqtt: false },
                { value: 'tasmota', label: 'Tasmota (MQTT)', requires_mqtt: true },
                { value: 'mqtt', label: 'Generisches MQTT', requires_mqtt: true }
            ],
            mqtt_connected: mqttConfig.connected,
            mqtt_enabled: mqttConfig.enabled
        });
    });

    return router;
}

module.exports = createSettingsRouter;
