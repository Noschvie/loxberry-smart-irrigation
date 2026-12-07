const { getBaseTopic } = require('./mqtt');
const {
    getZoneByTasmotaTopicAndRelay,
    getZoneByTasmotaTopic,
    updateZoneActiveStatusWithLastWatered,
    updateZoneMoistureByTasmotaTopic,
    updateZoneMoistureById,
    getZoneById,
} = require('../database/queries');
const { broadcastToClients } = require('./websocket-manager');

// Deduplizierungs-Map für Tasmota Status Updates
const tasmotaStatusDedup = new Map();
const TASMOTA_DEDUP_TIMEOUT = 500; // ms

let runtimeMqttConfig = {};
let zoneRunnerFunctions = {};

/**
 * Setzt die Runtime-MQTT-Config für Message-Handling
 */
function setMqttConfig(config) {
    runtimeMqttConfig = config;
}

/**
 * Setzt die Zone-Runner-Funktionen für externe Dependencies
 */
function setZoneRunnerFunctions(functions) {
    zoneRunnerFunctions = functions;
}

/**
 * Hauptfunktion zur MQTT-Message-Verarbeitung
 */
function handleMqttMessage(topic, message) {
    try {
        const baseTopic = getBaseTopic();
        const parts = topic.split('/');
        const baseDepth = baseTopic.split('/').length;

        // Zone Command Handler
        if (parts.slice(0, baseDepth).join('/') === baseTopic &&
            parts[baseDepth] === 'command' &&
            parts[baseDepth + 1] === 'zone') {
            handleZoneCommand(parts, baseDepth, message);
        }
        // Zone Moisture Handler
        else if (parts.slice(0, baseDepth).join('/') === baseTopic &&
            parts[baseDepth] === 'moisture' &&
            parts[baseDepth + 1] === 'zone') {
            handleZoneMoisture(parts, baseDepth, message);
        }
        // Tasmota RESULT Handler
        else if (parts[0] === 'stat' && parts[2] === 'RESULT') {
            handleTasmotaResult(parts, message);
        }
        // Tasmota POWER Handler
        else if (parts[0] === 'stat' && parts[2] && parts[2].startsWith('POWER')) {
            handleTasmotaPower(parts, message);
        }
        // Tasmota SENSOR Handler
        else if (parts[0] === 'tele' && parts[2] === 'SENSOR') {
            handleTasmotaSensor(parts, message);
        }

    } catch (error) {
        console.error('MQTT Message Fehler:', error);
    }
}

/**
 * Verarbeitet Zone Command Messages (start/stop)
 */
async function handleZoneCommand(parts, baseDepth, message) {
    const zoneId = parseInt(parts[baseDepth + 2]);
    const command = message.toString().toLowerCase();

    console.log(`📡 MQTT Command: Zone ${zoneId} → ${command}`);

    if (command === 'start' && zoneRunnerFunctions.runZoneForMinutes) {
        try {
            await zoneRunnerFunctions.runZoneForMinutes(
                zoneId,
                10,
                { trigger_type: 'mqtt', trigger_source: 'mqtt_command' },
                { trigger_type: 'mqtt', trigger_source: 'mqtt_command' }
            );
        } catch (err) {
            console.error(`❌ MQTT Start fehlgeschlagen (Zone ${zoneId}):`, err);
        }
    } else if (command === 'stop' && zoneRunnerFunctions.stopZoneAndClearTimer) {
        try {
            await zoneRunnerFunctions.stopZoneAndClearTimer(zoneId, {
                trigger_type: 'mqtt',
                trigger_source: 'mqtt_command'
            });
        } catch (err) {
            console.error(`❌ MQTT Stop fehlgeschlagen (Zone ${zoneId}):`, err);
        }
    }
}

/**
 * Verarbeitet Zone Moisture Messages
 */
