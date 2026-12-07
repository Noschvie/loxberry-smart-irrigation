const { getDatabase } = require('../database/init');

/**
 * Gibt die Datenbank-Instanz zurück.
 * Bei better-sqlite3 ist die DB nach initDatabase() sofort verfügbar.
 */
async function waitForDatabase() {
    const db = getDatabase();
    if (!db) {
        throw new Error('DB konnte nicht initialisiert werden (getDatabase() bleibt leer)');
    }
    return db;
}

module.exports = {
    waitForDatabase
};
