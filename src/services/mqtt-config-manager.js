const { SYSTEM_STATUS, STATE } = require('../config/constants');
const { getZoneIds, isWinterModeEnabled, getActiveZoneIds } = require('../database/queries');

// Import the MQTT runtime module to get/sync config
const mqttRuntime = require('./mqtt');

let mqttClient = null;

/**
 * Gets the current MQTT config from mqtt.js runtime
 */
function getMqttConfigFromRuntime() {
    return mqttRuntime.getMqttConfig();
}

/**
 * Setzt den MQTT-Client
 */
function setMqttClient(client) {
    mqttClient = client;
}

/**
 * Gibt die aktuelle MQTT-Config zurück (vom mqtt.js Runtime)
 */
function getMqttConfig() {
    return getMqttConfigFromRuntime();
}

/**
 * Gibt die aktuelle baseTopic mit Default zurück
 */
function getBaseTopic() {
    return mqttRuntime.getBaseTopic();
}

/**
 * Aktualisiert die MQTT-Config (delegiert zu mqtt.js)
 * Persistiert die Config über saveConfigFn
 */
function updateMqttConfig(patch = {}, saveConfigFn) {
    // Delegate to mqtt.js runtime
    mqttRuntime.updateMqttConfig(patch);

    if (saveConfigFn) {
        saveConfigFn();
    }
}

/**
 * Gibt an, ob MQTT zur Laufzeit verbunden ist
 */
function isMqttConnectedRuntime() {
    return !!(mqttClient && mqttClient.connected);
}

/**
 * Publiziert eine Nachricht zu einem MQTT-Topic
 */
function publishMqtt(topic, payload, opts = {}) {
    return new Promise((resolve, reject) => {
        if (!mqttClient || !mqttClient.connected) {
            reject(new Error('MQTT nicht verbunden'));
            return;
        }
        mqttClient.publish(topic, payload, { qos: 1, retain: false, ...opts }, (err) => {
            if (err) reject(err);
            else resolve();
        });
    });
}

/**
 * Publiziert den System-Status zu MQTT (retained)
 */
async function publishSystemStatus() {
    if (!mqttClient || !mqttClient.connected) {
        console.warn('⚠️ publishSystemStatus: MQTT nicht verbunden');
        return;
    }

    console.log('✅ publishSystemStatus');

    const baseTopic = getBaseTopic();
    const PUBLISH_OPTS_RETAINED_QOS1 = { retain: true, qos: 1 };

    const publishRetained = (topic, payload) =>
        publishMqtt(topic, payload, PUBLISH_OPTS_RETAINED_QOS1);

    const statusTopic = `${baseTopic}/status/system`;
    const versionTopic = `${baseTopic}/detail/system/version`;
    const uptimeTopic = `${baseTopic}/detail/system/uptime`;
    const winterModeTopic = `${baseTopic}/status/winter-mode`;

    try {
        await publishRetained(statusTopic, SYSTEM_STATUS.ONLINE);
        console.log(`📡 System Status: ${statusTopic} = ${SYSTEM_STATUS.ONLINE}`);

        await publishRetained(versionTopic, '2.0.0');
        await publishRetained(uptimeTopic, Date.now().toString());

        try {
            const winterModeEnabled = await isWinterModeEnabled();
            await publishRetained(winterModeTopic, winterModeEnabled ? 'active' : 'inactive');
        } catch (error) {
            console.error('❌ Winter-Mode Status konnte nicht gelesen werden:', error?.message ?? error);
        }

        console.log('📡 System-Status publiziert (retained)');
    } catch (error) {
        console.error('❌ publishSystemStatus vollständig fehlgeschlagen:', error?.message ?? error);
    }
}

/**
 * Publiziert System-Status als OFFLINE beim Shutdown
 */
async function publishSystemOffline() {
    if (!mqttClient || !mqttClient.connected) {
        return;
    }

    const baseTopic = getBaseTopic();

    try {
        // Offline-Status (retained!)
        await publishMqtt(
            `${baseTopic}/status/system`,
            SYSTEM_STATUS.OFFLINE,
            { retain: true, qos: 1 }
        );

        // Alle Zonen als inaktiv markieren
        try {
            const activeZones = await getActiveZoneIds();
            for (const zoneId of activeZones) {
                await publishMqtt(
                    `${baseTopic}/zone/${zoneId}/status`,
                    STATE.OFF,
                    { retain: true, qos: 1 }
                );
            }
        } catch (err) {
            console.error('Fehler beim Abrufen aktiver Zonen:', err);
        }
    } catch (error) {
        console.error('❌ publishSystemOffline Fehler:', error?.message ?? error);
    }
}

/**
 * Löscht alle retained MQTT Messages des Systems
 */
async function clearRetainedMessages() {
    if (!mqttClient || !mqttClient.connected) {
        throw new Error('MQTT nicht verbunden');
    }

    const baseTopic = getBaseTopic();

    const topicsToClear = [
        `${baseTopic}/status/system`,
        `${baseTopic}/status/winter-mode`,
        `${baseTopic}/status/daily-check`,
        `${baseTopic}/detail/system/version`,
        `${baseTopic}/detail/system/uptime`
    ];

    try {
        const zoneIds = await getZoneIds();

        for (const zoneId of zoneIds) {
            topicsToClear.push(`${baseTopic}/status/zone/${zoneId}`);
            topicsToClear.push(`${baseTopic}/detail/zone/${zoneId}`);
        }

        await Promise.all(topicsToClear.map(t => publishMqtt(t, '', { retain: true, qos: 1 })));

        console.log(`✅ ${topicsToClear.length} retained Messages gelöscht`);
        return topicsToClear.length;
    } catch (error) {
        console.error('❌ clearRetainedMessages Fehler:', error?.message ?? error);
        throw error;
    }
}

module.exports = {
    getMqttConfig,
    getBaseTopic,
    updateMqttConfig,
    setMqttClient,
    isMqttConnectedRuntime,
    publishMqtt,
    publishSystemStatus,
    publishSystemOffline,
    clearRetainedMessages,
    getMqttClientInstance: () => mqttClient,
};
