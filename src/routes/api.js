// src/routes/api.js
// API route registrations - organizing application endpoints

const express = require('express');

const createHealthRouter = require('./health');
const createZonesRouter = require('./zones');
const createWeatherRouter = require('./weather');
const createSequencesRouter = require('./sequences');
const createSchedulesRouter = require('./schedules');
const createMqttRouter = require('./mqtt');
const createHistoryRouter = require('./history');
const createLogsRouter = require("./logs");
const createSettingsRouter = require('./settings');
const createBackupRouter = require('./backup');
const createTasmotaRouter = require('./tasmota');
const createDatabaseRouter = require('./database');
const createSeasonalFactorsRouter = require('./seasonal-factors');
const createOperationsRouter = require('./operations');

function createApiRouter(deps) {
    const router = express.Router();

    // Health check endpoints
    router.use('/health', createHealthRouter(deps));
    // Zone endpoints
    router.use('/zones', createZonesRouter(deps));
    // MQTT broker communication
    router.use('/mqtt', createMqttRouter(deps));
    // Weather data and forecasts
    router.use('/weather', createWeatherRouter(deps));
    // Historical irrigation logs
    router.use('/history', createHistoryRouter(deps));
    // Tasmota device integration
    router.use('/tasmota', createTasmotaRouter(deps));
    // Logs
    router.use('/logs', createLogsRouter(deps));
    // Irrigation sequence management
    router.use('/sequences', createSequencesRouter(deps));
    // Scheduled irrigation tasks
    router.use('/schedules', createSchedulesRouter(deps));
    // Application configuration
    router.use('/settings', createSettingsRouter(deps));
    // Database management operations
    router.use('/database', createDatabaseRouter(deps));
    // Database backup/restore
    router.use('/backup', createBackupRouter(deps));
    // Database management operations
    router.use('/seasonal-factors', createSeasonalFactorsRouter(deps));
    // Generic operations (stop all, etc.)
    router.use('/operations', createOperationsRouter(deps));

    return router;
}

module.exports = createApiRouter;
