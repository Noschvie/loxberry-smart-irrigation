// Datenbank Hilfsfunktionen
const { getDatabase } = require('./init');

/**
 * Generische Hilfsfunktion für db.all Abfragen
 */
function dbAll(sql, params = []) {
    const db = getDatabase();
    return new Promise((resolve, reject) => {
        try {
            const rows = db.prepare(sql).all(...params);
            resolve(rows);
        } catch (err) {
            reject(err);
        }
    });
}

/**
 * Generische Hilfsfunktion für db.get Abfragen
 */
function dbGet(sql, params = []) {
    const db = getDatabase();
    return new Promise((resolve, reject) => {
        try {
            const row = db.prepare(sql).get(...params);
            resolve(row);
        } catch (err) {
            reject(err);
        }
    });
}

/**
 * Generische Hilfsfunktion für db.run Abfragen
 */
function dbRun(sql, params = []) {
    const db = getDatabase();
    return new Promise((resolve, reject) => {
        try {
            const info = db.prepare(sql).run(...params);
            // Kompatibilität zu sqlite3: lastID / changes bereitstellen
            resolve({ lastID: info.lastInsertRowid, changes: info.changes });
        } catch (err) {
            reject(err);
        }
    });
}

// ============================================
// ZONES - db.all() und db.get()
// ============================================

/**
 * Holt alle Zonen
 */
function getAllZones() {
    return dbAll('SELECT * FROM zones ORDER BY id', []);
}

/**
 * Holt eine Zone nach ID
 */
function getZoneById(zoneId) {
    return dbGet('SELECT * FROM zones WHERE id = ?', [zoneId]);
}

/**
 * Holt alle aktiven Zone-IDs
 */
function getActiveZoneIds() {
    return dbAll('SELECT id FROM zones WHERE is_active = 1', [])
        .then(rows => rows.map(r => r.id));
}

/**
 * Holt nur die Zone-IDs (speichereffizient)
 */
function getZoneIds() {
    return dbAll('SELECT id FROM zones', [])
        .then(rows => rows.map(r => r.id));
}

/**
 * Holt Kontrollmethoden-Statistiken
 */
function getZoneControlStats() {
    return dbAll(`
        SELECT 
            control_method,
            COUNT(*) as count,
            SUM(CASE WHEN enabled = 1 THEN 1 ELSE 0 END) as enabled_count
        FROM zones
        GROUP BY control_method
    `, []);
}

/**
 * Holt eine Zone nach Tasmota Topic und Relay-Nummer
 * @param {string} tasmotaTopic - Tasmota Device Name
 * @param {number} tasmotaRelay - Relay-Nummer
 */
function getZoneByTasmotaTopicAndRelay(tasmotaTopic, tasmotaRelay) {
    return dbGet(
        'SELECT * FROM zones WHERE tasmota_topic = ? AND tasmota_relay = ?',
        [tasmotaTopic, tasmotaRelay]
    );
}

/**
 * Holt alle aktivierten Zeitpläne
 * @returns {Promise<Array>}
 */
function getAllEnabledSchedules() {
    return dbAll('SELECT * FROM schedules WHERE enabled = 1', []);
}

/**
 * Holt Winter Mode Status
 * @returns {Promise<boolean>}
 */
async function isWinterModeEnabled() {
    const row = await dbGet('SELECT enabled FROM winter_mode WHERE id = 1', []);
    return row ? row.enabled === 1 : false;
}

/**
 * Holt den Status und Aktivierungszeitpunkt des Wintermodus
 * @returns {Promise<{enabled: boolean, activatedAt: string|null}>}
 */
async function getWinterMode() {
    const row = await dbGet('SELECT enabled, activated_at FROM winter_mode WHERE id = 1', []);
    return {
        enabled: row ? row.enabled === 1 : false,
        activatedAt: row ? row.activated_at : null
    };
}

