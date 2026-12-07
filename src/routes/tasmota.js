// tasmota.js
// Tasmota-API Routes

const express = require('express');
const { getMqttClient } = require('../services/mqtt-client');
const { isMqttConnected, queryAllTasmotaDevices } = require('../services/mqtt');

function createTasmotaRouter(deps) {
    const router = express.Router();

    const { db } = deps;

    if (!db) throw new Error('Tasmota router: db fehlt');

    // Tasmota testen
    router.post('/test', async (req, res) => {
        const { topic, relay } = req.body;
        const mqttClient = getMqttClient();

        if (!mqttClient || !isMqttConnected()) {
            return res.status(503).json({ success: false, error: 'MQTT nicht verbunden' });
        }

        if (!topic) {
            return res.status(400).json({ success: false, error: 'Topic erforderlich' });
        }

        // Sicherstellen, dass Relay eine Nummer ist (Standard 1)
        const relayNum = parseInt(relay) || 1;
        const statusTopic = `cmnd/${topic}/POWER${relayNum}`;
        const powerTopic = `stat/${topic}/POWER${relayNum}`;

        try {
            const responsePromise = new Promise((resolve, reject) => {
                const timeout = setTimeout(() => {
                    mqttClient.removeListener('message', handler);
                    reject(new Error('Timeout - Keine Antwort'));
                }, 3000);

                const handler = (t, msg) => {
                    if (t === powerTopic) {
                        clearTimeout(timeout);
                        mqttClient.removeListener('message', handler);
                        resolve(msg.toString());
                    }
                };

                mqttClient.on('message', handler);
            });

            mqttClient.subscribe(powerTopic, (err) => {
                if (err) {
                    // Falls das Abo fehlschlägt, müssen wir hier abbrechen
                    console.error('MQTT Subscribe Error:', err);
                }
            });
            mqttClient.publish(statusTopic, '', { qos: 1 });

            const response = await responsePromise;

            res.json({ success: true, message: 'Tasmota Devcie gefunden', topic, current_state: response });

        } catch (error) {
            res.status(400).json({ success: false, error: error.message });
        }
    });

    // Tasmota-Status manuell abfragen
    router.post('/query-all', (req, res) => {
        try {
            queryAllTasmotaDevices();
            res.json({ success: true, message: 'Status-Abfrage gestartet' });
        } catch (error) {
            res.status(500).json({ success: false, error: error.message });
        }
    });

    return router;
}

module.exports = createTasmotaRouter;