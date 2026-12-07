
// migrations/001_add_seasonal_factors.js
// Migration: Saisonale Faktoren Tabelle

const Database = require('better-sqlite3');
const path = require('path');

const dbPath = path.join(__dirname, '../../../data/irrigation.db');

function runMigration() {
    console.log('🔄 Migration: Saisonale Faktoren wird ausgeführt...');

    let db;
    try {
        db = new Database(dbPath);
    } catch (err) {
        console.error('❌ Fehler beim Öffnen der Datenbank:', err);
        process.exit(1);
    }

    try {
        db.exec(`
            CREATE TABLE IF NOT EXISTS seasonal_factors (
                month INTEGER PRIMARY KEY CHECK(month >= 1 AND month <= 12),
                factor REAL DEFAULT 1.0 CHECK(factor >= 0.0 AND factor <= 2.0),
                description TEXT,
                updated_at DATETIME DEFAULT CURRENT_TIMESTAMP
            )
        `);
        console.log('✅ Tabelle seasonal_factors erstellt');
    } catch (err) {
        console.error('❌ Fehler beim Erstellen der Tabelle:', err);
        process.exit(1);
    }

    const stmt = db.prepare(`
        INSERT OR REPLACE INTO seasonal_factors (month, factor, description) 
        VALUES (?, ?, ?)
    `);

    const defaultFactors = [
        [1, 0.6, 'Januar - Winter'],
        [2, 0.7, 'Februar - Winter'],
        [3, 0.8, 'März - Frühling'],
        [4, 0.9, 'April - Frühling'],
        [5, 1.0, 'Mai - Frühling/Sommer'],
        [6, 1.0, 'Juni - Sommer'],
        [7, 1.0, 'Juli - Sommer'],
        [8, 1.0, 'August - Sommer'],
        [9, 0.9, 'September - Herbst'],
        [10, 0.8, 'Oktober - Herbst'],
        [11, 0.7, 'November - Herbst/Winter'],
        [12, 0.6, 'Dezember - Winter']
    ];

    const insertMany = db.transaction((factors) => {
        for (const [month, factor, description] of factors) {
            stmt.run(month, factor, description);
        }
    });
    insertMany(defaultFactors);
    console.log('✅ Standard saisonale Faktoren eingefügt');

    db.close();
    console.log('✅ Migration abgeschlossen');
}

// Direkt ausführen, wenn als Standalone-Script aufgerufen
if (require.main === module) {
    runMigration();
}

module.exports = { runMigration };