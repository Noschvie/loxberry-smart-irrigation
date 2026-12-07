// seasonal-factors.js
// Seasonal factors API Routes

const express = require('express');
const {
    getAllSeasonalFactors,
    setSeasonalFactor,
    getSeasonalFactor
} = require('../services/seasonal-adjustment');

function createSeasonalFactorsRouter(deps) {
    const router = express.Router();

    const { db } = deps;

    if (!db) throw new Error('database router: db fehlt');

    // Saisonale Faktoren abrufen
    router.get('/', async (req, res) => {
        try {
            const factors = await getAllSeasonalFactors();
            res.json(factors);
        } catch (error) {
            res.status(500).json({error: error.message});
        }
    });

    // Aktuellen saisonalen Faktor abrufen
    router.get('/current', async (req, res) => {
        try {
            const factor = await getSeasonalFactor();
            const currentMonth = new Date().getMonth() + 1;
            const monthNames = ['Januar', 'Februar', 'März', 'April', 'Mai', 'Juni',
                'Juli', 'August', 'September', 'Oktober', 'November', 'Dezember'];

            res.json({
                month: currentMonth,
                month_name: monthNames[currentMonth - 1],
                factor,
                percentage: Math.round(factor * 100)
            });
        } catch (error) {
            console.error('Fehler beim Abrufen des aktuellen Faktors:', error);
            res.status(500).json({ error: error.message });
        }
    });

    // Saisonalen Faktor für einen Monat setzen
    router.put('/:month', async (req, res) => {
        try {
            const month = parseInt(req.params.month);
            const { factor } = req.body;

            if (isNaN(month) || month < 1 || month > 12) {
                return res.status(400).json({ error: 'Ungültiger Monat (1-12 erwartet)' });
            }

            if (typeof factor !== 'number' || factor < 0 || factor > 1.0) {
                return res.status(400).json({ error: 'Ungültiger Faktor (0.0-1.0 erwartet)' });
            }

            await setSeasonalFactor(month, factor);
            res.json({
                success: true,
                month,
                factor,
                percentage: Math.round(factor * 100)
            });
        } catch (error) {
            console.error('Fehler beim Setzen des saisonalen Faktors:', error);
            res.status(400).json({ error: error.message });
        }
    });

    // Bulk-Update: Alle Faktoren auf einmal setzen
    router.post('/bulk', async (req, res) => {
        try {
            const { factors } = req.body;

            if (!Array.isArray(factors) || factors.length !== 12) {
                return res.status(400).json({ error: '12 Faktoren erwartet' });
            }

            for (let i = 0; i < factors.length; i++) {
                const month = i + 1;
                const factor = factors[i];

                if (typeof factor !== 'number' || factor < 0 || factor > 1.0) {
                    return res.status(400).json({
                        error: `Ungültiger Faktor für Monat ${month}: ${factor} (0.0-1.0 erwartet)`
                    });
                }

                await setSeasonalFactor(month, factor);
            }

            res.json({ success: true, message: 'Alle Faktoren aktualisiert' });
        } catch (error) {
            console.error('Fehler beim Bulk-Update:', error);
            res.status(500).json({ error: error.message });
        }
    });

    return router;
}

module.exports = createSeasonalFactorsRouter;