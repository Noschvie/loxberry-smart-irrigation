// zone-control.js
// Zone Control (Loxone, Tasmota, MQTT)

const { STATE } = require('../config/constants');
const { getConfig } = require('../config/loader');
const { getBaseTopic } = require('./mqtt');
const { getMqttClient, isMqttConnected } = require('./mqtt-client');
const {
    getZoneById,
    getActiveZone,
    updateZoneActiveStatus,
    updateZoneActiveStatusWithLastWatered,
    writeHistoryStart,
    writeHistoryStop
} = require('../database/queries');

let broadcastToClientsFn = null;

function setZoneControlDependencies({ broadcastToClients } = {}) {
    if (broadcastToClients !== undefined && typeof broadcastToClients !== 'function') {
        throw new TypeError('setZoneControlDependencies: broadcastToClients muss eine Funktion sein');
    }
    if (broadcastToClients) broadcastToClientsFn = broadcastToClients;
}

function safeBroadcast(payload) {
    try {
        if (broadcastToClientsFn) broadcastToClientsFn(payload);
    } catch (e) {
        console.error('⚠️ broadcastToClients fehlgeschlagen:', e);
    }
}

// Loxone Steuerung
async function controlViaLoxone(zone, state) {
    const config = getConfig();

    if (!config.loxone || !config.loxone.host || !config.loxone.username) {
        console.log('⚠️ Loxone nicht konfiguriert');
        return false;
    }

    try {
        const loxoneUrl = `http://${config.loxone.host}/dev/sps/io/${zone.loxone_output}/${state ? 1 : 0}`;
        const auth = Buffer.from(`${config.loxone.username}:${config.loxone.password}`).toString('base64');

        const response = await fetch(loxoneUrl, {
             headers: {
                 'Authorization': `Basic ${auth}`
            },
            timeout: 5000
        });

        if (!response.ok) {
            console.error(`❌ Loxone-Fehler: HTTP ${response.status}`);
            return false;
        }

        console.log(`✅ Loxone: ${zone.name} → ${state ? 'AN' : 'AUS'}`);
        return true;

    } catch (error) {
        console.error('❌ Loxone-Fehler:', error.message);
        return false;
    }
}

// Tasmota Steuerung
async function controlViaTasmota(zone, state) {
    const mqttClient = getMqttClient();

    if (!mqttClient) {
        console.error('❌ MQTT Fehler: mqttClient Instanz ist NULL');
        return false;
    }
    if (!mqttClient.connected) {
        console.error('❌ MQTT Fehler: mqttClient ist vorhanden, aber .connected ist FALSE');
        return false;
    }

    if (!zone.tasmota_topic) {
        console.error(`❌ Keine Tasmota-Topic für Zone ${zone.name} konfiguriert`);
        return false;
    }

    console.log(`⏳ Warte auf Tasmota-Feedback für ${zone.name}...`);

    try {
        const payload = state ? 'ON' : 'OFF';
        const relayNumber = zone.tasmota_relay || 1;
        const cmndTopic = `cmnd/${zone.tasmota_topic}/POWER${relayNumber}`;
        const statTopicPower = `stat/${zone.tasmota_topic}/POWER${relayNumber}`;
        const statTopicResult = `stat/${zone.tasmota_topic}/RESULT`;

        return await new Promise((resolve) => {
            let feedbackReceived = false;

            // Feedback-Handler für stat/POWER und stat/RESULT
            const feedbackHandler = (topic, message) => {
                // Direkte POWER-Nachricht
                if (topic === statTopicPower) {
                    feedbackReceived = true;
                    clearTimeout(timeout);
                    mqttClient.removeListener('message', feedbackHandler);

                    const actualState = message.toString();
                    console.log(`✅ Tasmota Feedback (POWER): ${zone.name} → ${actualState}`);
                    resolve(true);
                    return;
                }

                // RESULT-Nachricht (enthält JSON mit allen POWER-States)
                if (topic === statTopicResult) {
                    try {
                        const result = JSON.parse(message.toString());
                        const powerKey = `POWER${relayNumber}`;

                        if (result[powerKey] !== undefined) {
                            feedbackReceived = true;
                            clearTimeout(timeout);
                            mqttClient.removeListener('message', feedbackHandler);

                            console.log(`✅ Tasmota Feedback (RESULT): ${zone.name} → ${result[powerKey]}`);
                            resolve(true);
                        }
                    } catch (e) {
                        // Kein JSON oder falsches Format - ignorieren
                    }
                }
            };

            // Handler registrieren (BEVOR der Befehl gesendet wird!)
            mqttClient.on('message', feedbackHandler);

            // Timeout: Falls Tasmota nicht antwortet (3 Sekunden)
            const timeout = setTimeout(() => {
                if (!feedbackReceived) {
                    console.warn(`⚠️ Tasmota Feedback-Timeout für ${zone.name} - fahre fort (DB-Update erfolgt beim nächsten Status-Update)`);
                    mqttClient.removeListener('message', feedbackHandler);
                    resolve(true); // Trotzdem als erfolgreich werten
                }
            }, 3000);

            // Befehl senden
            mqttClient.publish(cmndTopic, payload, { qos: 1 }, (err) => {
                if (err) {
                    clearTimeout(timeout);
                    mqttClient.removeListener('message', feedbackHandler);
                    console.error(`❌ Tasmota MQTT Fehler für ${zone.name}:`, err.message);
                    resolve(false);
                } else {
                    console.log(`📤 Tasmota Command: ${zone.name} → ${cmndTopic} = ${payload}`);
                }
            });
        });
    } catch (error) {
        console.error('❌ Tasmota-Steuerung Fehler:', error.message);
        return false;
    }
}

