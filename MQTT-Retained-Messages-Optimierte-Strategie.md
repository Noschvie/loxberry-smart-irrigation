# 🔄 MQTT Retained Messages - Optimierte Strategie

## Aktuelle Situation (✅ = retained, ❌ = nicht retained)

| Topic | Retained? | Warum? | Empfehlung |
|-------|-----------|--------|------------|
| `irrigation/zone/1/status` | ✅ | Neuer Client sieht sofort Zustand | ✅ RICHTIG |
| `irrigation/zone/1/detail` | ✅ | Vollständige Info bei Reconnect | ✅ RICHTIG |
| `irrigation/daily-check/result` | ✅ | Letzte Prüfung sichtbar | ✅ RICHTIG |
| `irrigation/daily-check/timestamp` | ❌ | Nur Text, kein retain | ⚠️ SOLLTE retained |
| `irrigation/daily-check/reason` | ❌ | Nur Text, kein retain | ⚠️ SOLLTE retained |
| `cmnd/tasmota/POWER` | ❌ | Commands nie retained! | ✅ RICHTIG |
| `stat/tasmota/POWER` | ❌ | Tasmota macht das selbst | ✅ RICHTIG |

---

## 📋 Best Practices für Bewässerungssystem

### ✅ **IMMER retained verwenden für:**

1. **Status-Topics** (aktueller Zustand)
   ```
   irrigation/zone/status/1 → "ON" / "OFF"
   irrigation/mqtt_status → "connected" / "disconnected"
   irrigation/winter_mode → "active" / "inactive"
   ```

2. **Konfigurations-Topics** (selten ändernd)
   ```
   irrigation/system/version → "1.5.0"
   irrigation/config/rain_threshold → "70"
   ```

3. **Letzte bekannte Werte** (Last Known Good)
   ```
   irrigation/zone/moisture/1 → "45"
   irrigation/zone/last_watered/1 → "2024-01-15T06:00:00Z"
   irrigation/weather/temperature → "23"
   ```

4. **Zusammenfassungen** (Reports)
   ```
   irrigation/daily-check/result → {...}
   irrigation/daily-check/summary → "3 zones watered, 2 skipped"
   ```

### ❌ **NIE retained verwenden für:**

1. **Commands** (Einmal-Aktionen)
   ```
   irrigation/zones/command/1 → "start" / "stop"
   cmnd/tasmota/POWER → "ON" / "OFF"
   ```

2. **Events** (zeitbasiert)
   ```
   irrigation/events/zone_started → {...}
   irrigation/alerts/low_pressure → {...}
   ```

3. **Logs** (Historische Daten)
   ```
   irrigation/logs/activity → [...]
   irrigation/history/watering → [...]
   ```

4. **Heartbeats** (Periodische Updates)
   ```
   irrigation/heartbeat → timestamp
   irrigation/zones/1/ping → "alive"
   ```

---

## 🔧 Code-Patches für optimierte Retained-Strategie

### PATCH 1: publishDailyCheckResult() optimieren

```javascript
function publishDailyCheckResult(result) {
    console.log(`📋 Prüfergebnis: ${result.reason}`);
    
    if (mqttClient && mqttClient.connected) {
        const baseTopic = mqttConfig.baseTopic || 'irrigation';
        
        // ✅ Vollständiges Result mit retain (Last Known Good)
        mqttClient.publish(
            `${baseTopic}/daily-check/result`, 
            JSON.stringify(result), 
            { retain: true, qos: 1 }
        );
        
        // ✅ Timestamp mit retain (wichtig für "wann war die letzte Prüfung")
        mqttClient.publish(
            `${baseTopic}/daily-check/timestamp`, 
            result.timestamp, 
            { retain: true, qos: 1 }
        );
        
        // ✅ Einzelne Werte mit retain (für schnellen Überblick)
        mqttClient.publish(
            `${baseTopic}/daily-check/zones-watered`, 
            result.zonesWatered.length.toString(), 
            { retain: true, qos: 1 }
        );
        
        mqttClient.publish(
            `${baseTopic}/daily-check/zones-skipped`, 
            result.zonesSkipped.length.toString(), 
            { retain: true, qos: 1 }
        );
        
        mqttClient.publish(
            `${baseTopic}/daily-check/reason`, 
            result.reason, 
            { retain: true, qos: 1 }
        );
        
        console.log('📤 Prüfergebnis via MQTT gesendet (retained)');
    }
}
```

