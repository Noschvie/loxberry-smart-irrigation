// history.js
// History-API Routes

const express = require('express');
const { getHistory } = require('../database/queries');

function createHistoryRouter(deps) {
    const router = express.Router();
    const { } = deps;

    // History abrufen
    router.get('/', async (req, res) => {
        try {
            let limit = parseInt(req.query.limit) || 100;
            const zoneId = req.query.zone_id;

            const rows = await getHistory(limit, zoneId);
            res.json(rows);
        } catch (err) {
            res.status(500).json({error: err.message});
        }
    });

    return router;
}

module.exports = createHistoryRouter;