// Generische MQTT Steuerung
async function controlViaGenericMqtt(zone, state) {
    const mqttClient = getMqttClient();

    if (!mqttClient || !mqttClient.connected) {
        console.error('❌ MQTT nicht verbunden');
        return false;
    }

    if (!zone.mqtt_control_topic) {
        console.error(`❌ Kein MQTT Topic für Zone ${zone.name} konfiguriert`);
        return false;
    }

    try {
        const topic = zone.mqtt_control_topic;

        let payload;
        switch (zone.mqtt_payload_format || 'text') {
            case 'json':
                payload = JSON.stringify({
                    state: state ? STATE.ON : STATE.OFF,
                    zone: zone.name,
                    timestamp: new Date().toISOString()
                });
                break;

            case 'binary':
                payload = state ? '1' : '0';
                break;

            case 'text':
            default:
                payload = state ? STATE.ON : STATE.OFF;
                break;
        }

        return await new Promise((resolve) => {
            mqttClient.publish(
                topic,
                payload,
                { qos: 1, retain: zone.mqtt_retain || false },
                (err) => {
                    if (err) {
                        console.error(`❌ MQTT Publish Fehler für ${zone.name}:`, err.message);
                        resolve(false);
                    } else {
                        console.log(`✅ MQTT: ${zone.name} → ${topic} = ${payload}`);
                        resolve(true);
                    }
                }
            );
        });
    } catch (error) {
        console.error('❌ MQTT-Steuerung Fehler:', error.message);
        return false;
    }
}