/**
 * Aktualisiert den Wintermodus und dessen Aktivierungszeitpunkt
 * @param {boolean} enabled - True zum Aktivieren, false zum Deaktivieren
 * @returns {Promise<{lastID: number, changes: number}>}
 */
function updateWinterMode(enabled) {
    const activatedAt = enabled ? new Date().toISOString() : null;
    return dbRun(
        'UPDATE winter_mode SET enabled = ?, activated_at = ?, updated_at = CURRENT_TIMESTAMP WHERE id = 1',
        [enabled ? 1 : 0, activatedAt]
    );
}

/**
 * Holt alle Zonen mit Feuchtigkeitssensor
 * @returns {Promise<Array>}
 */
function getZonesWithMoisture() {
    return dbAll('SELECT * FROM zones WHERE moisture IS NOT NULL', []);
}

/**
 * Holt Setting-Wert nach Schlüssel
 * @param {string} key - Setting-Schlüssel
 * @param {any} defaultValue - Default-Wert wenn nicht vorhanden
 * @returns {Promise}
 */
function getSettingValue(key, defaultValue = null) {
    return dbGet('SELECT value FROM settings WHERE key = ?', [key])
        .then(row => row ? row.value : defaultValue);
}

/**
 * Aktualisiert den aktiven Status einer Zone (für Tasmota Feedback)
 * @param {number} zoneId - Zone ID
 * @param {boolean} isActive - True = aktivieren, False = deaktivieren
 */
function updateZoneActiveStatus(zoneId, isActive) {
    // Nur den aktiven Status aktualisieren
    // last_watered wird nicht hier aktualisiert, um zu vermeiden, dass es
    // bei jedem Tasmota-Statusbericht auf die aktuelle Zeit gesetzt wird
    // (z.B. beim Container-Neustart)
    const sql = 'UPDATE zones SET is_active = ? WHERE id = ?';
    return dbRun(sql, [isActive ? 1 : 0, zoneId]);
}

/**
 * Aktualisiert den aktiven Status einer Zone UND last_watered, wenn gestoppt wird
 * Wird verwendet, wenn wir wissen, dass die Zone wirklich beendet wurde (z.B. von Tasmota)
 * @param {number} zoneId - Zone ID
 * @param {boolean} isActive - True = aktivieren, False = deaktivieren
 */
async function updateZoneActiveStatusWithLastWatered(zoneId, isActive) {
    // Erst den aktuellen Status holen
    const zone = await dbGet('SELECT is_active FROM zones WHERE id = ?', [zoneId]);

    if (!zone) {
        throw new Error(`Zone ${zoneId} nicht gefunden`);
    }

    // Nur last_watered aktualisieren, wenn die Zone von aktiv zu inaktiv wechselt
    if (zone.is_active === 1 && !isActive) {
        // Zone wird gestoppt - aktualisiere last_watered
        const sql = "UPDATE zones SET is_active = 0, last_watered = datetime('now','localtime') WHERE id = ?";
        return dbRun(sql, [zoneId]);
    } else if (!zone.is_active && isActive) {
        // Zone wird gestartet
        const sql = 'UPDATE zones SET is_active = 1 WHERE id = ?';
        return dbRun(sql, [zoneId]);
    } else {
        // Kein Zustandswechsel
        return updateZoneActiveStatus(zoneId, isActive);
    }
}

/**
 * Holt eine Zone nach Tasmota Topic
 * @param {string} tasmotaTopic - Tasmota Device Name
 */
function getZoneByTasmotaTopic(tasmotaTopic) {
    return dbGet(
        'SELECT * FROM zones WHERE tasmota_topic = ?',
        [tasmotaTopic]
    );
}

/**
 * Holt alle Tasmota-Geräte mit ihren Relay-Nummern (für MQTT Subscribe)
 * @returns {Promise<Array>} Array von {tasmota_topic, tasmota_relay}
 */
