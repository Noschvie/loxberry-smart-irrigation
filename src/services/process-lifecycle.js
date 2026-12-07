const { activeTimers } = require('./timers');
const { stopAllCrons } = require('./scheduler');
const { publishSystemOffline, getMqttClientInstance } = require('./mqtt-config-manager');

let db = null;
let server = null;
let shuttingDown = false;

/**
 * Setzt die Runtime-Dependencies für Shutdown
 */
function setRuntimeDependencies(deps) {
    db = deps.db;
    if (deps.server) {
        server = deps.server;
    }
}

/**
 * Führt einen sauberen Shutdown des Servers durch
 */
async function shutdown(signal) {
    if (shuttingDown) return;
    shuttingDown = true;

    console.log(`⏹️ Server wird beendet... (Signal: ${signal})`);

    try {
        // HTTP-Server zuerst schließen, damit keine neuen Requests
        // mehr auf die (gleich geschlossene) DB zugreifen können
        if (server && typeof server.close === 'function') {
            await new Promise((resolve) => server.close(() => resolve()));
            console.log('🔌 HTTP-Server geschlossen');
        }

        // Timer & Crons stoppen
        activeTimers.forEach(timer => clearTimeout(timer));
        activeTimers.clear();
        stopAllCrons();

        // System-Status auf offline setzen
        const mqttClient = getMqttClientInstance();
        if (mqttClient && mqttClient.connected) {
            await publishSystemOffline();

            // Nach kurzer Verzögerung MQTT schließen
            await new Promise(resolve => {
                setTimeout(() => {
                    mqttClient.end();
                    resolve();
                }, 500);
            });
        }

        // DB schließen (better-sqlite3 ist synchron, KEIN Callback!)
        if (db && typeof db.close === 'function') {
            db.close();
            console.log('✅ Datenbankverbindung geschlossen');
        }

        console.log('✅ Sauberer Shutdown abgeschlossen');
    } catch (err) {
        console.error('❌ Fehler beim Shutdown:', err);
    } finally {
        process.exit(0);
    }
}

/**
 * Registriert die Signal-Handler für Shutdown
 */
function registerSignalHandlers() {
    process.on('SIGINT', () => shutdown('SIGINT'));   // Ctrl+C
    process.on('SIGTERM', () => shutdown('SIGTERM')); // docker compose stop
}

module.exports = {
    shutdown,
    registerSignalHandlers,
    setRuntimeDependencies,
    isShuttingDown: () => shuttingDown,
};