### PATCH 2: System-Status mit Retained

```javascript
// NEU: System-Status beim Start publizieren
function publishSystemStatus() {
    if (!mqttClient || !mqttClient.connected) return;
    
    const baseTopic = mqttConfig.baseTopic || 'irrigation';
    
    // System-Info mit retain
    mqttClient.publish(
        `${baseTopic}/system/status`, 
        'online', 
        { retain: true, qos: 1 }
    );
    
    mqttClient.publish(
        `${baseTopic}/system/version`, 
        '1.5.0', 
        { retain: true, qos: 1 }
    );
    
    mqttClient.publish(
        `${baseTopic}/system/uptime`, 
        Date.now().toString(), 
        { retain: true, qos: 1 }
    );
    
    // Winter Mode Status
    db.get('SELECT enabled FROM winter_mode WHERE id = 1', (err, row) => {
        if (!err && row) {
            mqttClient.publish(
                `${baseTopic}/winter-mode/status`, 
                row.enabled ? 'active' : 'inactive', 
                { retain: true, qos: 1 }
            );
        }
    });
    
    console.log('📡 System-Status publiziert (retained)');
}

// Im app.listen() Block aufrufen:
setTimeout(() => {
    // ... bestehender Code ...
    
    if (mqttConfig.enabled && mqttClient && mqttClient.connected) {
        publishSystemStatus();
    }
}, 2000);
```

### PATCH 3: Last Will & Testament (LWT) hinzufügen

```javascript
// In initMqtt() Funktion - MQTT Options erweitern:
function initMqtt() {
    if (!mqttConfig.enabled) {
        console.log('⚠️ MQTT deaktiviert');
        return;
    }

    const baseTopic = mqttConfig.baseTopic || 'irrigation';
    
    const options = {
        clientId: `irrigation_${Math.random().toString(16).substr(2, 8)}`,
        clean: true,
        reconnectPeriod: 5000,
        
        // ✅ NEU: Last Will & Testament (LWT)
        will: {
            topic: `${baseTopic}/system/status`,
            payload: 'offline',
            qos: 1,
            retain: true  // ✅ Wichtig: Offline-Status bleibt erhalten!
        }
    };

    if (mqttConfig.username) {
        options.username = mqttConfig.username;
        options.password = mqttConfig.password;
    }

    mqttClient = mqtt.connect(mqttConfig.broker, options);
    
    // ... rest bleibt gleich ...
}
```

### PATCH 4: Zone-Moisture Updates mit Retained

```javascript
// In handleMqttMessage() - Sensor-Topics Bereich erweitern:
if (parts[0] === baseTopic && parts[1] === 'sensors' && parts[3] === 'moisture') {
    const sensorId = parts[2];
    const value = parseFloat(message.toString());

    if (isNaN(value)) return;

    console.log(`📊 MQTT: Sensor ${sensorId} = ${value}%`);

    db.run(
        `UPDATE zones SET moisture = ? WHERE loxone_input = ?`,
        [value, sensorId],
        function(err) {
            if (err) {
                console.error('DB Update Fehler:', err);
                return;
            }

            if (this.changes > 0) {
                db.get(
                    'SELECT * FROM zones WHERE loxone_input = ?',
                    [sensorId],
                    (err, zone) => {
                        if (zone) {
                            // ✅ NEU: Auch als retained message publizieren
                            const moistureTopic = `${baseTopic}/zone/${zone.id}/moisture`;
                            mqttClient.publish(
                                moistureTopic, 
                                value.toString(), 
                                { retain: true, qos: 1 }
                            );
                            
                            broadcastToClients({
                                type: 'moisture_update',
                                data: {
                                    zone_id: zone.id,
                                    sensor: sensorId,
                                    moisture: value,
                                    timestamp: new Date().toISOString()
                                }
                            });
                        }
                    }
                );
            }
        }
    );
    return;
}
```

---

## 🎯 Vorteile der optimierten Strategie

### 1. **Schneller Überblick beim Reconnect**
```bash
# Neuer Client subscribed zu irrigation/#
# Erhält sofort:
irrigation/system/status → "online"
irrigation/zone/1/status → "off"
irrigation/zone/1/moisture → "45"
irrigation/daily-check/result → {...letztes Ergebnis...}
irrigation/winter-mode/status → "inactive"
```

