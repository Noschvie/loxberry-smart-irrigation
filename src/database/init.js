// init.js
// Datenbank-Initialisierung

// Constants
const MAX_NUM_ZONES = 12;

const Database = require('better-sqlite3');
const path = require('path');

const dbPath = path.join(__dirname, '../../data/irrigation.db');
let db;

function getDatabase() {
    return db;
}

// DATENBANK-INITIALISIERUNG

function initDatabase() {
    console.log('📦 Initialisiere Datenbank (', dbPath, ')');

    try {
        db = new Database(dbPath);
        db.pragma('journal_mode = WAL');
        console.log('✅ Datenbank verbunden');
    } catch (err) {
        console.error('❌ Fehler beim Öffnen der Datenbank:', err);
        process.exit(1);
    }

    // ============================================
    // Tabellen anlegen (mehrere Statements auf einmal)
    // ============================================
    db.exec(`
        CREATE TABLE IF NOT EXISTS users (
            id INTEGER PRIMARY KEY AUTOINCREMENT,
            username TEXT UNIQUE NOT NULL,
            password TEXT NOT NULL,
            role TEXT DEFAULT 'user',
            created_at DATETIME DEFAULT CURRENT_TIMESTAMP
        );

        CREATE TABLE IF NOT EXISTS zones (
            id INTEGER PRIMARY KEY AUTOINCREMENT,
            name TEXT NOT NULL,
            position INTEGER,
            valve TEXT,
            loxone_output TEXT,
            loxone_input TEXT,
            tasmota_topic TEXT,
            tasmota_relay INTEGER DEFAULT 1,
            mqtt_control_topic TEXT,
            mqtt_payload_format TEXT DEFAULT 'text',
            mqtt_retain INTEGER DEFAULT 0,
            control_method TEXT DEFAULT 'tasmota',
            enabled INTEGER DEFAULT 1,
            priority INTEGER DEFAULT 5,
            default_duration INTEGER DEFAULT 10,
            moisture INTEGER DEFAULT 0,
            moisture_threshold INTEGER DEFAULT 30,
            moisture_optimal INTEGER DEFAULT 60,
            auto_water_enabled INTEGER DEFAULT 0,
            is_active INTEGER DEFAULT 0,
            last_watered DATETIME,
            created_at DATETIME DEFAULT CURRENT_TIMESTAMP
        );

        CREATE TABLE IF NOT EXISTS config (
            key TEXT PRIMARY KEY,
            value TEXT,
            updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
        );

        CREATE TABLE IF NOT EXISTS settings (
            key TEXT PRIMARY KEY,
            value TEXT,
            updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
        );

        CREATE TABLE IF NOT EXISTS sequences (
            id INTEGER PRIMARY KEY AUTOINCREMENT,
            name TEXT NOT NULL,
            zones TEXT NOT NULL,
            created_at DATETIME DEFAULT CURRENT_TIMESTAMP
        );

        CREATE TABLE IF NOT EXISTS schedules (
            id INTEGER PRIMARY KEY AUTOINCREMENT,
            name TEXT,
            sequence_id INTEGER,
            zone_id INTEGER,
            days TEXT NOT NULL,
            days_of_week TEXT,
            time TEXT NOT NULL,
            duration INTEGER,
            enabled INTEGER DEFAULT 1,
            smart_mode INTEGER DEFAULT 0,
            created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
            FOREIGN KEY (sequence_id) REFERENCES sequences(id) ON DELETE CASCADE,
            FOREIGN KEY (zone_id) REFERENCES zones(id) ON DELETE CASCADE
        );

        CREATE TABLE IF NOT EXISTS history (
            id INTEGER PRIMARY KEY AUTOINCREMENT,
            zone_id INTEGER,
            zone_name TEXT,
            action TEXT,
            trigger_type TEXT,
            trigger_source TEXT,
            control_method TEXT,
            duration INTEGER,
            start_time DATETIME,
            end_time DATETIME,
            created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
            FOREIGN KEY (zone_id) REFERENCES zones(id) ON DELETE SET NULL
        );

        CREATE TABLE IF NOT EXISTS weather_log (
            id INTEGER PRIMARY KEY AUTOINCREMENT,
            temperature REAL,
            humidity INTEGER,
            rain_probability INTEGER,
            wind_speed REAL,
            description TEXT,
            timestamp DATETIME DEFAULT CURRENT_TIMESTAMP
        );

        CREATE TABLE IF NOT EXISTS winter_mode (
            id INTEGER PRIMARY KEY DEFAULT 1,
            enabled INTEGER DEFAULT 0,
            activated_at DATETIME,
            updated_at DATETIME DEFAULT CURRENT_TIMESTAMP,
            CHECK (id = 1)
        );

        CREATE TABLE IF NOT EXISTS seasonal_factors (
            month INTEGER PRIMARY KEY CHECK(month >= 1 AND month <= 12),
            factor REAL DEFAULT 1.0 CHECK(factor >= 0.0 AND factor <= 1.0),
            description TEXT,
            updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
        );

        CREATE INDEX IF NOT EXISTS idx_zones_tasmota ON zones(tasmota_topic);
        CREATE INDEX IF NOT EXISTS idx_zones_control ON zones(control_method);
        CREATE INDEX IF NOT EXISTS idx_zones_active ON zones(is_active);
        CREATE INDEX IF NOT EXISTS idx_history_zone ON history(zone_id, created_at);
    `);

    // ============================================
    // Standard-Daten: Winter Mode
    // ============================================
    db.prepare(`INSERT OR IGNORE INTO winter_mode (id, enabled) VALUES (1, 0)`).run();

    // Standard Settings
    db.exec(`INSERT OR IGNORE INTO settings (key, value) VALUES 
        ('daily_check_enabled', '0'),
        ('daily_check_time', '04:00'),
        ('daily_check_mode', 'zones'),
        ('daily_check_sequence_id', NULL)
    `);

    // ============================================
    // Seasonal Factors seeden (nur wenn leer)
    // ============================================
    const seasonalCount = db.prepare('SELECT COUNT(*) as count FROM seasonal_factors').get();
    if (seasonalCount && seasonalCount.count === 0) {
        console.log('🌍 Erstelle Standard saisonale Faktoren...');
        const stmt = db.prepare(`
            INSERT INTO seasonal_factors (month, factor, description) 
            VALUES (?, ?, ?)
        `);

        const defaultFactors = [
            [1, 0, 'Januar - Winter'],
            [2, 0, 'Februar - Winter'],
            [3, 0, 'März - Frühling'],
            [4, 0.6, 'April - Frühling'],
            [5, 0.8, 'Mai - Frühling/Sommer'],
            [6, 0.9, 'Juni - Sommer'],
            [7, 1.0, 'Juli - Sommer'],
            [8, 1.0, 'August - Sommer'],
            [9, 0.9, 'September - Herbst'],
            [10, 0.7, 'Oktober - Herbst'],
            [11, 0, 'November - Herbst/Winter'],
            [12, 0, 'Dezember - Winter']
        ];

        const insertMany = db.transaction((factors) => {
            for (const [month, factor, description] of factors) {
                stmt.run(month, factor, description);
            }
        });
        insertMany(defaultFactors);
        console.log('✅ 12 Standard saisonale Faktoren erstellt');
    } else {
        console.log(`📊 ${seasonalCount.count} saisonale Faktoren bereits vorhanden`);
    }

    // ============================================
    // Standard-Zonen erstellen (nur wenn leer)
    // ============================================
    const zoneCount = db.prepare('SELECT COUNT(*) as count FROM zones').get();
    if (zoneCount.count === 0) {
        console.log('🏗️ Erstelle Standard-Zonen...');
        const stmt = db.prepare(`
            INSERT INTO zones (
                name, tasmota_topic, tasmota_relay, valve, position, control_method
            ) VALUES (?, ?, ?, ?, ?, 'tasmota')
        `);

        const insertZones = db.transaction(() => {
            for (let i = 1; i <= MAX_NUM_ZONES; i++) {
                stmt.run(`Zone ${i}`, `Power${i}`, `${i}`, `Valve${i}`, i);
            }
        });
        insertZones();
        console.log(`✅ ${MAX_NUM_ZONES} Standard-Zonen erstellt (Tasmota)`);
    } else {
        console.log(`📊 ${zoneCount.count} Zonen bereits vorhanden`);
    }

    console.log('✅ Datenbank-Tabellen initialisiert');

    // Views erstellen
    createDatabaseViews();
}