// Zonen-Control (Hauptfunktion)
async function controlZone(zoneId, state, context = {}) {
    const config = getConfig();

    // Zone abrufen
    const zone = await getZoneById(zoneId);
    if (!zone) {
        throw new Error('Zone nicht gefunden');
    }

    if (state) {
        // Prüfen ob eine andere Zone noch aktiv ist
        const activeZoneRow = await getActiveZone(zoneId);

        if (activeZoneRow) {
            console.warn(`⚠️ Interlock: Zone "${activeZoneRow.name}" (ID ${activeZoneRow.id}) ist noch aktiv. Schalte sie zuerst aus.`);

            // Hardware der alten Zone explizit ausschalten
            const oldMethod = activeZoneRow.control_method || config.defaultControlMethod || 'loxone';
            try {
                if (oldMethod === 'loxone') await controlViaLoxone(activeZoneRow, false);
                else if (oldMethod === 'tasmota') await controlViaTasmota(activeZoneRow, false);
                else if (oldMethod === 'mqtt') await controlViaGenericMqtt(activeZoneRow, false);
            } catch (e) {
                console.error(`❌ Fehler beim automatischen Stoppen von Zone ${activeZoneRow.id}:`, e.message);
            }

            // DB-Status für alle anderen Zonen bereinigen
            await updateZoneActiveStatus(activeZoneRow.id, false);
        }
    }

    // Ventil der neuen Zone schalten
    const controlMethod = zone.control_method || config.defaultControlMethod || 'loxone';
    let controlSuccess;

    switch (controlMethod) {
        case 'loxone':
            controlSuccess = await controlViaLoxone(zone, state);
            break;

        case 'tasmota':
            controlSuccess = await controlViaTasmota(zone, state);
            break;

        case 'mqtt':
            controlSuccess = await controlViaGenericMqtt(zone, state);
            break;

        default:
            console.warn(`⚠️ Unbekannte Steuerungsmethode: ${controlMethod}, verwende Loxone`);
            controlSuccess = await controlViaLoxone(zone, state);
    }

    if (!controlSuccess) {
        console.warn(`⚠️ Ventil-Steuerung fehlgeschlagen für ${zone.name}`);
    }

    // MQTT Status publizieren (wenn verbunden)
    if (isMqttConnected()) {
        const mqttClient = getMqttClient();
        const baseTopic = getBaseTopic();

        const statusTopic = `${baseTopic}/status/zone/${zoneId}`;
        mqttClient.publish(statusTopic, state ? STATE.ON : STATE.OFF, { retain: true });

        if (state) {
            const detailTopic = `${baseTopic}/detail/zone/${zoneId}`;
            const detail = {
                zone_id: zoneId,
                zone_name: zone.name,
                status: STATE.ON,
                control_method: controlMethod,
                trigger_type: context.trigger_type || 'manual',
                trigger_source: context.trigger_source || 'unknown',
                duration: context.duration || 10,
                timestamp: new Date().toISOString()
            };
            mqttClient.publish(detailTopic, JSON.stringify(detail), { retain: true });
            console.log(`📡 MQTT: ${statusTopic} = on (${context.trigger_type || 'manual'})`);
        } else {
            console.log(`📡 MQTT: ${statusTopic} = off`);
        }
    }

    // Tasmota: DB-Update erfolgt über handleTasmotaStatus()
    // Für Loxone/MQTT: sofortiges DB-Update (kein Feedback vorhanden)
    if (controlMethod !== 'tasmota') {
        // DB-Update durchführen
        await updateZoneActiveStatusWithLastWatered(zoneId, state);

        // History schreiben
        if (state) {
            await writeHistoryStart(
                zoneId,
                zone.name,
                context.trigger_type || 'manual',
                context.trigger_source || 'unknown',
                context.duration || 10,
                controlMethod
            );
        } else {
            await writeHistoryStop(
                zoneId,
                zone.name,
                context.trigger_type || 'manual',
                context.trigger_source || 'unknown',
                controlMethod
            );
        }

        console.log(`${state ? '▶️' : '⏸️'} Zone ${zone.name} ${state ? 'gestartet' : 'gestoppt'} via ${controlMethod}`);

        safeBroadcast({
            type: 'zone_update',
            data: { zone_id: zoneId, is_active: state, control_method: controlMethod, context }
        });

        return { success: true, zone: zone.name, state, control_method: controlMethod };
    } else {
        // Tasmota: DB-Update erfolgt asynchron über handleTasmotaStatus()
        // History trotzdem schreiben
        if (controlSuccess) {
            if (state) {
                await writeHistoryStart(
                    zoneId,
                    zone.name,
                    context.trigger_type || 'manual',
                    context.trigger_source || 'unknown',
                    context.duration || 10,
                    controlMethod
                );
            } else {
                await writeHistoryStop(
                    zoneId,
                    zone.name,
                    context.trigger_type || 'manual',
                    context.trigger_source || 'unknown',
                    controlMethod
                );
            }
        }

        safeBroadcast({
            type: 'zone_update',
            data: { zone_id: zoneId, is_active: state, control_method: controlMethod, context }
        });

        return { success: controlSuccess, zone: zone.name, state, control_method: controlMethod };
    }
}

module.exports = {
    controlZone,
    setZoneControlDependencies,
};