async function handleZoneMoisture(parts, baseDepth, message) {
    const zoneId = parseInt(parts[baseDepth + 2]);
    const value = parseFloat(message.toString());

    if (isNaN(value)) return;

    console.log(`📊 MQTT: Zone ${zoneId} Moisture = ${value}%`);

    try {
        const result = await updateZoneMoistureById(zoneId, value);

        if (result.changes > 0) {
            const zone = await getZoneById(zoneId);
            if (zone) {
                broadcastToClients({
                    type: 'moisture_update',
                    data: {
                        zone_id: zone.id,
                        zone_name: zone.name,
                        moisture: value,
                        timestamp: new Date().toISOString()
                    }
                });
            }
        }
    } catch (err) {
        console.error('DB Update Fehler:', err);
    }
}

/**
 * Verarbeitet Tasmota RESULT Messages (JSON mit POWER States)
 */
async function handleTasmotaResult(parts, message) {
    const deviceName = parts[1];
    try {
        const result = JSON.parse(message.toString());

        Object.keys(result).forEach(key => {
            const match = key.match(/^POWER(\d*)$/);
            if (match) {
                const relayNumber = match[1] === "" ? 1 : parseInt(match[1]);
                const status = result[key];
                handleTasmotaStatus(deviceName, relayNumber, status);
            }
        });
    } catch (e) {
        console.error('Fehler beim Parsen von RESULT:', e);
    }
}

/**
 * Verarbeitet Tasmota POWER Messages
 */
async function handleTasmotaPower(parts, message) {
    const deviceName = parts[1];
    const status = message.toString();
    const match = parts[2].match(/^POWER(\d*)$/);
    const relayNumber = match[1] === "" ? 1 : parseInt(match[1]);

    handleTasmotaStatus(deviceName, relayNumber, status);
}

/**
 * Verarbeitet Tasmota Status Updates mit Deduplizierung
 */
async function handleTasmotaStatus(deviceName, relayNumber, status) {
    const dedupKey = `${deviceName}:${relayNumber}`;
    const lastUpdate = tasmotaStatusDedup.get(dedupKey);
    const now = Date.now();

    if (lastUpdate &&
        lastUpdate.status === status &&
        (now - lastUpdate.timestamp) < TASMOTA_DEDUP_TIMEOUT) {
        return;
    }

    tasmotaStatusDedup.set(dedupKey, { status, timestamp: now });

    try {
        const zone = await getZoneByTasmotaTopicAndRelay(deviceName, relayNumber);
        if (!zone) return;

        const isActive = (status === 'ON' || status === '1');

        console.log(`📡 Tasmota Status Update: ${zone.name} (${deviceName}/POWER${relayNumber}) = ${status}`);

        // Aktualisiere den Status UND last_watered, wenn die Zone gestoppt wird
        await updateZoneActiveStatusWithLastWatered(zone.id, isActive);

        broadcastToClients({
            type: 'zone_update',
            data: {
                zone_id: zone.id,
                zone_name: zone.name,
                is_active: isActive,
                source: 'tasmota_feedback',
                timestamp: new Date().toISOString()
            }
        });
    } catch (err) {
        console.error(`❌ Fehler bei Tasmota Status Update: ${err.message}`);
    }
}

/**
 * Verarbeitet Tasmota SENSOR Messages (Feuchtigkeit)
 */
async function handleTasmotaSensor(parts, message) {
    const deviceName = parts[1];
    try {
        const data = JSON.parse(message.toString());

        if (data.Moisture !== undefined) {
            try {
                const result = await updateZoneMoistureByTasmotaTopic(deviceName, data.Moisture);

                if (result.changes > 0) {
                    console.log(`📊 Tasmota Sensor: ${deviceName} Moisture = ${data.Moisture}%`);

                    const zone = await getZoneByTasmotaTopic(deviceName);
                    if (zone) {
                        broadcastToClients({
                            type: 'moisture_update',
                            data: {
                                zone_id: zone.id,
                                zone_name: zone.name,
                                moisture: data.Moisture,
                                timestamp: new Date().toISOString()
                            }
                        });
                    }
                }
            } catch (err) {
                console.error(`❌ Fehler bei Tasmota Sensor Update: ${err.message}`);
            }
        }
    } catch (e) {
        console.error('Fehler beim Parsen von Tasmota Sensor-Daten:', e);
    }
}

module.exports = {
    handleMqttMessage,
    setMqttConfig,
    setZoneRunnerFunctions,
};