function getDistinctTasmotaDevices() {
    return dbAll(
        'SELECT DISTINCT tasmota_topic, tasmota_relay FROM zones WHERE tasmota_topic IS NOT NULL',
        []
    );
}

/**
 * Aktualisiert Moisture-Wert für eine Zone basierend auf Tasmota Topic
 * @param {string} tasmotaTopic - Tasmota Device Name
 * @param {number} moisture - Feuchtigkeitswert (0-100)
 * @returns {Promise} mit info über geänderte Reihen
 */
function updateZoneMoistureByTasmotaTopic(tasmotaTopic, moisture) {
    return dbRun(
        'UPDATE zones SET moisture = ? WHERE tasmota_topic = ?',
        [moisture, tasmotaTopic]
    );
}

/**
 * Aktualisiert Moisture-Wert für eine Zone basierend auf Zone ID
 * @param {number} zoneId - Zone ID
 * @param {number} moisture - Feuchtigkeitswert (0-100)
 * @returns {Promise} mit info über geänderte Reihen
 */
function updateZoneMoistureById(zoneId, moisture) {
    return dbRun(
        'UPDATE zones SET moisture = ? WHERE id = ?',
        [moisture, zoneId]
    );
}

// ============================================
// SCHEDULES - db.all() und db.get()
// ============================================

/**
 * Holt alle Zeitpläne mit Sequenz-Informationen
 */
function getAllSchedules() {
    return dbAll(`
        SELECT 
            s.*,
            seq.name as sequence_name,
            seq.zones as sequence_zones
        FROM schedules s
        LEFT JOIN sequences seq ON s.sequence_id = seq.id
        ORDER BY s.time
    `, []);
}

/**
 * Holt einen Zeitplan nach ID mit Sequenz-Informationen
 */
function getScheduleById(scheduleId) {
    return dbGet(`
        SELECT 
            s.*,
            seq.name as sequence_name,
            seq.zones as sequence_zones
        FROM schedules s
        LEFT JOIN sequences seq ON s.sequence_id = seq.id
        WHERE s.id = ?
    `, [scheduleId]);
}

/**
 * Holt einen Zeitplan direkt nach ID (ohne Join)
 */
function getScheduleDirectById(scheduleId) {
    return dbGet('SELECT * FROM schedules WHERE id = ?', [scheduleId]);
}

// ============================================
// SEQUENCES - db.all() und db.get()
// ============================================

/**
 * Holt alle Sequenzen
 */
function getAllSequences() {
    return dbAll('SELECT * FROM sequences ORDER BY created_at DESC', []);
}

/**
 * Holt eine Sequenz nach ID
 */
function getSequenceById(sequenceId) {
    return dbGet('SELECT * FROM sequences WHERE id = ?', [sequenceId]);
}

// ============================================
// HISTORY - db.all()
// ============================================

/**
 * Holt History-Einträge mit optionalem Filtering
 * @param {number} limit - Maximale Anzahl von Einträgen (default: 100)
 * @param {number} zoneId - Optional: Filtern nach Zone-ID
 */
function getHistory(limit = 100, zoneId = null) {
    // Validierung des Limits
    if (limit < 1) limit = 1;
    if (limit > 1000) limit = 1000;

    let sql = 'SELECT * FROM history';
    let params = [];

    if (zoneId) {
        sql += ' WHERE zone_id = ?';
        params.push(zoneId);
    }

    sql += ' ORDER BY created_at DESC LIMIT ?';
    params.push(limit);

    return dbAll(sql, params);
}

// ============================================
// HISTORY - db.run() (INSERT)
// ============================================

/**
 * Schreibt einen Wassering-Starteintrag in die History
 * @param {number} zoneId - Zone ID
 * @param {string} zoneName - Zone Name
 * @param {string} triggerType - Trigger-Typ (z.B. 'manual', 'schedule', 'moisture')
 * @param {string} triggerSource - Trigger-Quelle (z.B. 'user', 'scheduler', 'auto-watering')
 * @param {number} duration - Dauer in Minuten
 * @param {string} controlMethod - Steuerungsmethode (loxone, tasmota, mqtt)
 * @returns {Promise}
 */
