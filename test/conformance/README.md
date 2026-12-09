# API-Konformitaetstests

Black-Box-Suite fuer die REST- und WebSocket-Schnittstelle des Backends
(Backend-Plan, Abschnitt 5.2, Issue #14). Die Tests laufen per URL gegen eine
laufende Instanz: zuerst gegen das Node-Backend als Referenz, spaeter
unveraendert gegen das Go-Backend. Sie pruefen Statuscodes, Feldnamen,
Datentypen (`null` gegenueber `0`, Ganzzahl 0/1 statt Boolean, `days` als
JSON-String), nackte Arrays und Fehlerformen sowie die Wirkung auf die
simulierten Geraete.

## Aufbau

| Teil | Ort | Aufgabe |
|---|---|---|
| Testumgebung | [`env/compose.yaml`](env/compose.yaml) | Mosquitto, Geraetesimulator, Node-Backend aus `Dockerfile.node` |
| Geraetesimulator | [`../devicesim`](../devicesim) | Loxone-HTTP (Basic Auth, `/dev/sps/io/...`), Tasmota per MQTT mit und ohne Rueckmeldung, MQTT-Rekorder, Open-Meteo/Nominatim/OpenWeatherMap per HTTPS |
| Testfaelle | `*_test.go` | je Bereich eine Datei: Zonen, Sequenzen, Zeitplaene, Wetter, MQTT/Tasmota, Einstellungen, Saisonfaktoren, System, WebSocket, Schaltfehler (BE-02), Laufstatus/ID/Historie/Reconnect (BE-11) |
| Erwartete Abweichungen | [`deviations.go`](deviations.go) | bekannte Abweichungen je Backend mit BE-Item bzw. Entscheidung |
| OpenAPI-Pruefung | [`../openapi/check.py`](../openapi/check.py) | aufgezeichnete Antworten und Node-Routen gegen `webfrontend/docs/openapi.yaml` |

Das Backend erreicht in der Testumgebung nur simulierte Geraete: Loxone unter
`devicesim:8081`, Tasmota und generisches MQTT ueber den Test-Broker. Die
oeffentlichen Hostnamen der Wetterdienste zeigen im Testnetz per
Netzwerk-Alias auf den Simulator; dessen beim Start erzeugte Test-CA vertraut
das Backend ueber `NODE_EXTRA_CA_CERTS` (Go: `SSL_CERT_FILE`). Eine reale
Bewaesserung kann nicht ausgeloest werden. Die Konfiguration
[`env/config.json`](env/config.json) wird bei jedem Start frisch kopiert.

## Ausfuehren

```sh
docker compose -f test/conformance/env/compose.yaml up -d --build --wait
IRRIGATION_TEST_URL=http://127.0.0.1:13000 \
IRRIGATION_TEST_WS_URL=ws://127.0.0.1:13001 \
IRRIGATION_TEST_DEVICESIM_URL=http://127.0.0.1:18080 \
IRRIGATION_TEST_RECORD_DIR=/tmp/records \
  go test -count=1 -v ./test/conformance/

python3 -m venv .venv && .venv/bin/pip install -r test/openapi/requirements.txt
.venv/bin/python test/openapi/check.py --records /tmp/records --require-all

docker compose -f test/conformance/env/compose.yaml down -v
```

| Variable | Bedeutung |
|---|---|
| `IRRIGATION_TEST_URL` | Basis-URL des Backends; ohne sie werden alle Tests uebersprungen, `go test ./...` bleibt ein reiner Unit-Test-Lauf |
| `IRRIGATION_TEST_WS_URL` | WebSocket-URL |
| `IRRIGATION_TEST_DEVICESIM_URL` | Steuer-API des Simulators; Tests mit Geraetewirkung werden ohne sie uebersprungen |
| `IRRIGATION_TEST_BACKEND` | `node` (Standard) oder `go`; waehlt die erwarteten Abweichungen |
| `IRRIGATION_TEST_TIMING` | `1` schaltet die `TestTiming*`-Tests ein (Zeitplaene, Daily-Check, BE-01, BE-06; etwa zehn Minuten) |
| `IRRIGATION_TEST_DATASET` | `bestand`, wenn das Backend mit der anonymisierten Datenbank gestartet wurde; schaltet die `TestBestand*`-Tests ein |
| `IRRIGATION_TEST_RECORD_DIR` | schreibt jede Antwort nach `<dir>/<backend>.jsonl` fuer die OpenAPI-Pruefung |
| `IRRIGATION_CONFORMANCE_BACKEND_IMAGE` | (Compose) fertiges Backend-Image statt Build aus `Dockerfile.node` |

Die Tests laufen nacheinander gegen eine gemeinsame Instanz. Jeder Test legt
seine Zonen, Sequenzen und Zeitplaene selbst an und raeumt sie wieder auf;
Wintersperre, Saisonfaktoren und Daily-Check werden am Testende
zurueckgesetzt. Ein Lauf dauert etwa 15 Sekunden.

CI: [`.github/workflows/conformance.yml`](../../.github/workflows/conformance.yml)
(Node-Referenz, Go-Backend, zeitabhaengige Tests) fuer Pull Requests nach `development` und `main` sowie Pushes auf
`development`. Die Zusammenfassung des Laufs zeigt die erwarteten
Abweichungen.

## Go-Backend

Das Go-Backend (`cmd/irrigationd`, [GO-BACKEND.md](../../docs/GO-BACKEND.md))
laeuft in derselben Umgebung; das Overlay
[`env/compose.go.yaml`](env/compose.go.yaml) ersetzt den Node-Container durch
das Image aus dem `Dockerfile`. Seit Schritt 7 des Backend-Plans
(#19) besteht es die gesamte Suite; die fruehere Liste `go-tests.txt`
entfaellt.

```sh
docker compose -f test/conformance/env/compose.yaml \
  -f test/conformance/env/compose.go.yaml up -d --build --wait
IRRIGATION_TEST_URL=http://127.0.0.1:13000 IRRIGATION_TEST_BACKEND=go \
  go test -count=1 -v ./test/conformance/

# mit der anonymisierten Datenbank
docker compose -f test/conformance/env/compose.yaml \
  -f test/conformance/env/compose.go.yaml \
  -f test/conformance/env/compose.go-bestand.yaml up -d --wait --force-recreate backend
IRRIGATION_TEST_URL=http://127.0.0.1:13000 IRRIGATION_TEST_BACKEND=go \
IRRIGATION_TEST_DATASET=bestand \
  go test -count=1 -v -run 'TestBestand' ./test/conformance/
```

In CI laeuft im Job `conformance-go` die ganze Suite; die aufgezeichneten
Antworten prueft `check.py --backend go --require-all` gegen
`openapi.yaml`, jede dokumentierte Operation muss also vorkommen. Die
`TestTiming*`-Tests laufen im eigenen Job `timing-go`.

## Umstellungstest

Der Umstellungstest (Backend-Plan 5.9, [UMSTELLUNG.md](../../docs/UMSTELLUNG.md))
laesst Node, Go, wieder Node und wieder Go nacheinander auf denselben
Daten laufen: benannte Volumes `handover-data` und `handover-config`, angelegt
wie die Verzeichnisse einer produktiven Installation und gefuellt mit einer
Kopie der anonymisierten Bestandsdatenbank
([`env/compose.handover.yaml`](env/compose.handover.yaml),
[`env/compose.go-handover.yaml`](env/compose.go-handover.yaml)). Vor jedem
Start des Go-Backends gehen die Dateien wie in der Anleitung an den Benutzer
10001. `TestHandover` prueft je Phase, dass das Backend Zonen, Sequenzen,
Zeitplaene, Saisonfaktoren, Einstellungen, Konfiguration und Historie so
liest, wie das vorige sie hinterlassen hat (das Go-Backend muss jedes Feld des
Node-Backends liefern), und aendert dann selbst Daten fuer die naechste Phase.

```sh
test/conformance/env/handover.sh                     # baut die Images
HANDOVER_NO_BUILD=1 DOCKER="sudo docker" test/conformance/env/handover.sh
```

| Variable | Bedeutung |
|---|---|
| `IRRIGATION_TEST_HANDOVER` | Phase `node-before`, `go`, `node-after` oder `go-again`; schaltet `TestHandover` ein |
| `IRRIGATION_TEST_HANDOVER_DIR` | Verzeichnis, in dem jede Phase ihren Endstand fuer die naechste ablegt |

In CI laeuft das Skript im Job `handover`.

## Anonymisierte Bestandsdatenbank

[`env/testdata/bestand.db`](env/testdata/bestand.db) ist die Datenbank einer
echten Installation (Stand 2026-12-08), bereinigt mit
[`tools/find-sensitive-data.py`](../../tools/README.md) und
[`tools/anonymize-db.py`](../../tools/README.md): Ortsbezogene Zonennamen sind
ersetzt, der Scan findet keine Adressen, Zugangsdaten oder Koordinaten.

| Tabelle | Zeilen | Hinweis |
|---|---|---|
| `zones` | 12 | Loxone-Ausgaenge und Ventile mit generischen Namen |
| `sequences` | 4 | Schritte verweisen nur auf vorhandene Zonen |
| `schedules` | 4 | alle deaktiviert, waehrend des Laufs wird nicht gegossen |
| `history` | 6503 | 2025-12 bis 2026-11, auch Zeilen einer geloeschten Zone (15); ids nicht in `created_at`-Reihenfolge |
| `weather_log` | 25987 | Messwerte ohne Ortsangabe |
| `seasonal_factors` | 12 | |
| `settings` | 4 | Daily-Check deaktiviert |
| `users`, `config` | 0 | |

Das Compose-Overlay [`env/compose.bestand.yaml`](env/compose.bestand.yaml)
startet das Backend mit einer Kopie der Datei. Die `TestBestand*`-Tests pruefen
Struktur, Anzahlen und Verweise, keine Namen; die anderen Tests erwarten eine
leere Datenbank und laufen deshalb getrennt:

```sh
docker compose -f test/conformance/env/compose.yaml \
  -f test/conformance/env/compose.bestand.yaml up -d --build --wait
IRRIGATION_TEST_URL=http://127.0.0.1:13000 IRRIGATION_TEST_DATASET=bestand \
  go test -count=1 -v -run 'TestBestand' ./test/conformance/
```

In CI startet der Workflow das Backend nach dem normalen Lauf mit der
Datenbank neu, fuehrt die `TestBestand*`-Tests aus und prueft deren Antworten
gegen `openapi.yaml`. Fuer das Go-Backend ist die Datei der Nachweis, dass es
eine bestehende Installation ohne Migration oeffnet.

## Erwartete Abweichungen

Ein Test prueft das Zielverhalten der API-Spezifikation. Weicht das Backend
unter Test bekanntermassen ab, prueft der Test stattdessen das dokumentierte
Ist-Verhalten und markiert den Fall (`EXPECTED DEVIATION ...` im Log,
Zusammenfassung am Ende des Laufs). Nichts wird still angepasst: Entfaellt
ein Eintrag in `deviations.go`, erwarten die betroffenen Tests das
Zielverhalten.

| Kennung | Bezug | Node-Backend heute | Ziel |
|---|---|---|---|
| BE-02-LOXONE-FAIL | BE-02, E-03 | Loxone antwortet 500, Start trotzdem 200 `success:true`, Zone aktiv | 502 `success:false`, Zone inaktiv |
| BE-02-NO-TARGET | BE-02, BE-03 | Tasmota-Zone ohne Topic: nichts geschaltet, 200 `success:true` | 502 `success:false` |
| BE-02-UNCONFIRMED | BE-02, E-03 | Tasmota ohne Rueckmeldung: Erfolg ohne Hinweis | Erfolg mit `confirmed:false` |
| BE-02-STOP-FAIL | BE-02, E-03 | Loxone antwortet 500 beim Stopp: 200 `success:true`, Zone als inaktiv gespeichert | 502 `success:false`, gespeicherter Status bleibt, `valve_state` `uncertain` |
| BE-02-INTERLOCK | BE-02 | laufende Zone laesst sich nicht abschalten: neue Zone startet trotzdem (200), alte als inaktiv gespeichert | 502 mit Interlock-Fehler; neue Zone startet nicht, alte bleibt aktiv und unklar |
| BE-02-TASMOTA-STUCK | BE-02, E-03 | Tasmota meldet nach ON den alten Zustand: 200 `success:true` | 502 `success:false`, Zone inaktiv |
| BE-02-MQTT-NOT-CONNECTED | BE-02, E-03 | generische MQTT-Zone bei getrennter MQTT-Verbindung: nichts gesendet, 200 `success:true` | 502 `success:false`, Zone inaktiv |
| BE-02-STOP-ALL-FAIL | BE-02 | Globalstopp bei Loxone-Fehler: 200 `success:true`, Fehler nicht gemeldet | 502 `success:false` mit `failed_zones` |
| BE-02-WS-ZONE-ERROR | BE-02 | Schaltfehler erreichen WebSocket-Clients nicht | Ereignis `zone_error` mit Zone, Phase, Fehler und Lauf |
| BE-09-DAILY-PERIODS | BE-09 | nur `forecast.daily`: kein Zeitraum, keine Abdeckung, keine Verfuegbarkeit; Platzhalter `0` von OpenWeatherMap sehen wie echte 0 % aus | `forecast.dailyPeriods` mit `start`, `end`, `kind`, `hours`, `available`, `rainProbability` (`null` ohne Werte); `dailyForecast[].precipitationProbabilityMax` |
| BE-10-SCHEDULER-TIMEZONES | BE-10 | `GET /scheduler/timezones` fehlt (404), die effektiven Scheduler-Zeitzonen sind nicht lesbar | 200 mit `weekly_schedules` und `daily_check` als IANA-Kennung (`null` wenn unbekannt) |
| BE-12-WEATHER-REASON | BE-12 | `GET /weather/status` ohne `restriction`: Regen, Temperatur, ungueltige Regeln und fehlende/veraltete Daten nicht unterscheidbar | additives `restriction` mit `reason`, Werten, Schwellen, `staleAfter` und `outageGraceMinutes` |
| BE-03-CREATE | BE-03 | `POST /zones` ignoriert `control_method`, legt `tasmota` ohne Topic an | Steuerungsart und Ziel werden gespeichert |
| BE-03-INVALID | BE-03, E-05 | `POST /zones` ohne Namen: 500 mit SQLite-Fehlertext | 400 |
| E-05-NO-METHOD | E-05 | `POST /zones` ohne Steuerungsart legt eine Zone an | 400 |
| BE-08-PARTIAL | BE-08 | ungueltiger Wert im Bulk-Update: vorherige Monate bereits geaendert | 400, kein Monat geaendert |
| NEW-01-TASMOTA-SUBSCRIBE | neuer Befund | Rueckmeldungen neuer Tasmota-Geraete erst nach MQTT-Neuverbindung | sofort |
| NODE-01-CONTROL-METHODS | Node-Defekt | `GET /settings/control-methods` liefert 500 | 200 wie dokumentiert |
| NODE-02-CONTROL-STATS | Node-Defekt | `GET /zones/control-stats` von `/zones/{id}` verdeckt (400) | 200 wie dokumentiert |
| BE-05-MOISTURE-STATUS | BE-05 | Zonen ohne `moisture_status`; neue Zone meldet 0 wie einen Messwert | `moisture_status` (`valid`, `missing`, `stale`, `invalid`); neue Zone `missing` |
| NODE-03-VALIDATION | Node-Defekt (E-10) | `POST /sequences` speichert unbekannte Zonen und ungueltige Dauern; `POST /schedules` speichert ungueltige Tage und Uhrzeiten, antwortet bei `enabled:true` und unbekannter Sequenz mit 500 | 400 fuer ungueltige Werte; `enabled` als Boolean oder 0/1 |
| BE-01-SEQUENCE-RESTART | BE-01 | zweiter Start einer laufenden Sequenz ueberschreibt die Laufregistrierung; `stop-all` bricht nur den zweiten Lauf ab, der erste startet nach seinem Schritt die naechste Zone | `stop-all` bricht alle Laeufe ab, keine Zone startet danach |
| BE-01-DAILY-CHECK | BE-01 | `stop-all` bricht den Daily-Check im Einzelzonenmodus nicht ab; nach der Wartezeit startet die naechste Zone | `stop-all` beendet den Daily-Check |

## Zeitabhaengige Tests (Backend-Uhr)

Zeitplaene und Daily-Check loesen zu vollen Minuten auf der Uhr des Backends
aus (Zeitzone `Europe/Vienna`). `clock.go` liest diese Uhr ueber den
`Date`-Header von `GET /api/health` und plant die Testzeiten danach, nicht
nach der Uhr des Testrechners. Die Tests warten echte Minuten; ein
schnellerer Lauf braeuchte eine im Backend einstellbare Uhr, die das
eingefrorene Node-Backend nicht hat. Das Go-Backend bekommt sie als
Schnittstelle fuer seine Unit-Tests (Plan 5.4); die Black-Box-Tests bleiben
fuer beide Backends gleich.

| Test | Prueft |
|---|---|
| `TestTimingSchedule` | Zeitplan startet seine Sequenz zur geplanten Minute; unter Wintersperre nicht; nach `stop-all` laeuft der naechste geplante Start trotzdem (BE-01) |
| `TestTimingSequenceRestart` | BE-01: Sequenz zweimal gestartet, dann `stop-all`: keine weitere Zone |
| `TestTimingDailyCheckStop` | BE-01: `stop-all` waehrend des Daily-Checks (Einzelzonen): keine weitere Zone |
| `TestTimingDailyCheckSeasonZero` | BE-06: Saisonfaktor 0 %: der Daily-Check (Einzelzonen) startet keine Zone und protokolliert den Grund |

Die Tests nutzen `stop-all` und setzen die Feuchte der uebrigen Zonen auf
100 %, damit der Daily-Check nur die Testzonen giesst. Sie laufen deshalb
getrennt, in CI als eigener Job parallel zum Hauptlauf:

```sh
IRRIGATION_TEST_URL=http://127.0.0.1:13000 \
IRRIGATION_TEST_DEVICESIM_URL=http://127.0.0.1:18080 \
IRRIGATION_TEST_TIMING=1 \
  go test -count=1 -timeout 15m -v -run 'TestTiming' ./test/conformance/
```

## OpenAPI-Pruefung

[`check.py`](../openapi/check.py) prueft, dass `openapi.yaml` gueltig ist,
vergleicht die Operationen mit den Routen des Node-Backends und validiert
jede aufgezeichnete Antwort gegen das Dokument. `--require-all` verlangt,
dass jede fuer das jeweilige Backend dokumentierte Operation mindestens
einmal aufgezeichnet wurde: Node 56 Operationen (45 Pfade), Go zusaetzlich
`GET /scheduler/timezones` (BE-10). Additive Go-Endpunkte tragen in OpenAPI
`x-backends: [go]` und werden weder als Node-Routen noch als fehlende
Node-Aufzeichnungen verlangt. Ohne Erweiterung gilt eine Operation fuer
beide Backends.

Das Dokument ist mit dem Node-Backend abgeglichen (Node-Pfade gelten, siehe
[`docs/API-ABWEICHUNGEN.md`](../../docs/API-ABWEICHUNGEN.md)); die Liste
bekannter Differenzen [`baseline-node.txt`](../openapi/baseline-node.txt) ist
leer. Jede neue Differenz laesst die Pruefung scheitern. Antworten, die ein
Test als erwartete Abweichung markiert, und Aufrufe undokumentierter Routen
(`Undocumented()`) werden getrennt ausgewiesen.
