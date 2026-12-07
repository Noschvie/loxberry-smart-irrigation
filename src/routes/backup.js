// backup.js
// Backup-API Routes

const path = require('path');
const fs = require('fs');
const express = require('express');
const { exportAllZones, exportAllSequences, exportAllSchedules, dbBeginTransaction, dbCommit, dbRollback, dbRunTransaction } = require('../database/queries');

function createBackupRouter(deps) {
    const router = express.Router();

    const { db, EXPORT_DIR, reloadAllCronJobs } = deps;

    if (!db) throw new Error('database router: db fehlt');

    // JSON Export (Zonen, Sequenzen, Zeitpläne)
    router.post('/export', async (req, res) => {
        try {
            const ensureDir = async (dir) => {
                await fs.promises.mkdir(dir, { recursive: true });
            };

            const zones = await exportAllZones();
            const sequencesRaw = await exportAllSequences();
            const schedulesRaw = await exportAllSchedules();

            const sequences = sequencesRaw.map((seq) => {
                let parsedZones;
                try {
                    parsedZones = JSON.parse(seq.zones);
                } catch (_) {
                    parsedZones = [];
                }
                return { ...seq, zones: parsedZones };
            });

            // Schedules: days von String zu Array parsen
            const schedules = schedulesRaw.map((sch) => {
                let parsedDays;
                try {
                    parsedDays = JSON.parse(sch.days);
                } catch (_) {
                    parsedDays = [];
                }
                return { ...sch, days: parsedDays };
            });

            const exportData = {
                exported_at: new Date().toISOString(),
                app: 'smart-irrigation',
                data: {
                    zones,
                    sequences,
                    schedules
                }
            };

            // Optional: als Datei speichern
            await ensureDir(EXPORT_DIR);
            const ts = exportData.exported_at.replace(/[:.]/g, '-');
            const fileName = `export_${ts}.json`;
            const filePath = path.join(EXPORT_DIR, fileName);

            await fs.promises.writeFile(filePath, JSON.stringify(exportData, null, 2), 'utf8');

            // Download erzwingen: Die Export-Daten direkt senden
            if (req.query.download === '1') {
                res.setHeader('Content-Type', 'application/json; charset=utf-8');
                res.setHeader('Content-Disposition', `attachment; filename="${fileName}"`);
                return res.json(exportData);
            }

            // Ohne Download: Nur Information, wo die Datei liegt
            res.json({ success: true, saved_to: filePath });
        } catch (error) {
            console.error('❌ Export-Fehler:', error);
            res.status(500).json({ success: false, error: error.message });
        }
    });

    // JSON Import (Zonen, Sequenzen, Zeitpläne)
    // erwartet den gleichen Payload, wie /api/export liefert.
    router.post('/import', async (req, res) => {
        try {
            const payload = req.body;

            if (!payload || !payload.data) {
                return res.status(400).json({ success: false, error: 'Ungültiges JSON: data fehlt' });
            }

            const zones = Array.isArray(payload.data.zones) ? payload.data.zones : [];
            const sequences = Array.isArray(payload.data.sequences) ? payload.data.sequences : [];
            const schedules = Array.isArray(payload.data.schedules) ? payload.data.schedules : [];

            for (const s of sequences) {
                if (s.zones && !Array.isArray(s.zones)) {
                    return res.status(400).json({ success: false, error: 'Ungültiges JSON: sequences[].zones muss ein Array sein' });
                }
            }

            await dbBeginTransaction();

            try {
                // REPLACE-Modus: Alle Daten löschen, bevor neue importiert werden (Reihenfolge wichtig)
                // noinspection SqlWithoutWhere
                await dbRunTransaction('DELETE FROM schedules');
                // noinspection SqlWithoutWhere
                await dbRunTransaction('DELETE FROM sequences');
                // noinspection SqlWithoutWhere
                await dbRunTransaction('DELETE FROM zones');

                // ZONES importieren (IDs beibehalten)
                for (const z of zones) {
                    if (z.id == null) continue;

                    const cols = [
                        'id', 'name', 'position', 'valve',
                        'loxone_output', 'loxone_input',
                        'tasmota_topic', 'tasmota_relay',
                        'mqtt_control_topic', 'mqtt_payload_format', 'mqtt_retain',
                        'control_method',
                        'enabled', 'priority', 'default_duration',
                        'moisture', 'moisture_threshold', 'moisture_optimal', 'auto_water_enabled',
                        'is_active', 'last_watered'
                    ];

                    const values = cols.map(c => (z[c] !== undefined ? z[c] : null));

                    await dbRunTransaction(
                        `INSERT OR REPLACE INTO zones (${cols.join(', ')})
                      VALUES (${cols.map(() => '?').join(', ')})`,
                        values
                    );
                }

                // SEQUENCES importieren
                for (const s of sequences) {
                    if (s.id == null) continue;

                    const zonesJson = JSON.stringify(Array.isArray(s.zones) ? s.zones : []);

                    await dbRunTransaction(
                        `INSERT OR REPLACE INTO sequences (id, name, zones, created_at)
                      VALUES (?, ?, ?, ?)`,
                        [s.id, s.name ?? '', zonesJson, s.created_at ?? null]
                    );
                }

                // SCHEDULES importieren
                for (const sch of schedules) {
                    if (sch.id == null) continue;

                    // days kann ein Array oder ein String sein – normalisieren
                    const daysValue = Array.isArray(sch.days)
                        ? JSON.stringify(sch.days)
                        : (sch.days ?? '[]');

                     await dbRunTransaction(
                        `INSERT OR REPLACE INTO schedules (id, name, sequence_id, days, time, enabled, created_at)
                          VALUES (?, ?, ?, ?, ?, ?, ?)`,
                        [
                            sch.id,
                            sch.name ?? '',
                            sch.sequence_id ?? null,
                            daysValue,
                            sch.time ?? '00:00',
                            sch.enabled ?? 1,
                            sch.created_at ?? null
                        ]
                    );
                }

                await dbCommit();

                // Cron-Jobs neu laden, damit neue/aktualisierte Zeitpläne aktiv werden
                reloadAllCronJobs();

                res.json({
                    success: true,
                    mode: 'replace',
                    imported: {
                        zones: zones.length,
                        sequences: sequences.length,
                        schedules: schedules.length
                    }
                });
            } catch (transactionError) {
                await dbRollback();
                // Fehler direkt verarbeiten
                console.error('❌ Transaktions-Fehler beim Import:', transactionError);
                res.status(500).json({ success: false, error: 'Datenbank-Transaktion fehlgeschlagen: ' + transactionError.message });
            }
        } catch (error) {
            console.error('❌ Allgemeiner Import-Fehler:', error);
            if (!res.headersSent) {
                res.status(400).json({ success: false, error: error.message });
            }
        }
    });

    return router;
}

module.exports = createBackupRouter;