function writeHistoryStart(zoneId, zoneName, triggerType, triggerSource, duration, controlMethod) {
    const sql = `INSERT INTO history (zone_id, zone_name, action, trigger_type, trigger_source, duration, start_time, control_method) 
                 VALUES (?, ?, 'start', ?, ?, ?, datetime('now','localtime'), ?)`;
    return dbRun(sql, [zoneId, zoneName, triggerType || 'manual', triggerSource || 'unknown', duration || 10, controlMethod]);
}

/**
 * Schreibt einen Wassering-Stopeintrag in die History
 * @param {number} zoneId - Zone ID
 * @param {string} zoneName - Zone Name
 * @param {string} triggerType - Trigger-Typ (z.B. 'manual', 'schedule', 'moisture')
 * @param {string} triggerSource - Trigger-Quelle (z.B. 'user', 'scheduler', 'auto-watering')
 * @param {string} controlMethod - Steuerungsmethode (loxone, tasmota, mqtt)
 * @returns {Promise}
 */
function writeHistoryStop(zoneId, zoneName, triggerType, triggerSource, controlMethod) {
    const sql = `INSERT INTO history (zone_id, zone_name, action, trigger_type, trigger_source, end_time, control_method) 
                 VALUES (?, ?, 'stop', ?, ?, datetime('now','localtime'), ?)`;
    return dbRun(sql, [zoneId, zoneName, triggerType || 'manual', triggerSource || 'unknown', controlMethod]);
}

// ============================================
// DATABASE SCHEMA
// ============================================

/**
 * Holt das Database Schema
 */
function getDatabaseSchema() {
    return dbAll(`
        SELECT
            m.name as table_name,
            m.type,
            p.name as column_name,
            p.type as column_type,
            p.dflt_value as default_value,
            p."notnull",
            p.pk
        FROM sqlite_master m
        LEFT JOIN pragma_table_info(m.name) p
        WHERE m.type = 'table'
        ORDER BY m.name, p.cid
    `, []);
}

// ============================================
// EXPORT / BACKUP
// ============================================

/**
 * Exportiert alle Zonen
 */
function exportAllZones() {
    return dbAll('SELECT * FROM zones ORDER BY id', []);
}

/**
 * Exportiert alle Sequenzen
 */
function exportAllSequences() {
    return dbAll('SELECT * FROM sequences ORDER BY created_at DESC', []);
}

/**
 * Exportiert alle Zeitpläne
 */
function exportAllSchedules() {
    return dbAll('SELECT * FROM schedules ORDER BY time', []);
}

// ============================================
// ZONES - db.run() (INSERT, UPDATE, DELETE)
// ============================================

/**
 * Erstellt eine neue Zone
 */
function createZone(name, position, loxone_output, loxone_input = '') {
    const sql = `INSERT INTO zones (name, position, loxone_output, loxone_input, moisture, is_active) 
                 VALUES (?, ?, ?, ?, 0, 0)`;
    return dbRun(sql, [name, position || 'unbekannt', loxone_output, loxone_input]);
}

/**
 * Löscht eine Zone nach ID
 */
function deleteZone(zoneId) {
    return dbRun('DELETE FROM zones WHERE id = ?', [zoneId]);
}

/**
 * Aktualisiert Zone-Einstellungen
 */
