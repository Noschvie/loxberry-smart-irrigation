// sequences.js
// Sequences-API Routes

const express = require('express');
const { getAllSequences, getSequenceById, getActiveZoneIds, createSequence, updateSequence, deleteSequence } = require('../database/queries');
const { runSequence } = require('../services/sequences');

function createSequencesRouter(deps) {
    const router = express.Router();
    const { stopAllZonesAndClearTimers } = deps;

    // Sequenzen abrufen
    router.get('/', async (req, res) => {
        try {
            const sequences = await getAllSequences();

            const parsedSequences = sequences.map(seq => ({
                ...seq,
                zones: JSON.parse(seq.zones)
            }));

            res.json(parsedSequences);
        } catch (err) {
            console.error('Fehler beim Abrufen der Sequenzen:', err);
            res.status(500).json({ error: err.message });
        }
    });

    // Sequenz ändern
    router.post('/', async (req, res) => {
        try {
            const { name, zones } = req.body;

            if (!name || !zones || zones.length === 0) {
                return res.status(400).json({ error: 'Name und Zonen erforderlich' });
            }

            const result = await createSequence(name, zones);

            console.log(`✅ Sequenz erstellt: ${name} (ID: ${result.lastID})`);

            res.json({
                success: true,
                id: result.lastID,
                message: 'Sequenz erstellt'
            });
        } catch (err) {
            console.error('Fehler beim Erstellen der Sequenz:', err);
            res.status(500).json({ error: err.message });
        }
    });

    // Sequenz bearbeiten (Name/Zonen aktualisieren)
    router.put('/:id', async (req, res) => {
        try {
            const { id } = req.params;
            const { name, zones } = req.body;

            if (!name || !zones || !Array.isArray(zones) || zones.length === 0) {
                return res.status(400).json({ success: false, error: 'Name und Zonen erforderlich' });
            }

            // Optional: rudimentäre Validierung
            for (const z of zones) {
                if (!Number.isInteger(z.zone_id) || !Number.isInteger(z.duration) || z.duration < 1) {
                    return res.status(400).json({ success: false, error: 'Ungültige Zonen-Daten' });
                }
            }

            const result = await updateSequence(id, name, zones);

            if (result.changes === 0) {
                return res.status(404).json({ success: false, error: 'Sequenz nicht gefunden' });
            }

            console.log(`✅ Sequenz aktualisiert: #${id} (${name})`);

            res.json({ success: true, message: 'Sequenz aktualisiert' });
        } catch (err) {
            console.error('Fehler beim Aktualisieren der Sequenz:', err);
            res.status(500).json({ success: false, error: err.message });
        }
    });

    // Sequenz löschen
    router.delete('/:id', async (req, res) => {
        try {
            const { id } = req.params;
            const result = await deleteSequence(id);

            if (result.changes === 0) {
                return res.status(404).json({ error: 'Sequenz nicht gefunden' });
            }

            console.log(`✅ Sequenz gelöscht: #${id}`);

            res.json({
                success: true,
                message: 'Sequenz gelöscht'
            });
        } catch (err) {
            console.error('Fehler beim Löschen der Sequenz:', err);
            res.status(500).json({ error: err.message });
        }
    });

    // Sequenz starten
    router.post('/:id/start', async (req, res) => {
        const { id } = req.params;

        try {
            // Dadurch wird sichergestellt, dass die Datenbank sauber ist.
            await stopAllZonesAndClearTimers(getActiveZoneIds, {
                trigger_type: 'sequence_interlock',
                trigger_source: 'auto_stop_before_sequence'
            });

            const sequence = await getSequenceById(id);
            if (!sequence) {
                return res.status(404).json({
                    success: false,
                    error: 'Sequenz nicht gefunden'
                });
            }

            const zones = JSON.parse(sequence.zones);

            runSequence(zones, sequence.id, {
                trigger_type: 'sequence',
                trigger_source: 'manual_start'
            }).catch(err => {
                console.error('Fehler beim Ausführen der Sequenz:', err);
            });

            res.json({
                success: true,
                message: `Sequenz "${sequence.name}" gestartet`,
                zones: zones.length
            });

        } catch (error) {
            res.status(400).json({
                success: false,
                error: error.message
            });
        }
    });

    return router;
}

module.exports = createSequencesRouter;