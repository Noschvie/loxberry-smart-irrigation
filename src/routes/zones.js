// src/routes/zones.js

const express = require('express');
const {
    getAllZones,
    getZoneById,
    getActiveZoneIds,
    getZoneControlStats,
    createZone,
    deleteZone,
    updateZoneSettings,
    updateZoneControl,
    isWinterModeEnabled
} = require('../database/queries');

function createZonesRouter(deps) {
    const router = express.Router();

    const {
        runZoneForMinutes,
        stopZoneAndClearTimer,
        stopAllZonesAndClearTimers,
        toPositiveInt
    } = deps;

    if (typeof runZoneForMinutes !== 'function') throw new Error('zones router: runZoneForMinutes fehlt');
    if (typeof stopZoneAndClearTimer !== 'function') throw new Error('zones router: stopZoneAndClearTimer fehlt');
    if (typeof stopAllZonesAndClearTimers !== 'function') throw new Error('zones router: stopAllZonesAndClearTimers fehlt');
    if (typeof toPositiveInt !== 'function') throw new Error('zones router: toPositiveInt fehlt');

    // GET /api/zones
    router.get('/', async (req, res) => {
        try {
            const zones = await getAllZones();
            res.json(zones);
        } catch (err) {
            res.status(500).json({ error: err.message });
        }
    });

    // GET /api/zones/:id - Details einer einzelnen Zone abrufen
    router.get('/:id', async (req, res) => {
        const zoneId = Number.parseInt(req.params.id, 10);

        if (isNaN(zoneId)) {
            return res.status(400).json({ error: 'ID muss eine Zahl sein' });
        }

        try {
            const zone = await getZoneById(zoneId);
            if (!zone) {
                return res.status(404).json({ error: 'Zone nicht gefunden' });
            }
            res.json(zone);
        } catch (err) {
            res.status(500).json({ error: err.message });
        }
    });

    // POST /api/zones/:id/start
    router.post('/:id/start', async (req, res) => {
        const zoneId = Number.parseInt(req.params.id, 10);
        const { duration } = req.body || {};

        if (!Number.isInteger(zoneId)) {
            return res.status(400).json({ success: false, error: 'Ungültige Zone-ID' });
        }

        try {
            if (await isWinterModeEnabled()) {
                return res.status(423).json({
                    success: false,
                    error: 'Wintersperre aktiv',
                    message: '❄️ Bewässerung im Wintermodus deaktiviert'
                });
            }

            const zone = await getZoneById(zoneId);
            if (!zone) {
                return res.status(400).json({ success: false, error: 'Zone nicht gefunden' });
            }

            const defaultDuration = toPositiveInt(zone?.default_duration, 10);
            const requestedDuration = toPositiveInt(duration, defaultDuration);

            await runZoneForMinutes(
                zoneId,
                requestedDuration,
                { trigger_type: 'manual', trigger_source: 'web_ui' },
                { trigger_type: 'manual', trigger_source: 'web_ui' }
            );

            res.json({
                success: true,
                message: `Zone ${zoneId} gestartet für ${requestedDuration} Minuten`
            });
        } catch (e) {
            res.status(400).json({ success: false, error: e?.message || String(e) });
        }
    });

    // POST /api/zones/:id/stop
    router.post('/:id/stop', async (req, res) => {
        const zoneId = Number.parseInt(req.params.id, 10);

        if (!Number.isInteger(zoneId)) {
            return res.status(400).json({ success: false, error: 'Ungültige Zone-ID' });
        }

        try {
            await stopZoneAndClearTimer(zoneId, {
                trigger_type: 'manual',
                trigger_source: 'web_ui'
            });

            res.json({ success: true, message: `Zone ${zoneId} gestoppt` });
        } catch (e) {
            res.status(400).json({ success: false, error: e?.message || String(e) });
        }
    });

    // POST /api/zones/stopall
    router.post('/stopall', async (req, res) => {
        try {
            const stopped = await stopAllZonesAndClearTimers(
                getActiveZoneIds,
                { trigger_type: 'manual', trigger_source: 'web_ui' }
            );

            res.json({ success: true, message: `${stopped} Zonen gestoppt` });
        } catch (e) {
            res.status(500).json({ success: false, error: e?.message || String(e) });
        }
    });

    // Zone hinzufügen
    router.post('/', async (req, res) => {
        try {
            const { name, position, loxone_output, loxone_input } = req.body;
            const result = await createZone(name, position, loxone_output, loxone_input);

            res.json({
                success: true,
                id: result.lastID,
                message: 'Zone hinzugefügt'
            });
        } catch (err) {
            console.error('Fehler beim Hinzufügen der Zone:', err);
            res.status(500).json({ error: err.message });
        }
    });

    // Zone löschen
    router.delete('/:id', async (req, res) => {
        try {
            const { id } = req.params;
            const result = await deleteZone(id);

            if (result.changes === 0) {
                return res.status(404).json({ error: 'Zone nicht gefunden' });
            }

            res.json({
                success: true,
                message: 'Zone gelöscht'
            });
        } catch (err) {
            console.error('Fehler beim Löschen der Zone:', err);
            res.status(500).json({ error: err.message });
        }
    });

    // Aktualisieren einer Zone
    router.put('/:id', async (req, res) => {
        try {
            const { id } = req.params;
            const { name, moisture_threshold, moisture_optimal, auto_water_enabled, default_duration } = req.body;

            const result = await updateZoneSettings(id, {
                name,
                moisture_threshold,
                moisture_optimal,
                auto_water_enabled,
                default_duration
            });

            if (result.changes === 0) {
                return res.status(404).json({ error: 'Zone nicht gefunden' });
            }

            res.json({
                success: true,
                message: 'Einstellungen gespeichert'
            });
        } catch (err) {
            res.status(400).json({ error: err.message });
        }
    });

    // Zone Control-Methode konfigurieren
    router.put('/:id/control', async (req, res) => {
        try {
            const { id } = req.params;
            const {
                control_method, loxone_output, tasmota_topic, tasmota_relay,
                mqtt_control_topic, mqtt_payload_format, mqtt_retain
            } = req.body;

            const result = await updateZoneControl(id, {
                control_method,
                loxone_output,
                tasmota_topic,
                tasmota_relay,
                mqtt_control_topic,
                mqtt_payload_format,
                mqtt_retain
            });

            if (result.changes === 0) {
                return res.status(404).json({ error: 'Zone nicht gefunden' });
            }

            res.json({ success: true, message: 'Steuerung aktualisiert', control_method });
        } catch (err) {
            res.status(400).json({ error: err.message });
        }
    });

    // Statistik
    router.get('/control-stats', async (req, res) => {
        try {
            const stats = await getZoneControlStats();

            res.json({
                success: true,
                stats: stats,
                mqtt_required: stats.some(s => (s.control_method === 'tasmota' || s.control_method === 'mqtt') && s.count > 0),
                mqtt_connected: mqttConfig.connected
            });
        } catch (err) {
            res.status(500).json({ error: err.message });
        }
    });

    return router;
}

module.exports = createZonesRouter;
