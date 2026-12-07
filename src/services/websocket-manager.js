const WebSocket = require('ws');

let wss = null;
let wsClients = new Set();

/**
 * Initialisiert den WebSocket-Server
 * @param {number} wsPort - Port für WebSocket-Server
 */
function initWebSocket(wsPort) {
    wss = new WebSocket.Server({ port: wsPort });
    wsClients = new Set();

    wss.on('connection', (ws) => {
        wsClients.add(ws);
        console.log('📱 WebSocket Client verbunden');

        ws.on('close', () => {
            wsClients.delete(ws);
        });
    });

    console.log(`🔌 WebSocket-Server läuft auf Port ${wsPort}`);
}

/**
 * Broadcastet eine Nachricht an alle WebSocket-Clients
 * @param {Object} data - Zu sendende Daten
 */
function broadcastToClients(data) {
    const message = JSON.stringify(data);
    wsClients.forEach(client => {
        if (client.readyState === WebSocket.OPEN) {
            client.send(message);
        }
    });
}

/**
 * Gibt die aktuelle Anzahl verbundener Clients zurück
 */
function getClientCount() {
    return wsClients.size;
}

module.exports = {
    initWebSocket,
    broadcastToClients,
    getClientCount,
    getClients: () => wsClients,
};
