// src/services/mqtt-runtime.js
// MQTT Runtime State + Lifecycle

const {
    CONST_IRRIGATION,
    SYSTEM_STATUS
} = require('../config/constants');

const mqtt = require('mqtt');

let mqttClient = null;
// Health Check: Prüft alle 30 Sekunden, ob MQTT wirklich verbunden ist
let healthCheckInterval = null;

/*
Komplette Topic-Struktur

{location}/{app}/
├── status/                    ← Hauptstatus (retained)
│   ├── zone/1                 → "ON" / "OFF"
│   ├── zone/2                 → "ON" / "OFF"
│   ├── system                 → "Online" / "Offline"
│   ├── winter-mode            → "Active" / "Inactive"
│   └── daily-check            → JSON {...}
│
├── detail/                    ← Erweiterte Infos (retained)
│   ├── zone/1                 → JSON {zone_id, status, trigger...}
│   ├── zone/2                 → JSON {...}
│   ├── system/
│   │   ├── version            → "1.5.0"
│   │   └── uptime             → timestamp
│   └── daily-check/
│       ├── timestamp          → ISO timestamp
│       ├── zones-watered      → "3"
│       ├── zones-skipped      → "2"
│       └── reason             → "3 zones watered..."
│
├── moisture/                  ← Sensor-Daten (retained)
│   ├── zone/1                 → "45"
│   ├── zone/2                 → "67"
│   └── zone/3                 → "23"
│
└── command/                   ← Commands (NICHT retained)
    ├── zone/1                 → "start" / "stop"
    ├── zone/2                 → "start" / "stop"
    └── system                 → "restart" / "shutdown"
 */


// Default Runtime-Config (wird später mit config.json gemerged)
let mqttConfig = {
    enabled: false,
    connected: false,
    broker: '',
    username: '',
    password: '',
    baseTopic: CONST_IRRIGATION
};

// Hooks, die der Server “einsteckt”
let setMqttClientHook = null;
let onMessageHook = null;
let publishSystemStatusHook = null;
let broadcastMqttStatusHook = null;
let onTasmotaSubscribeHook = null;

function setHooks({ setMqttClient, onMessage, publishSystemStatus, broadcastMqttStatus, onTasmotaSubscribe } = {}) {
    if (setMqttClient && typeof setMqttClient !== 'function') {
        throw new TypeError('mqtt-runtime: setMqttClient muss eine Funktion sein');
    }
    if (onMessage && typeof onMessage !== 'function') {
        throw new TypeError('mqtt-runtime: onMessage muss eine Funktion sein');
    }
    if (publishSystemStatus && typeof publishSystemStatus !== 'function') {
        throw new TypeError('mqtt-runtime: publishSystemStatus muss eine Funktion sein');
    }
    if (broadcastMqttStatus && typeof broadcastMqttStatus !== 'function') {
        throw new TypeError('mqtt-runtime: broadcastMqttStatus muss eine Funktion sein');
    }
    if (onTasmotaSubscribe && typeof onTasmotaSubscribe !== 'function') {
        throw new TypeError('mqtt-runtime: onTasmotaSubscribe muss eine Funktion sein');
    }

    if (setMqttClient) setMqttClientHook = setMqttClient;
    if (onMessage) onMessageHook = onMessage;
    if (publishSystemStatus) publishSystemStatusHook = publishSystemStatus;
    if (broadcastMqttStatus) broadcastMqttStatusHook = broadcastMqttStatus;
    if (onTasmotaSubscribe) onTasmotaSubscribeHook = onTasmotaSubscribe;
}

function getMqttConfig() {
    return mqttConfig;
}

function isMqttConnected() {
    return !!(mqttClient && mqttClient.connected);
}

function getBaseTopic() {
    return mqttConfig.baseTopic ?? CONST_IRRIGATION;
}

