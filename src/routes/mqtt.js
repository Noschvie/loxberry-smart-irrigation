// src/routes/mqtt.js

const express = require('express');

const {
    getMqttConfig,
    updateMqttConfig,
    restartMqtt,
    isMqttConnected,
    publish,
} = require('../services/mqtt');

const {
    clearRetainedMessages,
    getBaseTopic,
} = require('../services/mqtt-config-manager');

function createMqttRouter(deps) {
    const router = express.Router();
    const { saveConfig } = deps;

    if (typeof saveConfig !== 'function') throw new Error('mqtt router: saveConfig fehlt');

    router.get('/status', (_req, res) => {
        const cfg = getMqttConfig();
        res.json({
            enabled: !!cfg.enabled,
            connected: isMqttConnected(),
            broker: cfg.broker || '',
            baseTopic: getBaseTopic()
        });
    });

    router.post('/config', async (req, res) => {
        const { enabled, baseTopic } = req.body || {};

        updateMqttConfig({ enabled, baseTopic });

        // persistieren: server.js schreibt config.json (ohne Passwörter zu loggen)
        saveConfig();

        try {
            await restartMqtt();
            const cfg = getMqttConfig();

            res.json({
                success: true,
                config: {
                    enabled: !!cfg.enabled,
                    connected: isMqttConnected(),
                    broker: cfg.broker || '',
                    baseTopic: getBaseTopic(),
                    username: cfg.username ? '[SET]' : ''
                }
            });
        } catch (e) {
            res.status(500).json({ success: false, error: e?.message || String(e) });
        }
    });

    router.post('/test', async (req, res) => {
        const { sensor, value } = req.body || {};

        if (!sensor) {
            return res.status(400).json({ error: 'sensor erforderlich' });
        }

        const baseTopic = getBaseTopic();
        const topic = `${baseTopic}/sensors/${sensor}/moisture`;

        try {
            await publish(topic, String(value));
            res.json({ success: true, topic, value });
        } catch (e) {
            const statusCode = e.message === 'MQTT nicht verbunden' ? 503 : 500;
            res.status(statusCode).json({ success: false, error: e?.message || String(e) });
        }
    });

    router.post('/clear-retained', async (_req, res) => {
        try {
            const cleared = await clearRetainedMessages();
            res.json({ success: true, cleared });
        } catch (e) {
            const statusCode = e.message === 'MQTT nicht verbunden' ? 503 : 500;
            res.status(statusCode).json({ success: false, error: e?.message || String(e) });
        }
    });

    return router;
}

module.exports = createMqttRouter;
