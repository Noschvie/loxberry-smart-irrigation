# Go-Backend `irrigationd`

Das Go-Backend ersetzt das eingefrorene Node-Backend schrittweise
([Backend-Implementierungsplan](BACKEND-IMPLEMENTIERUNGSPLAN.md)). Es behaelt
REST-API, Datenbank und Konfigurationsdatei des Node-Backends, sodass eine
bestehende Installation ohne Migration umziehen und bis zur Abnahme auf das
Node-Image zurueckwechseln kann.

Stand: Schritt 3 ([#15](https://github.com/Noschvie/loxberry-smart-irrigation/issues/15)),
Grundgeruest, Konfiguration und Persistenz. Ventile, Ablaeufe, Scheduler,
Wetter, MQTT und WebSocket folgen in den Schritten 4 bis 7; bis dahin ist das
Go-Backend nicht fuer den Betrieb gedacht.

## Aufbau

| Paket | Aufgabe |
|---|---|
| `cmd/irrigationd` | Programm: Start, Graceful Shutdown, Unterkommandos `healthcheck` und `version` |
| `internal/config` | Betriebsparameter aus Umgebungsvariablen `IRRIGATION_*` (E-11) |
| `internal/appconfig` | Fachkonfiguration in der JSON-Datei des Node-Backends (Loxone, Wetter, MQTT); atomar geschrieben (BE-07) |
| `internal/store` | SQLite-Datenbank mit dem Schema des Node-Backends, versionierte Migrationen, Repository-Funktionen, Transaktionen (BE-08) |
| `internal/logbuf` | `slog`-Handler: JSON auf stdout und Ringpuffer der letzten 2000 Zeilen fuer `GET /api/logs` (E-12) |
| `internal/api` | REST-API unter `/api` mit `net/http` und `http.ServeMux` |

## Betriebsparameter

| Variable | Standard | Bedeutung |
|---|---|---|
| `IRRIGATION_LISTEN_ADDR` | `:3000` | Adresse der REST-API |
| `IRRIGATION_WS_PORT` | `3001` | Port des WebSocket-Servers, gemeldet von `GET /api/config/ws-port` (Server folgt in Schritt 6) |
| `IRRIGATION_DB_PATH` | `/data/irrigation.db` | SQLite-Datenbank |
| `IRRIGATION_CONFIG_FILE` | `/data/config.json` | Konfigurationsdatei |
| `IRRIGATION_TIMEZONE` | `Europe/Vienna` | Zeitzone fuer Zeitplaene, aktuellen Monat und Logzeilen (E-08) |
| `IRRIGATION_LOG_LEVEL` | `info` | `debug`, `info`, `warn` oder `error` |
| `IRRIGATION_SHUTDOWN_TIMEOUT` | `10s` | Wartezeit fuer offene Anfragen beim Beenden |
| `IRRIGATION_HTTP_READ_HEADER_TIMEOUT` | `10s` | Zeitlimit fuer Anfrage-Header |
| `IRRIGATION_HTTP_IDLE_TIMEOUT` | `120s` | Zeitlimit fuer Keep-Alive-Verbindungen |
| `IRRIGATION_MAX_REQUEST_BYTES` | `10485760` | Hoechstgroesse eines Request-Body (mindestens 1 MiB) |

Ungueltige Werte verhindern den Start; alle Fehler werden gemeinsam gemeldet.

## Container

Das `Dockerfile` baut nach PMSS-Muster (`golang:1.27-trixie`,
`debian:trixie-slim`, `CGO_ENABLED=0`, Benutzer 10001, `HEALTHCHECK` ueber
`irrigationd healthcheck`) fuer `linux/amd64` und `linux/arm64`. Das
Root-Dateisystem kann read-only sein. Veroeffentlicht wird es als
`ghcr.io/noschvie/loxberry-smart-irrigation` (`edge` aus `development`,
`vX.Y.Z` bei Releases, siehe [RELEASE.md](RELEASE.md)); Node-Images
veroeffentlicht GitHub nicht mehr, `Dockerfile.node` dient nur den
API-Konformitaetstests.

```yaml
services:
  irrigationd:
    image: ghcr.io/noschvie/loxberry-smart-irrigation:edge
    read_only: true
    environment:
      TZ: Europe/Vienna
    volumes:
      - irrigation-data:/data
    ports:
      - "3000:3000"
```

Datenbank und Konfiguration liegen im Volume `/data`. Fuer eine bestehende
Installation `irrigation.db` und `config.json` des Node-Backends dorthin
kopieren. Das Verzeichnis einbinden, nicht einzelne Dateien: die
Konfiguration wird ueber eine temporaere Datei und Umbenennen geschrieben.
`TZ` bestimmt die Ortszeit der SQLite-Funktion `datetime('now','localtime')`
(etwa `updated_at` der Saisonfaktoren) wie beim Node-Backend.

Logs gehen als JSON auf stdout und von dort ueber den Docker-Logging-Treiber an
den phylax-syslog-service (Plan 3.1).

## Persistenz

- Die Datenbank wird mit dem Schema des Node-Backends geoeffnet (gleiche
  Tabellen, Indizes und Views, WAL-Modus, Fremdschluessel an wie bei
  better-sqlite3). Standardzeilen (Wintersperre, Daily-Check-Einstellungen,
  zwoelf Saisonfaktoren, zwoelf Tasmota-Zonen in einer leeren Datenbank)
  entstehen bei jedem Start wie im Node-Backend.
- Migrationen sind nummeriert; `PRAGMA user_version` haelt die Zahl der
  angewandten Migrationen. Migration 1 ist das Node-Schema mit
  `CREATE ... IF NOT EXISTS` und laeuft deshalb auf leeren und bestehenden
  Datenbanken. Das Node-Backend ignoriert `user_version` und kann die
  Datenbank weiter oeffnen, solange Migrationen nur ergaenzen. Eine Datenbank
  mit hoeherer Version als das Programm kennt, wird nicht geoeffnet.
- Datumsspalten werden wie gespeichert als Zeichenkette ausgeliefert.
- Mehrfachschreibvorgaenge laufen in Transaktionen: die zwoelf Saisonfaktoren
  werden vorab vollstaendig geprueft und gemeinsam geschrieben (BE-08), die
  Zonennamen des Setups gemeinsam mit der Konfigurationsdatei (BE-07).

## Konfigurationsdatei (BE-04, BE-07)

- Fehlt die Datei, wird sie mit den Standardwerten angelegt (Modus 0600, sie
  enthaelt Passwoerter). Eine Datei im alten Wetterformat (`lat`, `lon`,
  `rainAmountThreshold`) wird wie beim Node-Backend umgewandelt und
  zurueckgeschrieben. Eine unlesbare oder ungueltige Datei verhindert den
  Start; das Node-Backend lief in diesem Fall mit leerer Konfiguration weiter.
- Unbekannte Schluessel auf oberster Ebene (etwa `setup_complete`) bleiben
  erhalten.
- Geschrieben wird atomar. Erst nach erfolgreichem Schreiben gilt die neue
  Konfiguration auch im Speicher. Schlaegt das Schreiben fehl, antwortet die
  API mit HTTP 500, `success:false` und
  `error: "Konfiguration konnte nicht gespeichert werden"`, ohne Pfad oder
  Inhalt.
- `POST /api/settings/config`: Zonennamen und Datei werden zusammen
  gespeichert; die Transaktion der Zonennamen wird erst nach dem Schreiben der
  Datei bestaetigt, ein Schreibfehler aendert also nichts. Scheitert danach
  ausnahmsweise die Bestaetigung der Transaktion, meldet die API einen Fehler
  (Datei gespeichert, Zonennamen nicht) statt Erfolg.
- `POST /api/mqtt/config` uebernimmt `enabled` und `baseTopic` in die Datei
  (BE-04); Broker und Zugangsdaten bleiben unveraendert. Scheitert nach dem
  Speichern der Neustart der MQTT-Verbindung, meldet die API HTTP 500 mit dem
  Hinweis, dass die Konfiguration gespeichert ist.

## Routen in Schritt 3

`GET /api/health`, `GET /api/config/ws-port`, `GET /api/logs`,
`GET /api/zones`, `GET /api/zones/{id}`, `GET /api/sequences`,
`GET /api/schedules`, `GET /api/schedules/{id}`, `GET /api/history`,
`GET /api/database/schema`, `GET|POST /api/settings/config`,
`GET|POST /api/settings/winter-mode`, `GET|POST /api/settings/daily-check`,
`GET /api/settings/control-methods`, `GET /api/mqtt/status`,
`POST /api/mqtt/config`, `GET /api/seasonal-factors`,
`GET /api/seasonal-factors/current`, `PUT /api/seasonal-factors/{month}`,
`POST /api/seasonal-factors/bulk`.

Bis zum MQTT-Client (Schritt 6) meldet das Backend `mqtt_connected:false`, und
die Wintersperre wird noch nicht per MQTT veroeffentlicht.

## Abweichungen zum Node-Backend

| Bereich | Node-Backend | Go-Backend |
|---|---|---|
| `GET /api/logs` | Zeilen aus `logs/app.log` seit Anlage der Datei | Ringpuffer seit dem letzten Start (E-12); nur INFO, WARN und ERROR, Debug-Ausgaben nur auf stdout |
| Saisonfaktoren `POST /bulk` | Teilaenderung bei ungueltigem Wert (BE-08) | 400, kein Monat geaendert |
| Konfiguration speichern | Erfolg auch bei Schreibfehler (BE-07) | Fehlerantwort, nichts geaendert |
| `POST /api/mqtt/config` | Werte nach Neustart verloren (BE-04) | in der Datei gespeichert |
| `GET /api/settings/control-methods` | HTTP 500 (NODE-01) | 200 wie dokumentiert |
| Ungueltige Konfigurationsdatei | Start mit leerer Konfiguration | kein Start |
| Aktueller Monat der Saisonfaktoren | Zeitzone des Containers (`TZ`) | `IRRIGATION_TIMEZONE` (E-08) |

Beibehalten wird auch, dass das Speichern eines Saisonfaktors dessen
Beschreibung leert.

## Tests

```sh
go test -race -count=1 ./...
```

Die Unit-Tests decken Konfiguration (Schreibfehler, Neustart, altes Format),
Migrationen auf leerer und auf der anonymisierten Bestandsdatenbank,
Transaktionsabbruch bei ungueltigem Saisonwert und die Routen ab. Die
API-Konformitaetstests laufen in CI gegen das Go-Backend fuer die Tests in
[`test/conformance/go-tests.txt`](../test/conformance/go-tests.txt), siehe
[README der Suite](../test/conformance/README.md).