function updateMqttConfig(patch = {}) {
    mqttConfig = {
        ...mqttConfig,
        ...(patch.enabled !== undefined ? { enabled: !!patch.enabled } : {}),
        ...(patch.baseTopic !== undefined ? { baseTopic: String(patch.baseTopic) } : {}),
        connected: mqttConfig.connected // runtime state behalten
    };
}

function mergeMqttConfigFromFile(fileCfg = {}) {
    // connected ist Runtime-State und soll nicht aus Datei kommen
    mqttConfig = {
        ...mqttConfig,
        ...fileCfg,
        connected: mqttConfig.connected
    };
}

function queryAllTasmotaDevices() {
    if (!mqttClient || !mqttClient.connected) {
        console.warn('⚠️ MQTT nicht verbunden - überspringe Tasmota-Status-Abfrage');
        return;
    }

    if (!onTasmotaSubscribeHook) {
        console.warn('⚠️ onTasmotaSubscribeHook nicht gesetzt - kann keine Devices abfragen');
        return;
    }

    console.log('🔍 Frage Status aller Tasmota Devices ab...');

    onTasmotaSubscribeHook((zones) => {
        if (!zones || zones.length === 0) {
            console.log('ℹ️ Keine Tasmota Devices in der DB konfiguriert');
            return;
        }

        const queriedDevices = new Set();

        zones.forEach(zone => {
            if (!zone.tasmota_topic) return;

            const deviceKey = `${zone.tasmota_topic}_${zone.tasmota_relay || 1}`;

            // Duplikate vermeiden (falls mehrere Zonen dasselbe Gerät/Relay nutzen)
            if (queriedDevices.has(deviceKey)) return;
            queriedDevices.add(deviceKey);

            const relayNumber = zone.tasmota_relay || 1;

            // Command-Topic zum Abfragen des Status (leere Payload = Status-Request)
            const cmndTopic = `cmnd/${zone.tasmota_topic}/POWER${relayNumber}`;

            mqttClient.publish(cmndTopic, '', { qos: 1 }, (err) => {
                if (err) {
                    console.error(`❌ Status-Abfrage fehlgeschlagen: ${cmndTopic}`, err.message);
                } else {
                    console.log(`📤 Status-Abfrage: ${cmndTopic}`);
                }
            });
        });

        console.log(`✅ ${queriedDevices.size} Tasmota Devices abgefragt`);
    });
}

