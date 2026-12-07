// schedules.js
// Schedules-API Routes

const express = require('express');
const { getAllSchedules, getScheduleById, getScheduleDirectById, getSequenceById, createSchedule, updateSchedule, deleteSchedule } = require('../database/queries');
const { runSequence } = require('../services/sequences');

function createSchedulesRouter(deps) {
    const router = express.Router();
    const { reloadAllCronJobs } = deps;

    // Hilfsfunktion: Sequenz-Dauer berechnen
    function calculateSequenceDuration(zonesJson) {
        try {
            const zones = typeof zonesJson === 'string' ? JSON.parse(zonesJson) : zonesJson;
            if (!Array.isArray(zones)) return 0;
            return zones.reduce((sum, z) => sum + (z.duration || 0), 0);
        } catch (_) {
            return 0;
        }
    }

    // Zeitpläne abrufen (mit Sequenz-Dauer)
    router.get('/', async (req, res) => {
        try {
            const schedules = await getAllSchedules();

            // Dauer für jeden Zeitplan berechnen
            const enrichedSchedules = schedules.map(schedule => ({
                ...schedule,
                total_duration: calculateSequenceDuration(schedule.sequence_zones)
            }));

            res.json(enrichedSchedules);
        } catch (err) {
            console.error('Fehler beim Abrufen der Zeitpläne:', err);
            res.status(500).json({ error: err.message });
        }
    });

    // Details eines einzelnen Zeitplanes abrufen
    router.get('/:id', async (req, res) => {
        const scheduleId = Number.parseInt(req.params.id, 10);

        if (isNaN(scheduleId)) {
            return res.status(400).json({ error: 'ID muss eine Zahl sein' });
        }

        try {
            const schedule = await getScheduleById(scheduleId);
            if (!schedule) {
                return res.status(404).json({ error: 'Zeitplan nicht gefunden' });
            }

            schedule.total_duration = calculateSequenceDuration(schedule.sequence_zones);

            res.json(schedule);
        } catch (err) {
            res.status(500).json({ error: err.message });
        }
    });

    // Zeitplan hinzufügen
    router.post('/', async (req, res) => {
        try {
            const { name, sequence_id, days, time, enabled } = req.body;

            if (!sequence_id || !days || !time) {
                return res.status(400).json({ error: 'Fehlende Daten' });
            }

            const result = await createSchedule(name, sequence_id, days, time, enabled ?? 1);

            console.log(`✅ Zeitplan erstellt: #${result.lastID}`);

            reloadAllCronJobs();

            res.json({
                success: true,
                id: result.lastID,
                message: 'Zeitplan erstellt'
            });
        } catch (err) {
            console.error('Fehler beim Erstellen des Zeitplans:', err);
            res.status(500).json({ error: err.message });
        }
    });

    // Zeitplan ändern
    router.put('/:id', async (req, res) => {
        try {
            const { id } = req.params;
            const { name, sequence_id, days, time, enabled } = req.body;

            const result = await updateSchedule(id, { name, sequence_id, days, time, enabled });

            if (result.changes === 0) {
                return res.status(404).json({ error: 'Zeitplan nicht gefunden' });
            }

            console.log(`✅ Zeitplan aktualisiert: #${id}`);

            reloadAllCronJobs();

            res.json({
                success: true,
                message: 'Zeitplan aktualisiert'
            });
        } catch (err) {
            console.error('Fehler beim Aktualisieren des Zeitplans:', err);
            res.status(500).json({ error: err.message });
        }
    });

    // Zeitplan löschen
    router.delete('/:id', async (req, res) => {
        try {
            const { id } = req.params;
            const result = await deleteSchedule(id);

            if (result.changes === 0) {
                return res.status(404).json({ error: 'Zeitplan nicht gefunden' });
            }

            console.log(`✅ Zeitplan gelöscht: #${id}`);

            reloadAllCronJobs();

            res.json({
                success: true,
                message: 'Zeitplan gelöscht'
            });
        } catch (err) {
            console.error('Fehler beim Löschen des Zeitplans:', err);
            res.status(500).json({ error: err.message });
        }
    });

    // Zeitplan manuell starten
    router.post('/:id/run', async (req, res) => {
        const scheduleId = Number.parseInt(req.params.id, 10);

        if (isNaN(scheduleId)) {
            return res.status(400).json({ success: false, error: 'Ungültige Zeitplan-ID' });
        }

        try {
            // Zeitplan laden
            const schedule = await getScheduleDirectById(scheduleId);
            if (!schedule) {
                return res.status(404).json({ success: false, error: 'Zeitplan nicht gefunden' });
            }

            // Sequenz laden
            const sequence = await getSequenceById(schedule.sequence_id);
            if (!sequence) {
                return res.status(404).json({ success: false, error: 'Zugehörige Sequenz nicht gefunden' });
            }

            const zones = JSON.parse(sequence.zones);
            const totalDuration = zones.reduce((sum, z) => sum + (z.duration || 0), 0);

            console.log(`▶️ Zeitplan #${scheduleId} manuell gestartet: Sequenz "${sequence.name}"`);

            // Sequenz asynchron starten (nicht auf Abschluss warten)
            runSequence(zones, sequence.id, {
                trigger_type: 'manual',
                trigger_source: `schedule_${scheduleId}_manual`
            }).catch(err => {
                console.error(`❌ Fehler bei manuellem Start von Zeitplan #${scheduleId}:`, err);
            });

            res.json({
                success: true,
                message: `Zeitplan "${schedule.name || '#' + scheduleId}" gestartet`,
                sequence: sequence.name,
                zones_count: zones.length,
                total_duration: totalDuration
            });

        } catch (error) {
            console.error('Fehler beim manuellen Starten des Zeitplans:', error);
            res.status(500).json({ success: false, error: error.message });
        }
    });

    return router;
}

module.exports = createSchedulesRouter;
