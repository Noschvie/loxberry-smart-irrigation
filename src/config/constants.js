// constants.js

// Zentrale Konstanten für das gesamte Projekt
module.exports = {
    // MQTT Defaults
    CONST_IRRIGATION: 'irrigation',

    // System Status
    SYSTEM_STATUS: {
        ONLINE: 'Online',
        OFFLINE: 'Offline',
    },
    // Status Payloads
    STATE: {
        ON: 'ON',
        OFF: 'OFF',
    },

    // Datenbank-Settings Keys
    DB_SETTINGS_KEYS: {
        DAILY_CHECK_ENABLED: 'daily_check_enabled',
        DAILY_CHECK_TIME: 'daily_check_time',
        DAILY_CHECK_MODE: 'daily_check_mode',
        DAILY_CHECK_SEQUENCE_ID: 'daily_check_sequence_id',
        DAILY_CHECK_WILDCARD: 'daily_check_%',
    },

    // Zeitformate / Zonen
    DEFAULT_TIME_ZONE: process.env.TZ || 'Europe/Vienna',

    // Wartezeiten für die Hardware (in Millisekunden)
    DELAYS: {
        SEQUENCE_INTER_ZONE: 5000,      // Kurze Pause in Sequenzen
        DAILY_CHECK_INTER_ZONE: 60000,  // Lange Pause im Daily Check Einzelmodus
    },

    // Wetter & Bewässerung
    CONST_DefaultRainAmountThreshold: 2, // mm Regen in den nächsten 24h, ab denen Bewässerung pausiert wird

    // Lokalisierung für Logging
    LOG_LOCALE: process.env.LANG ? process.env.LANG.split('.')[0].replace('_', '-') : 'de-DE',
};