function updateZoneSettings(zoneId, { name, moisture_threshold, moisture_optimal, auto_water_enabled, default_duration }) {
    const updates = [];
    const values = [];

    if (name !== undefined) {
        updates.push('name = ?');
        values.push(name);
    }
    if (moisture_threshold !== undefined) {
        updates.push('moisture_threshold = ?');
        values.push(moisture_threshold);
    }
    if (moisture_optimal !== undefined) {
        updates.push('moisture_optimal = ?');
        values.push(moisture_optimal);
    }
    if (auto_water_enabled !== undefined) {
        updates.push('auto_water_enabled = ?');
        values.push(auto_water_enabled ? 1 : 0);
    }
    if (default_duration !== undefined) {
        updates.push('default_duration = ?');
        values.push(default_duration);
    }

    if (updates.length === 0) {
        return Promise.reject(new Error('Keine Felder zum Aktualisieren'));
    }

    values.push(zoneId);
    const sql = `UPDATE zones SET ${updates.join(', ')} WHERE id = ?`;

    return dbRun(sql, values);
}

/**
 * Aktualisiert Zone Control-Methode
 */
function updateZoneControl(zoneId, { control_method, loxone_output, tasmota_topic, tasmota_relay, mqtt_control_topic, mqtt_payload_format, mqtt_retain }) {
    const updates = [];
    const values = [];

    if (control_method) { updates.push('control_method = ?'); values.push(control_method); }
    if (loxone_output !== undefined) { updates.push('loxone_output = ?'); values.push(loxone_output); }
    if (tasmota_topic !== undefined) { updates.push('tasmota_topic = ?'); values.push(tasmota_topic); }
    if (tasmota_relay !== undefined) { updates.push('tasmota_relay = ?'); values.push(tasmota_relay); }
    if (mqtt_control_topic !== undefined) { updates.push('mqtt_control_topic = ?'); values.push(mqtt_control_topic); }
    if (mqtt_payload_format !== undefined) { updates.push('mqtt_payload_format = ?'); values.push(mqtt_payload_format); }
    if (mqtt_retain !== undefined) { updates.push('mqtt_retain = ?'); values.push(mqtt_retain ? 1 : 0); }

    if (updates.length === 0) {
        return Promise.reject(new Error('Keine Felder zum Aktualisieren'));
    }

    values.push(zoneId);
    const sql = `UPDATE zones SET ${updates.join(', ')} WHERE id = ?`;

    return dbRun(sql, values);
}

// ============================================
// SCHEDULES - db.run() (INSERT, UPDATE, DELETE)
// ============================================

/**
 * Erstellt einen neuen Zeitplan
 */
function createSchedule(name, sequence_id, days, time, enabled = 1) {
    const sql = `INSERT INTO schedules (name, sequence_id, days, time, enabled) VALUES (?, ?, ?, ?, ?)`;
    return dbRun(sql, [name, sequence_id, days, time, enabled]);
}

/**
 * Aktualisiert einen Zeitplan
 */
function updateSchedule(scheduleId, { name, sequence_id, days, time, enabled }) {
    const updates = [];
    const values = [];

    if (name !== undefined) { updates.push('name = ?'); values.push(name); }
    if (sequence_id !== undefined) { updates.push('sequence_id = ?'); values.push(sequence_id); }
    if (days !== undefined) { updates.push('days = ?'); values.push(days); }
    if (time !== undefined) { updates.push('time = ?'); values.push(time); }
    if (enabled !== undefined) { updates.push('enabled = ?'); values.push(enabled); }

    if (updates.length === 0) {
        return Promise.reject(new Error('Keine Daten zum Aktualisieren'));
    }

    values.push(scheduleId);
    const sql = `UPDATE schedules SET ${updates.join(', ')} WHERE id = ?`;

    return dbRun(sql, values);
}

/**
 * Löscht einen Zeitplan nach ID
 */
function deleteSchedule(scheduleId) {
    return dbRun('DELETE FROM schedules WHERE id = ?', [scheduleId]);
}

// ============================================
// SEQUENCES - db.run() (INSERT, UPDATE, DELETE)
// ============================================

/**
 * Erstellt eine neue Sequenz
 */
function createSequence(name, zones) {
    const zonesJson = JSON.stringify(zones);
    return dbRun('INSERT INTO sequences (name, zones) VALUES (?, ?)', [name, zonesJson]);
}

