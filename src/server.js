#!/usr/bin/env node
// ============================================
// Smart Irrigation Server Bootstrap
// ============================================

const express = require('express');
const cors = require('cors');
const helmet = require('helmet');
const path = require('path');

// Core modules
const { loadConfig, getConfig, saveConfig } = require('./config/loader');
const { initDatabase } = require('./database/init');
const { checkConnection } = require('./services/loxone');
const { dailyIrrigationCheck } = require('./services/daily-check');
const { fetchWeatherData } = require('./services/weather');
const { stopAllSequences } = require('./services/sequences');
const { setMqttClient } = require('./services/mqtt-client');
const { setZoneControlDependencies } = require('./services/zone-control');
const {
    runZoneForMinutes,
    stopZoneAndClearTimer,
    stopAllZonesAndClearTimers,
    toPositiveInt
} = require('./services/zone-runner');
const createApiRouter = require('./routes/api');
const {
    setHooks: setMqttRuntimeHooks,
    mergeMqttConfigFromFile,
    startMqtt,
    startHealthCheck
} = require('./services/mqtt');

// Modular services
const { initFileLogging, LOG_FILE } = require('./utils/logger');
const { waitForDatabase } = require('./utils/db-helper');
const { initWebSocket, broadcastToClients } = require('./services/websocket-manager');
const { handleMqttMessage, setMqttConfig, setZoneRunnerFunctions } = require('./services/mqtt-message-handler');
const {
    loadScheduleCrons,
    reloadAllCronJobs,
    scheduleDailyCheck,
    registerWeatherUpdateCron,
    registerAutoWateringCron,
    setDependencies: setSchedulerDependencies
} = require('./services/scheduler');
const {
    getMqttConfig,
    updateMqttConfig,
    setMqttClient: setMqttClientManager,
    isMqttConnectedRuntime,
    publishMqtt,
    publishSystemStatus
} = require('./services/mqtt-config-manager');
const {
    registerSignalHandlers,
    setRuntimeDependencies
} = require('./services/process-lifecycle');

// ============================================
// App Setup
// ============================================

const app = express();
const PORT = process.env.PORT || 3000;
const WS_PORT = parseInt(process.env.WS_PORT, 10) || 3001;

if (!WS_PORT) {
    console.error('❌ Fehler: WS_PORT Umgebungsvariable nicht gesetzt!');
    process.exit(1);
}

// Paths
const EXPORT_DIR = path.join(__dirname, '..', 'exports');
// Frontend webpage
const webfrontendPath = path.join(__dirname, '..', 'webfrontend', 'html');
// Wall Panel Frontend
const wallPanelPath = path.join(__dirname, '..', 'webfrontend', 'wall-panel');
// Static files (Favicons, Images, etc.)
const staticPath = path.join(__dirname, '..', 'webfrontend', 'static');
// Documentation, OpenAPI-Specs, etc.
const docsPath = path.join(__dirname, '../webfrontend/docs');

// Existing pages use inline scripts and styles, so CSP needs a separate migration.
app.use(helmet({ contentSecurityPolicy: false }));
// Express Middleware
app.use(express.json());
app.use(cors());
app.use(express.static(webfrontendPath));
app.use('/wall-panel', express.static(wallPanelPath));
app.use('/static', express.static(staticPath));
app.use('/docs', express.static(docsPath));

// ============================================
// API Routes
// ============================================

app.post('/api/setup/test-connection', async (req, res) => {
    try {
        const { loxone } = getConfig();

        if (!loxone.host || !loxone.username || !loxone.password) {
            return res.status(400).json({
                success: false,
                error: 'Loxone Zugangsdaten sind nicht vollständig konfiguriert.'
            });
        }

        const result = await checkConnection(loxone.host, loxone.username, loxone.password);

        if (result.success) {
            res.json({ success: true });
        } else {
            res.json({ success: false, error: result.error });
        }
    } catch (error) {
        let errorMessage = 'Verbindungstest fehlgeschlagen';
        console.error(errorMessage, ':', error);

        res.status(400).json({
            success: false,
            error: errorMessage
        });
    }
});

