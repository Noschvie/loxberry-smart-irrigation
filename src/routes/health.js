// src/routes/health.js
// Health check endpoints

const express = require('express');
const { isMqttConnected } = require('../services/mqtt');

function createHealthRouter(deps) {
    const router = express.Router();

    const { db } = deps;
    if (!db) throw new Error('health router: db fehlt');

    // JSON health check
    router.get('/', async (req, res) => {
        try {
            res.json({
                success: true,
                message: 'API is healthy',
                status: 'healthy',
                mqtt_connected: isMqttConnected(),
                timestamp: new Date().toISOString()
            });
        } catch (error) {
            console.error('Health check error:', error);
            res.status(500).json({
                success: false,
                status: 'unhealthy',
                error: error.message
            });
        }
    });

    return router;
}

module.exports = createHealthRouter;