### 2. **Robuste Home Assistant Integration**
```yaml
# Home Assistant subscribed automatisch zu retained topics
mqtt:
  sensor:
    - name: "Garten Zone 1 Status"
      state_topic: "irrigation/zone/1/status"
      # ✅ Bekommt sofort den Status beim Start!
```

### 3. **Besseres Monitoring**
```bash
# Grafana/Telegraf sieht sofort:
- Welche Zonen laufen
- Letzte Bewässerung
- Feuchtigkeitswerte
- System-Status
```

### 4. **Debugging vereinfacht**
```bash
# mosquitto_sub zeigt alle retained messages:
mosquitto_sub -h localhost -t 'irrigation/#' -v

# Sofort sichtbar:
irrigation/zone/1/status off
irrigation/zone/2/status off
irrigation/system/status online
irrigation/daily-check/result {...}
```

---

## 🧹 Retained Messages aufräumen

### Auto-Cleanup bei Shutdown

```javascript
// In process.on('SIGINT') erweitern:
process.on('SIGINT', () => {
    console.log('\n⏹️ Server wird beendet...');

    // Timer & Crons stoppen
    activeTimers.forEach(timer => clearTimeout(timer));
    activeTimers.clear();
    activeCrons.forEach(job => job.stop());
    activeCrons.clear();

    // ✅ NEU: System-Status auf offline setzen
    if (mqttClient && mqttClient.connected) {
        const baseTopic = mqttConfig.baseTopic || 'irrigation';
        
        // Offline-Status (retained!)
        mqttClient.publish(
            `${baseTopic}/system/status`, 
            'offline', 
            { retain: true, qos: 1 }
        );
        
        // Alle Zonen als inaktiv markieren
        db.all('SELECT id FROM zones WHERE is_active = 1', [], (err, zones) => {
            zones.forEach(zone => {
                mqttClient.publish(
                    `${baseTopic}/zone/${zone.id}/status`,
                        STATE.OFF, 
                    { retain: true, qos: 1 }
                );
            });
            
            // Nach kurzer Verzögerung MQTT schließen
            setTimeout(() => {
                mqttClient.end();
                db.close(() => {
                    console.log('✅ Sauberer Shutdown abgeschlossen');
                    process.exit(0);
                });
            }, 500);
        });
    } else {
        db.close(() => {
            process.exit(0);
        });
    }
});
```

### Manuelle Bereinigung

```javascript
// NEU: API Endpoint zum Löschen aller retained messages
app.post('/api/mqtt/clear-retained', (req, res) => {
    if (!mqttClient || !mqttClient.connected) {
        return res.status(503).json({ error: 'MQTT nicht verbunden' });
    }
    
    const baseTopic = mqttConfig.baseTopic || 'irrigation';
    const topicsToClear = [
        `${baseTopic}/system/status`,
        `${baseTopic}/daily-check/result`,
        `${baseTopic}/winter-mode/status`
    ];
    
    // Alle Zonen-Topics
    db.all('SELECT id FROM zones', [], (err, zones) => {
        zones.forEach(zone => {
            topicsToClear.push(`${baseTopic}/zone/${zone.id}/status`);
            topicsToClear.push(`${baseTopic}/zone/${zone.id}/detail`);
            topicsToClear.push(`${baseTopic}/zone/${zone.id}/moisture`);
        });
        
        // Löschen durch leere Payload mit retain=true
        let cleared = 0;
        topicsToClear.forEach(topic => {
            mqttClient.publish(topic, '', { retain: true, qos: 1 }, (err) => {
                if (!err) cleared++;
            });
        });
        
        setTimeout(() => {
            res.json({ 
                success: true, 
                message: `${cleared} retained messages gelöscht` 
            });
        }, 1000);
    });
});
```

---

## 📊 Zusammenfassung

| Kategorie | Retained? | QoS | Beispiel |
|-----------|-----------|-----|----------|
| Status | ✅ Ja | 1 | `zone/1/status` |
| Messwerte | ✅ Ja | 1 | `zone/1/moisture` |
| Config | ✅ Ja | 1 | `config/rain_threshold` |
| Commands | ❌ Nein | 1 | `zones/1/command` |
| Events | ❌ Nein | 0-1 | `events/zone_started` |
| Logs | ❌ Nein | 0 | `logs/activity` |

**Faustregel:** Wenn ein neuer Client die Info sofort braucht → **retained=true**!
