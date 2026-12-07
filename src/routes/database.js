// src/routes/database.js

const express = require('express');
const { getDatabaseSchema } = require('../database/queries');

function createDatabaseRouter(deps) {
    const router = express.Router();

    const { db, resetDatabase } = deps;

    if (!db) throw new Error('database router: db fehlt');

    // GET /api/database/schema
    router.get('/schema', async (req, res) => {
        try {
            const schema = await getDatabaseSchema();

            const tables = {};
            schema.forEach(row => {
                if (!tables[row.table_name]) {
                    tables[row.table_name] = {
                        name: row.table_name,
                        type: row.type,
                        columns: []
                    };
                }
                if (row.column_name) {
                    tables[row.table_name].columns.push({
                        name: row.column_name,
                        type: row.column_type,
                        default: row.default_value,
                        not_null: row.notnull === 1,
                        primary_key: row.pk === 1
                    });
                }
            });

            res.json({ success: true, tables: Object.values(tables) });
        } catch (err) {
            res.status(500).json({ error: err.message });
        }
    });

    // POST /api/database/reset (nur wenn nicht production)
    if (process.env.NODE_ENV !== 'production') {
        router.post('/reset', async (_req, res) => {
            if (typeof resetDatabase !== 'function') {
                return res.status(500).json({ error: 'resetDatabase ist nicht verfügbar (deps.resetDatabase fehlt)' });
            }

            try {
                await resetDatabase();
                res.json({ success: true, message: 'Datenbank zurückgesetzt und neu initialisiert' });
            } catch (error) {
                res.status(500).json({ error: error.message });
            }
        });
    }

    return router;
}

module.exports = createDatabaseRouter;