function publish(topic, payload, opts = {}) {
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

function stopMqtt() {
    if (!mqttClient) return;

    try {
        mqttClient.end(true);
    } catch (_) {
        // ignore
    }

    mqttClient = null;
    mqttConfig.connected = false;

    try {
        if (setMqttClientHook) setMqttClientHook(null);
    } catch (_) {}

    try {
        if (broadcastMqttStatusHook) broadcastMqttStatusHook(false);
    } catch (_) {}
}

function startMqtt() {
    if (!mqttConfig.enabled) {
        console.log('⚠️ MQTT deaktiviert');
        return;
    }

    const baseTopic = getBaseTopic();
    const CLIENT_ID_HEX_LENGTH = 8;

    function createMqttClientId() {
        const randomHex = Math.random().toString(16).slice(2, 2 + CLIENT_ID_HEX_LENGTH);
        return `${CONST_IRRIGATION}_${randomHex}`;
    }

    const options = {
        clientId: createMqttClientId(),
        clean: false, // ← Session beibehalten für automatische Re-Subscriptions
        reconnectPeriod: 5000, // Retry alle 5 Sekunden
        connectTimeout: 30000, // 30 Sekunden Timeout
        keepalive: 60, // Keepalive alle 60 Sekunden
        will: {
            topic: `${baseTopic}/status/system`,
            payload: SYSTEM_STATUS.OFFLINE,
            qos: 1,
            retain: true
        }
    };

    if (mqttConfig.username) {
        options.username = mqttConfig.username;
        options.password = mqttConfig.password;
    }

    console.log(`📡 Verbinde mit MQTT: ${mqttConfig.broker}`);
    mqttClient = mqtt.connect(mqttConfig.broker, options);

    try {
        if (setMqttClientHook) setMqttClientHook(mqttClient);
    } catch (_) {}

    // Subscriptions durchführen
    function subscribeToTopics() {
        const baseTopic = getBaseTopic();

        mqttClient.subscribe(`${baseTopic}/moisture/zone/+`, { qos: 1 }, (err) => {
            if (!err) console.log(`📡 Subscribed: ${baseTopic}/moisture/zone/+`);
            else console.error(`❌ Subscribe fehlgeschlagen: ${baseTopic}/moisture/zone/+`, err.message);
        });

        mqttClient.subscribe(`${baseTopic}/command/zone/+`, { qos: 1 }, (err) => {
            if (!err) console.log(`📡 Subscribed: ${baseTopic}/command/zone/+`);
            else console.error(`❌ Subscribe fehlgeschlagen: ${baseTopic}/command/zone/+`, err.message);
        });

        // Tasmota Sensor Daten (alle, da wir nicht wissen welche Sensoren existieren)
        mqttClient.subscribe('tele/+/SENSOR', { qos: 0 }, (err) => {
            if (!err) console.log('📡 Subscribed: tele/+/SENSOR');
            else console.error('❌ Subscribe fehlgeschlagen: tele/+/SENSOR', err.message);
        });

        // Dynamisch: Nur Tasmota Devices subscriben, die in der DB konfiguriert sind
        subscribeTasmotaDevicesFromDB();
    }

    function subscribeTasmotaDevicesFromDB() {
        // Diese Funktion braucht Zugriff auf die DB - wird über Hook bereitgestellt
        if (!onTasmotaSubscribeHook) {
            console.warn('⚠️ onTasmotaSubscribeHook nicht gesetzt - subscribiere alle Tasmota Devices');

            // Fallback: alle POWER Topics (wie vorher)
            mqttClient.subscribe('stat/+/RESULT', { qos: 0 });

            // POWER ohne Nummer
            mqttClient.subscribe('stat/+/POWER', { qos: 0 });

            // POWER1 bis POWER12 (Standard-Tasmota)
            for (let i = 1; i <= 12; i++) {
                mqttClient.subscribe(`stat/+/POWER${i}`, { qos: 0 });
            }
            console.log('📡 Subscribed: stat/+/POWER (Fallback)');
            return;
        }

        // Callback, der die Zone-Liste aus DB holt und subscribt
        onTasmotaSubscribeHook((zones) => {
            const subscribedDevices = new Set();

            zones.forEach(zone => {
                if (!zone.tasmota_topic) return;

                const device = zone.tasmota_topic;

                // Vermeidet Duplikate, wenn mehrere Zonen dasselbe Gerät nutzen
                if (subscribedDevices.has(device)) return;
                subscribedDevices.add(device);

                const relay = zone.tasmota_relay || 1;
                const powerTopic = `stat/${device}/POWER${relay}`;

                mqttClient.subscribe(powerTopic, { qos: 0 }, (err) => {
                    if (err) {
                        console.error(`❌ Subscribe fehlgeschlagen: ${powerTopic}`, err.message);
                    }
                });

                // Auch RESULT subscriben (enthält alle POWER States)
                mqttClient.subscribe(`stat/${device}/RESULT`, { qos: 0 });
            });

            console.log(`📡 Subscribed: ${subscribedDevices.size} Tasmota Devices aus DB`);
        });
    }

    mqttClient.on('connect', () => {
        console.log('✅ MQTT verbunden');
        mqttConfig.connected = true;

        // WICHTIG: Client-Hook ZUERST setzen, bevor irgendwas anderes passiert
        try {
            if (setMqttClientHook) setMqttClientHook(mqttClient);
        } catch (e) {
            console.error('❌ setMqttClientHook fehlgeschlagen:', e.message);
        }

        // Subscriptions bei jedem Connect durchführen
        subscribeToTopics();

        // Kleine Verzögerung, um sicherzustellen, dass der Client bereit ist
        setTimeout(() => {
            try {
                if (publishSystemStatusHook) {
                    publishSystemStatusHook();
                } else {
                    console.warn('⚠️ publishSystemStatusHook ist nicht gesetzt!');
                }
            } catch (e) {
                console.error('❌ publishSystemStatus fehlgeschlagen:', e.message);
            }

            try {
                if (broadcastMqttStatusHook) {
                    broadcastMqttStatusHook(true);
                }
            } catch (e) {
                console.error('❌ broadcastMqttStatus fehlgeschlagen:', e.message);
            }

            // Tasmota Devices Status abfragen
            try {
                queryAllTasmotaDevices();
            } catch (e) {
                console.error('❌ Tasmota-Status-Abfrage fehlgeschlagen:', e.message);
            }
        }, 100); // 100ms Verzögerung
    });

    // Reconnect Event
    mqttClient.on('reconnect', () => {
        console.log('🔄 MQTT Reconnect-Versuch...');
        mqttConfig.connected = false;
    });

    // Offline Event
    mqttClient.on('offline', () => {
        console.log('📴 MQTT Offline');
        mqttConfig.connected = false;

        try {
            if (broadcastMqttStatusHook) broadcastMqttStatusHook(false);
        } catch (_) {}
    });

    mqttClient.on('message', (topic, message) => {
        try {
            if (onMessageHook) onMessageHook(topic, message);
        } catch (e) {
            console.error('MQTT message handler Fehler:', e);
        }
    });

    mqttClient.on('error', (error) => {
        console.error('❌ MQTT Fehler:', error.message);
        mqttConfig.connected = false;
        // NICHT publishSystemStatusHook aufrufen - das würde fehlschlagen
        // Der Client versucht automatisch zu reconnecten
    });

    mqttClient.on('close', () => {
        console.log('🔌 MQTT Verbindung geschlossen');
        mqttConfig.connected = false;

        try {
            if (setMqttClientHook) setMqttClientHook(null);
        } catch (_) {}

        try {
            if (broadcastMqttStatusHook) broadcastMqttStatusHook(false);
        } catch (_) {}
    });

    // End Event (nur bei explizitem .end() Aufruf)
    mqttClient.on('end', () => {
        console.log('🛑 MQTT Client beendet');
        mqttConfig.connected = false;
    });
}

async function restartMqtt() {
    stopMqtt();
    if (mqttConfig.enabled) startMqtt();
}

function startHealthCheck() {
    if (healthCheckInterval) {
        clearInterval(healthCheckInterval);
    }

    healthCheckInterval = setInterval(() => {
        if (!mqttConfig.enabled) return;

        const shouldBeConnected = mqttClient && mqttClient.connected;
        const markedAsConnected = mqttConfig.connected;

        // Status-Sync
        if (shouldBeConnected !== markedAsConnected) {
            console.log(`🔄 MQTT Status-Korrektur: ${markedAsConnected} → ${shouldBeConnected}`);
            mqttConfig.connected = shouldBeConnected;

            try {
                if (broadcastMqttStatusHook) broadcastMqttStatusHook(shouldBeConnected);
            } catch (_) {}
        }

        // Reconnect forcieren, wenn Client existiert aber nicht connected ist
        if (mqttClient && !mqttClient.connected && mqttClient.reconnecting === false) {
            console.log('🔧 MQTT scheint hängen geblieben zu sein - forciere Reconnect');
            restartMqtt().catch(err => console.error('Restart fehlgeschlagen:', err));
        }
    }, 30000); // alle 30 Sekunden
}

function stopHealthCheck() {
    if (healthCheckInterval) {
        clearInterval(healthCheckInterval);
        healthCheckInterval = null;
    }
}

module.exports = {
    getBaseTopic,
    getMqttConfig,
    updateMqttConfig,
    mergeMqttConfigFromFile,
    isMqttConnected,
    publish,
    setHooks,
    startMqtt,
    stopMqtt,
    restartMqtt,
    startHealthCheck,
    stopHealthCheck,
    queryAllTasmotaDevices,
};