/**
 * Aktualisiert eine Sequenz
 */
function updateSequence(sequenceId, name, zones) {
    const zonesJson = JSON.stringify(zones);
    return dbRun('UPDATE sequences SET name = ?, zones = ? WHERE id = ?', [name, zonesJson, sequenceId]);
}

/**
 * Löscht eine Sequenz nach ID
 */
function deleteSequence(sequenceId) {
    return dbRun('DELETE FROM sequences WHERE id = ?', [sequenceId]);
}

// ============================================
// IMPORT / BACKUP (db.run)
// ============================================

/**
 * Generische dbRun für Transaktionen (z.B. Import)
 */
function dbRunTransaction(sql, params = []) {
    return dbRun(sql, params);
}

// ============================================
// TRANSACTIONS
// ============================================

/**
 * Startet eine Transaktion
 */
function dbBeginTransaction() {
    return dbRun('BEGIN TRANSACTION', []);
}

/**
 * Committed eine Transaktion
 */
function dbCommit() {
    return dbRun('COMMIT', []);
}

/**
 * Rollback einer Transaktion
 */
function dbRollback() {
    return dbRun('ROLLBACK', []);
}

/**
 * Holt alle Settings mit optionalem Wildcard-Filter
 */
function getSettingsByPattern(pattern) {
    return dbAll(`SELECT * FROM settings WHERE key LIKE ?`, [pattern]);
}

/**
 * Aktualisiert multiple Zonen-Namen in einer Transaktion
 */
async function updateZoneNamesBatch(zones) {
    try {
        await dbBeginTransaction();

        for (const zone of zones) {
            if (!zone.id || !zone.name) continue;
            await dbRun('UPDATE zones SET name = ? WHERE id = ?', [zone.name, zone.id]);
        }

        await dbCommit();
        return { success: true, updated: zones.length };
    } catch (error) {
        await dbRollback();
        throw error;
    }
}

/**
 * Aktualisiert Daily Check Settings
 */
function updateDailyCheckSettings(enabled, time, mode, sequence_id) {
    const updates = [
        ['daily_check_enabled', enabled ? '1' : '0'],
        ['daily_check_time', time || '04:00'],
        ['daily_check_mode', mode || 'zones'],
        ['daily_check_sequence_id', sequence_id || null]
    ];

    return Promise.all(
        updates.map(([key, value]) =>
            dbRun('INSERT OR REPLACE INTO settings (key, value) VALUES (?, ?)', [key, value])
        )
    );
}

// ============================================
// SEASONAL FACTORS
// ============================================

/**
 * Holt den saisonalen Faktor für einen bestimmten Monat
 * @param {number} month - Monat (1-12)
 * @returns {Promise<Object>} Objekt mit {month, factor, description, updated_at}
 */
function getSeasonalFactorByMonth(month) {
    return dbGet(
        'SELECT * FROM seasonal_factors WHERE month = ?',
        [month]
    );
}

/**
 * Holt den saisonalen Faktor für den aktuellen Monat
 * @returns {Promise<number>} Faktor zwischen 0.0 und 1.0
 */
async function getSeasonalFactorForCurrentMonth() {
    const currentMonth = new Date().getMonth() + 1; // 1-12
    const row = await getSeasonalFactorByMonth(currentMonth);
    return row && row.factor !== undefined ? row.factor : 1.0;
}

/**
 * Holt alle saisonalen Faktoren
 * @returns {Promise<Array>}
 */
function getAllSeasonalFactors() {
    return dbAll(
        'SELECT * FROM seasonal_factors ORDER BY month',
        []
    );
}

/**
 * Setzt den saisonalen Faktor für einen Monat
 * @param {number} month - Monat (1-12)
 * @param {number} factor - Faktor (0.0-1.0)
 * @param {string} description - Optionale Beschreibung
 * @returns {Promise}
 */
