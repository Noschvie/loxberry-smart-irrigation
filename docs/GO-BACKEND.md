# Go-Backend `irrigationd`

Das Go-Backend ersetzt das eingefrorene Node-Backend schrittweise
([Backend-Implementierungsplan](BACKEND-IMPLEMENTIERUNGSPLAN.md)). Es behaelt
REST-API, Datenbank und Konfigurationsdatei des Node-Backends, sodass eine
bestehende Installation ohne Migration umziehen und bis zur Abnahme auf das
Node-Image zurueckwechseln kann.

Stand: Schritt 5 ([#17](https://github.com/Noschvie/loxberry-smart-irrigation/issues/17)),
Zonen, Sequenzen und Fachlogik, auf Schritt 4
([#16](https://github.com/Noschvie/loxberry-smart-irrigation/issues/16),
Ablaufsteuerung und Aktoren) und Schritt 3
([#15](https://github.com/Noschvie/loxberry-smart-irrigation/issues/15),
Grundgeruest, Konfiguration und Persistenz). Zonen, Sequenzen und Zeitplaene
lassen sich anlegen, aendern und loeschen; Zonen, Sequenzen und Zeitplaene
lassen sich von Hand starten, alles laesst sich global stoppen. Die
Bewaesserungsentscheidung nach Feuchte und die Saisonanpassung stehen bereit.
Scheduler (Zeitplaene und Daily-Check zur Uhrzeit), Feuchte-Automatik,
Wetter, der restliche MQTT-Umfang und WebSocket folgen in den Schritten 6 und
7; bis dahin ist das Go-Backend nicht fuer den Betrieb gedacht.

## Aufbau

| Paket | Aufgabe |
|---|---|
| `cmd/irrigationd` | Programm: Start, Graceful Shutdown, Unterkommandos `healthcheck` und `version` |
| `internal/config` | Betriebsparameter aus Umgebungsvariablen `IRRIGATION_*` (E-11) |
| `internal/appconfig` | Fachkonfiguration in der JSON-Datei des Node-Backends (Loxone, Wetter, MQTT); atomar geschrieben (BE-07) |
| `internal/store` | SQLite-Datenbank mit dem Schema des Node-Backends, versionierte Migrationen, Repository-Funktionen, Transaktionen (BE-08) |
| `internal/logbuf` | `slog`-Handler: JSON auf stdout und Ringpuffer der letzten 2000 Zeilen fuer `GET /api/logs` (E-12) |
| `internal/api` | REST-API unter `/api` mit `net/http` und `http.ServeMux` |
| `internal/control` | Ablaufsteuerung: einziger Ort, der Ventile schaltet; Interlock, Laeufe mit Lauf-ID und eigenem `context.Context`, Einzel- und Globalstopp (BE-01, BE-02) |
| `internal/irrigation` | Fachlogik: Bewaesserungsentscheidung nach Feuchte (BE-05, E-06), Saisonanpassung (BE-06, E-07), Planung von Sequenzen, Daily-Check und Feuchte-Automatik; startet Sequenzen ueber den Ablaufsteuerer |
| `internal/actuator` | Aktoren Loxone (HTTP), Tasmota (MQTT mit Rueckmeldung) und generisches MQTT hinter einer Schnittstelle |
| `internal/mqtt` | Broker-Verbindung mit paho `autopaho` (wie PMSS): Senden, Tasmota-Rueckmeldungen, Zonenstatus |
| `internal/clock` | Uhr als Schnittstelle; Tests stellen eine kuenstliche Uhr vor, statt Laufzeiten abzuwarten |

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
- Migration 2 (BE-05) ergaenzt `zones.moisture_updated_at` (Zeitpunkt der
  letzten Feuchtemessung, RFC 3339 in UTC). Bestehende Werte bleiben, die
  Spalte ist dort `NULL`: Eine 0 ohne Herkunft gilt nicht als Messung. Das
  Node-Backend liest die Datenbank danach unveraendert.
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

## Ablaufsteuerung und Aktoren (Schritt 4)

Ventile schaltet nur der Ablaufsteuerer (`internal/control`). Er
serialisiert alle Schaltbefehle und fuehrt den Ventilzustand im Speicher.

**Laeufe.** Jeder Lauf (manueller Start, spaeter Sequenz, Daily-Check,
Feuchte-Automatik, Zeitplan) hat eine eindeutige Lauf-ID, einen eigenen
`context.Context` und eine Liste von Schritten (Zone, Dauer) mit Pause
dazwischen. Alle Wartezeiten laufen ueber die Uhr-Schnittstelle und sind
abbrechbar. Ein Lauf schaltet am Ende eines Schritts nur das Ventil ab, das
er noch besitzt; alte Timer koennen spaetere Laeufe deshalb nicht stoppen.
Abgeschlossene Laeufe bleiben (50 Stueck) im Speicher; die Ablage in SQLite
(E-09) und die Abfrage per API folgen mit BE-11.

**Interlock.** Es ist hoechstens ein Ventil offen. Vor jedem Start wird jedes
andere Ventil abgeschaltet, das nicht nachweislich aus ist. Scheitert das
oder bestaetigt ein Geraet mit Rueckmeldung das Abschalten nicht, startet
die neue Zone nicht (HTTP 502, BE-02). Das gilt bewusst auch fuer ein
Tasmota-Geraet, das dauerhaft nicht antwortet: Es blockiert weitere Starts,
bis sein Ventil nachweislich aus ist (vom Nutzer bestaetigt 2026-12-08). Ein Start, der einem laufenden Ablauf
das Ventil abnimmt, beendet diesen Ablauf; der spaetere Start gewinnt. Ein
Ablauf in seiner Pause besitzt kein Ventil und laeuft weiter.

**Stoppen.** `POST /api/zones/{id}/stop` bricht den Lauf ab, dem die Zone
gehoert, auch eine Sequenz oder den Daily-Check (E-04), und sendet den
Abschaltbefehl auch dann, wenn die Zone nicht als offen bekannt ist.
`POST /api/operations/stop-all` und `POST /api/zones/stopall` brechen alle
Laeufe ab und schalten jedes Ventil ab, das nicht nachweislich aus ist,
einschliesslich der in der Datenbank als aktiv gespeicherten Zonen. Ein
Stopp waehrend eines laufenden Startbefehls wartet diesen ab und schaltet
die Zone danach ab. Kuenftige, unabhaengig geplante Laeufe bleiben
moeglich. Beim Beenden des Programms (SIGTERM) werden ebenfalls alle Laeufe
abgebrochen und alle Ventile abgeschaltet.

**Ergebnisse der Aktoren (E-03).**

| Steuerungsart | Befehl | Erfolg | Fehler |
|---|---|---|---|
| Loxone | `GET http://<host>/dev/sps/io/<ausgang>/<1\|0>` mit Basic-Auth, 5 s | HTTP 2xx und `Code="200"` (soweit vorhanden); keine Rueckmeldung des Ventils | Netzfehler, Zeitueberschreitung, anderer Status oder Code |
| Tasmota | `cmnd/<topic>/POWER<n>` `ON`/`OFF`, QoS 1 | Geraet meldet den Zustand ueber `stat/<topic>/POWER<n>` oder `RESULT` binnen 3 s: `confirmed:true`; keine Meldung: Erfolg mit `confirmed:false` | nicht verbunden, Senden fehlgeschlagen, Geraet meldet weiterhin den alten Zustand |
| MQTT | Topic der Zone, `text`/`json`/`binary`, QoS 1, Retain laut Zone | Broker bestaetigt; keine Rueckmeldung des Ventils | nicht verbunden, keine Bestaetigung |

Fehlt das Steuerungsziel, ist Loxone nicht eingerichtet oder MQTT nicht
verbunden, wird nichts gesendet; der Ventilzustand bleibt dann, wie er war.
Ein Timeout ist nie eine Geraetebestaetigung. Schlaegt ein Start fehl,
sendet der Ablaufsteuerer vorsorglich einen Abschaltbefehl.

**Angeforderter und gemeldeter Zustand.** `is_active` in der Datenbank ist
bei Loxone und MQTT der zugestellte Befehl, bei Tasmota die Meldung des
Geraets; ein unbestaetigter Tasmota-Befehl aendert `is_active` nicht. Der
Ablaufsteuerer fuehrt zusaetzlich offene und unklare Ventile; nach einem
Neustart gelten die als aktiv gespeicherten Zonen als unklar und werden vom
naechsten Interlock oder Stopp abgeschaltet.

**MQTT.** Die Verbindung entsteht beim Start, wenn `mqtt.enabled` gesetzt
ist, und nach `POST /api/mqtt/config` neu. Das Backend abonniert
`stat/+/+` und verarbeitet damit Rueckmeldungen aller Tasmota-Geraete, auch
spaeter angelegter (Befund NEW-01 des Node-Backends). Nach jedem Verbinden
fragt es den Zustand aller Tasmota-Relais ab (leere Nachricht an
`cmnd/<topic>/POWER<n>`). Es veroeffentlicht `<baseTopic>/status/zone/<id>`
(`ON`/`OFF`) und beim Start `<baseTopic>/detail/zone/<id>` (JSON), beides
retained, wie das Node-Backend. Feuchtesensoren, Befehle per MQTT,
Systemstatus und Wintersperre folgen in Schritt 6.

**Zonen anlegen (BE-03, E-05).** `POST /api/zones` legt Steuerungsart und
Ziel gemeinsam an: `control_method` (`loxone`, `tasmota`, `mqtt`) ist
Pflicht, ebenso das Ziel der Steuerungsart (`loxone_output`,
`tasmota_topic` mit `tasmota_relay` 1 bis 32, `mqtt_control_topic` mit
`mqtt_payload_format`). Sonst antwortet die API mit 400. Antwort und ID
entsprechen dem Node-Backend. `PUT /api/zones/{id}/control` prueft das
Ergebnis als Ganzes: Eine Steuerungsart ohne Ziel wird abgelehnt.
`DELETE /api/zones/{id}` schaltet eine offene Zone vorher ab und loescht sie
nicht, wenn das scheitert.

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

Die Wintersperre wird noch nicht per MQTT veroeffentlicht (Schritt 6).

## Routen in Schritt 4

`POST /api/zones`, `DELETE /api/zones/{id}`, `PUT /api/zones/{id}/control`,
`POST /api/zones/{id}/start`, `POST /api/zones/{id}/stop`,
`POST /api/zones/stopall`, `POST /api/operations/stop-all`.

Erfolgsantworten wie beim Node-Backend; zusaetzlich `confirmed` bei
Tasmota-Zonen und bei Teilergebnissen `unconfirmed_zones`. Fehler:
`400` (ungueltige ID, unbekannte Zone, ungueltige Zone), `423`
(Wintersperre), `502` mit `success:false` und `error` (Schaltbefehl
fehlgeschlagen, Interlock nicht moeglich; beim Globalstopp zusaetzlich
`failed_zones` mit `zone_id` und `error`). `sequences_stopped` zaehlt alle
abgebrochenen Ablaeufe ausser manuellen Einzelstarts.

## Fachlogik (Schritt 5)

**Saisonanpassung (E-07, BE-06).** Fuer Sequenzen, Zeitplaene, Daily-Check
und Feuchte-Automatik gilt eine Regel: Dauer = Basisdauer x Faktor des
aktuellen Monats in `IRRIGATION_TIMEZONE`, kaufmaennisch gerundet. Bei einem
Faktor unter 10 % (also auch 0 %) oder einer Dauer unter 2 Minuten wird die
Zone uebersprungen; der Grund steht im Log und im Laufstatus. Manuelle
Einzelstarts bleiben unangepasst. Uebersprungene Schritte bleiben in der
Reihenfolge des Laufs und bekommen keine Pause.

**Feuchte (BE-05).** `GET /api/zones` und `GET /api/zones/{id}` liefern
zusaetzlich `moisture_updated_at` und `moisture_status`:

| `moisture_status` | Bedeutung |
|---|---|
| `valid` | Messung 0..100 %, nicht aelter als 24 Stunden |
| `missing` | keine Messung empfangen (neue Zone, Altbestand mit 0) |
| `stale` | Messung aelter als 24 Stunden |
| `invalid` | gespeicherter Wert ausserhalb 0..100 |

`moisture` bleibt fuer alte Clients unveraendert. Schwell- und Optimalwert
werden ohne Truthiness-Fallback gelesen: 0 ist ein Wert, nur `NULL` nimmt
die Vorgaben 30 bzw. 60.

| Entscheidung | Daily-Check (Einzelzonen) | Feuchte-Automatik |
|---|---|---|
| gueltige Messung ueber Schwellwert | uebersprungen | nicht gegossen |
| gueltige Messung bis Schwellwert | Standarddauer der Zone | 10 Minuten plus 2 je 5 Punkte unter dem Optimalwert, hoechstens 30 |
| keine, veraltete oder ungueltige Messung | Standarddauer mit Hinweis (E-06) | nicht gegossen, Grund im Log (der Sensor ist optional; solche Zonen giessen ueber Zeitplan oder Daily-Check) |

Beide Dauern werden danach saisonal angepasst. Daily-Check und
Feuchte-Automatik werden in Schritt 6 vom Scheduler ausgeloest; die
Planung (`irrigation.DailyCheckZones`, `irrigation.MoistureAutomation`)
ist fertig und getestet. Die Feuchtewerte schreibt ab Schritt 6 der
MQTT-Empfang mit Zeitstempel.

## Routen in Schritt 5

`PUT /api/zones/{id}`, `POST /api/sequences`, `PUT /api/sequences/{id}`,
`DELETE /api/sequences/{id}`, `POST /api/sequences/{id}/start`,
`POST /api/schedules`, `PUT /api/schedules/{id}`,
`DELETE /api/schedules/{id}`, `POST /api/schedules/{id}/run`.

Antworten und Fehlerformen wie beim Node-Backend. Ein Sequenzstart laeuft
im Hintergrund ueber den Ablaufsteuerer (5 Sekunden Pause zwischen Zonen,
spaeterer Start gewinnt, Globalstopp bricht ab). Die Wintersperre prueft
der Ablaufsteuerer bei jedem Schritt.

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
| Schaltfehler beim Start/Stopp | Erfolg, Zone als aktiv gespeichert (BE-02) | HTTP 502, `success:false`, Zone bleibt inaktiv |
| Tasmota ohne Rueckmeldung | Erfolg ohne Hinweis | Erfolg mit `confirmed:false` (E-03) |
| Interlock | alte Zone wird in der Datenbank auch bei Fehlschlag als aus gefuehrt | neue Zone startet nur, wenn die alte nachweislich aus ist |
| Globalstopp | Daily-Check und laufende Sequenzschritte laufen weiter (BE-01) | alle Laeufe abgebrochen; Teilfehler als HTTP 502 mit `failed_zones` |
| Einzelstopp einer Zone aus einem Ablauf | nur die Zone | der ganze Ablauf (E-04) |
| Programmende | Ventile bleiben offen | alle Ventile werden abgeschaltet |
| `POST /api/zones` | ignoriert Steuerungsart, legt `tasmota` ohne Topic an (BE-03) | Steuerungsart und Ziel Pflicht, sonst 400 (E-05) |
| Tasmota-Rueckmeldungen | nur fuer beim Verbinden bekannte Geraete (NEW-01) | fuer alle Geraete |
| `PUT /api/zones/{id}` | speichert ungeprueft | Schwell-/Optimalwert 0..100, Schwelle nicht ueber Optimalwert, Dauer ab 1, sonst 400 |
| Feuchtestatus | nicht vorhanden; 0 neuer Zonen sieht wie eine Messung aus | `moisture_status`, `moisture_updated_at` (BE-05) |
| `POST /api/sequences` | speichert Schritte ungeprueft (NODE-03) | Zone muss existieren, Dauer ganze Minuten ab 1, sonst 400 |
| `POST/PUT /api/schedules` | `enabled:true` und unbekannte Sequenz: 500; ungueltige Tage/Uhrzeit gespeichert (NODE-03) | `enabled` als Boolean oder 0/1; Tage 0..6, Uhrzeit HH:MM, Sequenz muss existieren, sonst 400 |
| Saisonfaktor im Daily-Check-Einzelzonenmodus | mindestens 1 Minute, auch bei 0 % (BE-06) | Regel aus E-07: 0 % und unter 10 % giessen nicht |
| Sequenzstart | stoppt vorab alle Zonen, auch bei nur uebersprungenen Schritten | Interlock erst beim ersten Schritt, der laeuft |
| Feuchte-Automatik | alle Zonen, auch deaktivierte; Faktor nicht beruecksichtigt | nur aktivierte Zonen; Saisonanpassung (E-07) |

Beibehalten wird auch, dass das Speichern eines Saisonfaktors dessen
Beschreibung leert.

## Tests

```sh
go test -race -count=1 ./...
```

Die Unit-Tests decken Konfiguration (Schreibfehler, Neustart, altes Format),
Migrationen auf leerer und auf der anonymisierten Bestandsdatenbank,
Transaktionsabbruch bei ungueltigem Saisonwert, den Ablaufsteuerer mit
kuenstlicher Uhr, die Fachlogik tabellengetrieben (Feuchte 0, 100, gleich
Schwelle, fehlender Sensor, Saisonfaktor mit Rundung und Mindestdauer) und
die Routen ab. Die
API-Konformitaetstests laufen in CI gegen das Go-Backend fuer die Tests in
[`test/conformance/go-tests.txt`](../test/conformance/go-tests.txt), siehe
[README der Suite](../test/conformance/README.md).