app.get('/api/config/ws-port', (req, res) => {
    res.json({ wsPort: WS_PORT });
});

// ============================================
// Server Startup
// ============================================

(async () => {
    // 1. Initialize Logging
    initFileLogging();

    // 2. Initialize Database
    initDatabase();
    const db = await waitForDatabase();

    // 3. Load Configuration
    loadConfig();
    const config = getConfig();

    // 4. Initialize WebSocket
    initWebSocket(WS_PORT);

    // 5. Setup Module Dependencies
    setZoneControlDependencies({ broadcastToClients });
    setMqttConfig(getMqttConfig());
    setZoneRunnerFunctions({
        runZoneForMinutes,
        stopZoneAndClearTimer
    });

    // 6. Setup Scheduler Dependencies
    setSchedulerDependencies({
        runZoneForMinutes,
        dailyIrrigationCheck
    });

    // 7. Setup MQTT Runtime Hooks
    setMqttRuntimeHooks({
        setMqttClient: (client) => {
            setMqttClientManager(client);
            setMqttClient(client);
        },
        onMessage: handleMqttMessage,
        publishSystemStatus,
        broadcastMqttStatus: (connected) => broadcastToClients({ type: 'mqtt_status', connected }),
        onTasmotaSubscribe: async (callback) => {
            try {
                const { getDistinctTasmotaDevices } = require('./database/queries');
                const devices = await getDistinctTasmotaDevices();
                callback(devices);
            } catch (err) {
                console.error('❌ Fehler beim Laden der Tasmota-Geräte:', err);
                callback([]);
            }
        }
    });

    // Merge MQTT config from file
    mergeMqttConfigFromFile(config.mqtt || {});

    // 8. Mount API Router
    app.use('/api', createApiRouter({
        db,
        config,
        saveConfig,
        runZoneForMinutes,
        stopZoneAndClearTimer,
        stopAllZonesAndClearTimers,
        stopAllSequences,
        toPositiveInt,
        LOG_FILE,
        EXPORT_DIR,
        reloadAllCronJobs,
        scheduleDailyCheck,

        // MQTT
        getMqttConfig,
        updateMqttConfig: (patch) => updateMqttConfig(patch, saveConfig),
        restartMqtt: async () => {
            const { stopMqtt, startMqtt } = require('./services/mqtt');
            stopMqtt();
            if (getMqttConfig().enabled) {
                startMqtt();
            }
        },
        isMqttConnected: isMqttConnectedRuntime,
        publishMqtt
    }));

    // 9. Register Global Crons
    registerWeatherUpdateCron(async () => {
        console.log("🔄 Wetter-Aktualisierung wird ausgeführt...");
        await fetchWeatherData();
    });

    registerAutoWateringCron();

    // 10. Setup Lifecycle Management
    registerSignalHandlers();

    // 11. Start HTTP Server
    const server = app.listen(PORT, () => {
        console.log('╔════════════════════════════════════════════╗');
        console.log('║  🌱 Smart Irrigation and MQTT Integration  ║');
        console.log('╚════════════════════════════════════════════╝');
        console.log(`✅ Server läuft auf Port ${PORT}`);
        console.log(`🔌 WebSocket läuft auf Port ${WS_PORT}`);
        console.log(`🌐 Web-UI: http://localhost:${PORT}`);

        // 12. Load Schedules & Start MQTT
        scheduleDailyCheck();
        loadScheduleCrons();

        console.log('🌤️ Lade initiale Wetterdaten...');
        fetchWeatherData().catch((e) => console.error('🌤️ Initiale Wetterdaten fehlgeschlagen:', e));

        if ((config.mqtt || {}).enabled) {
            startMqtt();
            startHealthCheck();
        }
    });

    // Server-Instanz für sauberen Shutdown bereitstellen
    setRuntimeDependencies({
        db,
        server
    });
})().catch((e) => {
    console.error('❌ Fatal: Startup fehlgeschlagen:', e);
    process.exit(1);
});