function setSeasonalFactor(month, factor, description = null) {
    return dbRun(
        `UPDATE seasonal_factors
         SET factor = ?, description = ?, updated_at = datetime('now','localtime')
         WHERE month = ?`,
        [factor, description, month]
    );
}

/**
 * Holt die erste aktive Zone (außer einer bestimmten ID)
 * @param {number} excludeZoneId - Zone ID, die ausgeschlossen werden soll
 * @returns {Promise<Object|null>}
 */
function getActiveZone(excludeZoneId) {
    return dbGet(
        'SELECT * FROM zones WHERE is_active = 1 AND id != ?',
        [excludeZoneId]
    );
}

/**
 * Holt alle aktivierten Zonen, sortiert nach Priorität
 * @returns {Promise<Array>}
 */
function getAllEnabledZonesSorted() {
    return dbAll('SELECT * FROM zones WHERE enabled = 1 ORDER BY priority DESC', []);
}

/**
 * Holt den Namen einer Zone nach ID
 * @param {number} zoneId - Zone ID
 * @returns {Promise<string>} Zone Name oder "Zone {id}"
 */
async function getZoneNameById(zoneId) {
    const row = await dbGet('SELECT name FROM zones WHERE id = ?', [zoneId]);
    return row?.name || `Zone ${zoneId}`;
}

// ============================================
// WEATHER LOG
// ============================================

/**
 * Schreibt einen Wetter-Log-Eintrag in die Datenbank
 * @param {number} temperature - Temperatur in °C
 * @param {number} humidity - Luftfeuchte in %
 * @param {number} rainProbability - Regenwahrscheinlichkeit in %
 * @param {number} windSpeed - Windgeschwindigkeit in km/h
 * @param {string} description - Wetterbeschreibung
 * @returns {Promise}
 */
function writeWeatherLog(temperature, humidity, rainProbability, windSpeed, description) {
    return dbRun(
        'INSERT INTO weather_log (temperature, humidity, rain_probability, wind_speed, description) VALUES (?, ?, ?, ?, ?)',
        [temperature, humidity, rainProbability, windSpeed, description]
    );
}

module.exports = {
    // Generisch
    dbAll, dbGet, dbRun,
    dbRunTransaction,
    dbBeginTransaction,
    dbCommit,
    dbRollback,
    // Zones
    getAllZones,
    getZoneById,
    getActiveZoneIds,
    getActiveZone,
    getZoneIds,
    getZoneControlStats,
    getZoneByTasmotaTopicAndRelay,
    getZoneByTasmotaTopic,
    getZonesWithMoisture,
    getDistinctTasmotaDevices,
    updateZoneActiveStatus,
    updateZoneActiveStatusWithLastWatered,
    updateZoneMoistureByTasmotaTopic,
    updateZoneMoistureById,
    getAllEnabledZonesSorted,
    getZoneNameById,
    // Schedules
    getAllSchedules,
    getAllEnabledSchedules,
    getScheduleById,
    getScheduleDirectById,
    // Sequences
    getAllSequences,
    getSequenceById,
    // History
    getHistory,
    writeHistoryStart,
    writeHistoryStop,
    // Database
    getDatabaseSchema,
    // Export
    exportAllZones,
    exportAllSequences,
    exportAllSchedules,
    // CRUD
    createZone,
    deleteZone,
    updateZoneSettings,
    updateZoneControl,
    createSchedule,
    updateSchedule,
    deleteSchedule,
    createSequence,
    updateSequence,
    deleteSequence,
    getSettingsByPattern,
    updateZoneNamesBatch,
    updateDailyCheckSettings,
    getSettingValue,
    isWinterModeEnabled,
    getWinterMode,
    updateWinterMode,
    // Seasonal Factors
    getSeasonalFactorByMonth,
    getSeasonalFactorForCurrentMonth,
    getAllSeasonalFactors,
    setSeasonalFactor,
    // Weather Log
    writeWeatherLog,
};