// ============================================
// OPTIONAL: View für bessere Übersicht
// ============================================

function createDatabaseViews() {
    db.exec(`
        CREATE VIEW IF NOT EXISTS v_zone_overview AS
        SELECT 
            z.id,
            z.name,
            z.control_method,
            CASE z.control_method
                WHEN 'loxone' THEN z.loxone_output
                WHEN 'tasmota' THEN z.tasmota_topic || ' (POWER' || z.tasmota_relay || ')'
                WHEN 'mqtt' THEN z.mqtt_control_topic
                ELSE 'unknown'
            END as control_target,
            z.enabled,
            z.is_active,
            z.moisture,
            z.moisture_threshold,
            z.last_watered
        FROM zones z
        ORDER BY z.position, z.id;

        CREATE VIEW IF NOT EXISTS v_history_summary AS
        SELECT 
            h.zone_name,
            h.control_method,
            COUNT(*) as watering_count,
            SUM(h.duration) as total_minutes,
            MAX(h.end_time) as last_watering,
            AVG(h.duration) as avg_duration
        FROM history h
        WHERE h.action = 'start'
        GROUP BY h.zone_id, h.zone_name, h.control_method
        ORDER BY watering_count DESC;
    `);

    console.log('✅ Database Views erstellt');
}

// ============================================
// HILFSFUNKTION: DB-Schema ausgeben (Debug)
// ============================================

function printDatabaseSchema() {
    const tables = db.prepare(`SELECT name, sql FROM sqlite_master 
            WHERE type='table' 
            ORDER BY name`).all();

    console.log('\n📊 DATABASE SCHEMA:');
    console.log('==================');
    tables.forEach(table => {
        console.log(`\n${table.name}:`);
        console.log(table.sql);
    });
}

// ============================================
// CLEANUP-FUNKTION (für Tests)
// ============================================

function resetDatabase() {
    db.exec(`
        DROP TABLE IF EXISTS users;
        DROP TABLE IF EXISTS zones;
        DROP TABLE IF EXISTS config;
        DROP TABLE IF EXISTS settings;
        DROP TABLE IF EXISTS sequences;
        DROP TABLE IF EXISTS schedules;
        DROP TABLE IF EXISTS history;
        DROP TABLE IF EXISTS weather_log;
        DROP TABLE IF EXISTS winter_mode;
        DROP VIEW IF EXISTS v_zone_overview;
        DROP VIEW IF EXISTS v_history_summary;
    `);

    console.log('🗑️ Datenbank zurückgesetzt');

    // Neu initialisieren
    initDatabase();
    return Promise.resolve();
}

module.exports = {
    getDatabase,
    initDatabase,
    createDatabaseViews,
    printDatabaseSchema,
    resetDatabase,
};
