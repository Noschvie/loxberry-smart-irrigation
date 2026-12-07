// src/routes/operations.js
// Operations - generische Operationen wie "Alles stoppen"

const express = require('express');
const { getActiveZoneIds } = require('../database/queries');

function createOperationsRouter(deps) {
    const router = express.Router();
    const {
        stopAllZonesAndClearTimers,
        stopAllSequences,
    } = deps;

    if (typeof stopAllZonesAndClearTimers !== 'function') throw new Error('operations router: stopAllZonesAndClearTimers fehlt');
    if (typeof stopAllSequences !== 'function') throw new Error('operations router: stopAllSequences fehlt');

    // POST /api/operations/stop-all
    // Stoppt alle laufenden Zonen UND Sequenzen
    router.post('/stop-all', async (req, res) => {
        try {
            console.log('🛑 Benutzer fordert: Alle stoppen (Zonen + Sequenzen)');

            // Zonen stoppen
            const stoppedZones = await stopAllZonesAndClearTimers(
                getActiveZoneIds,
                {
                    trigger_type: 'manual',
                    trigger_source: 'web_ui_stop_all'
                }
            );

            // Sequenzen stoppen
            const stoppedSequences = stopAllSequences();

            res.json({
                success: true,
                message: `${stoppedZones} Zonen und ${stoppedSequences} Sequenzen gestoppt`,
                zones_stopped: stoppedZones,
                sequences_stopped: stoppedSequences
            });

        } catch (e) {
            console.error('❌ Fehler beim Stoppen:', e);
            res.status(500).json({
                success: false,
                error: e?.message || String(e)
            });
        }
    });

    return router;
}

module.exports = createOperationsRouter;
