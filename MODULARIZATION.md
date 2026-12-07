# Server Modularisierung - Übersicht

## Neue Struktur

Die ursprüngliche monolithische `server.js` (945 Zeilen) wurde in folgende spezialisierte Module aufgeteilt:

### Utilities
- **`src/utils/logger.js`** (63 Zeilen)
  - Zentrales Datei-Logging mit Zeitstempel-Formatierung
  - Exports: `initFileLogging()`, `LOG_FILE`, `LOG_DIR`

- **`src/utils/db-helper.js`** (23 Zeilen)
  - Datenbank-Initialisierung mit Retry-Logik
  - Exports: `waitForDatabase()`

### Services
- **`src/services/websocket-manager.js`** (43 Zeilen)
  - WebSocket-Server Setup & Client-Broadcasting
  - Exports: `initWebSocket()`, `broadcastToClients()`, `getClientCount()`

- **`src/services/mqtt-message-handler.js`** (204 Zeilen)
  - MQTT-Message-Routing und Handling
  - Tasmota Status/Sensor Integration
  - Deduplizierung von Tasmota-Updates
  - Exports: `handleMqttMessage()`, `setMqttConfig()`, `setZoneRunnerFunctions()`

- **`src/services/watering-logic.js`** (50 Zeilen)
  - Intelligente Bewässerungsentscheidungen
  - Feuchtigkeit + Wetter-Berücksichtigung
  - Exports: `shouldWaterBasedOnMoisture()`, `setConfig()`

- **`src/services/scheduler.js`** (185 Zeilen)
  - Zeitplan-Management (Cron-Jobs)
  - Tägliche Checks & Auto-Watering
  - Exports: `loadScheduleCrons()`, `registerAutoWateringCron()`, `scheduleDailyCheck()`, etc.

- **`src/services/mqtt-config-manager.js`** (130 Zeilen)
  - MQTT-Konfiguration Management
  - System-Status Publishing
  - Exports: `getMqttConfig()`, `publishMqtt()`, `publishSystemStatus()`

- **`src/services/process-lifecycle.js`** (68 Zeilen)
  - Graceful Shutdown Management
  - Signal Handler Registration
  - Exports: `shutdown()`, `registerSignalHandlers()`

## Refaktorierte `server.js` (193 Zeilen)

Die neue `server.js` ist nur noch ein **Bootstrap-Skript**, das:
1. Module initialisiert
2. Dependencies verdrahtet
3. Express Routes registriert
4. Server startet

## Vorteile der Modularisierung

✅ **Bessere Wartbarkeit** - Jedes Modul hat eine klare Verantwortung
✅ **Testbarkeit** - Module können isoliert getestet werden
✅ **Wiederverwendbarkeit** - Module können in anderen Projekten genutzt werden
✅ **Übersichtlichkeit** - Server.js ist viel leichter zu verstehen
✅ **Fehlerbehandlung** - Logik ist besser lokalisiert
✅ **Skalierbarkeit** - Neue Features lassen sich leicht als Module hinzufügen

## Beibehaltene Funktionalität

- ✅ MQTT-Integration (inkl. Tasmota Feedback)
- ✅ WebSocket Broadcasting
- ✅ Zeitplan-Management
- ✅ Auto-Watering basierend auf Feuchtigkeit
- ✅ Wetter-Integration
- ✅ Graceful Shutdown
- ✅ Datei-Logging
- ✅ Alle API-Endpoints
