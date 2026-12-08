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
| Testumgebung | [`env/compose.yaml`](env/compose.yaml) | Mosquitto, Geraetesimulator, Backend aus dem Repository-`Dockerfile` |
| Geraetesimulator | [`../devicesim`](../devicesim) | Loxone-HTTP (Basic Auth, `/dev/sps/io/...`), Tasmota per MQTT mit und ohne Rueckmeldung, MQTT-Rekorder, Open-Meteo/Nominatim/OpenWeatherMap per HTTPS |
| Testfaelle | `*_test.go` | je Bereich eine Datei: Zonen, Sequenzen, Zeitplaene, Wetter, MQTT/Tasmota, Einstellungen, Saisonfaktoren, System, WebSocket |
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
| `IRRIGATION_TEST_RECORD_DIR` | schreibt jede Antwort nach `<dir>/<backend>.jsonl` fuer die OpenAPI-Pruefung |
| `IRRIGATION_CONFORMANCE_BACKEND_IMAGE` | (Compose) fertiges Backend-Image statt Build aus dem `Dockerfile` |

Die Tests laufen nacheinander gegen eine gemeinsame Instanz. Jeder Test legt
seine Zonen, Sequenzen und Zeitplaene selbst an und raeumt sie wieder auf;
Wintersperre, Saisonfaktoren und Daily-Check werden am Testende
zurueckgesetzt. Ein Lauf dauert etwa 15 Sekunden.

CI: [`.github/workflows/conformance.yml`](../../.github/workflows/conformance.yml)
fuer Pull Requests nach `development` und `main` sowie Pushes auf
`development`. Die Zusammenfassung des Laufs zeigt die erwarteten
Abweichungen.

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
| BE-03-CREATE | BE-03 | `POST /zones` ignoriert `control_method`, legt `tasmota` ohne Topic an | Steuerungsart und Ziel werden gespeichert |
| BE-03-INVALID | BE-03, E-05 | `POST /zones` ohne Namen: 500 mit SQLite-Fehlertext | 400 |
| E-05-NO-METHOD | E-05 | `POST /zones` ohne Steuerungsart legt eine Zone an | 400 |
| BE-08-PARTIAL | BE-08 | ungueltiger Wert im Bulk-Update: vorherige Monate bereits geaendert | 400, kein Monat geaendert |
| NEW-01-TASMOTA-SUBSCRIBE | neuer Befund | Rueckmeldungen neuer Tasmota-Geraete erst nach MQTT-Neuverbindung | sofort |
| DOC-01 | openapi.yaml | dokumentiert `POST /zones/stop-all`, Node bedient `/zones/stopall` | Dokument und Backend gleich |
| DOC-02 | openapi.yaml | dokumentiert `POST /sequences/{id}/run`, Node bedient `/start` | Dokument und Backend gleich |
| DOC-03 | openapi.yaml, E-10 | `GET /history/stats` dokumentiert, nicht vorhanden (404) | wie dokumentiert |
| DOC-04 | openapi.yaml, E-10 | `GET /tasmota/devices` dokumentiert, nicht vorhanden (404) | wie dokumentiert |

BE-01 (Stopp laufender Ablaeufe) und die Zeitplanausloesung brauchen eine
steuerbare Uhr oder lange Wartezeiten; sie folgen mit eigenen Tests.

## OpenAPI-Pruefung

[`check.py`](../openapi/check.py) prueft, dass `openapi.yaml` gueltig ist,
vergleicht die Operationen mit den Routen des Node-Backends und validiert
jede aufgezeichnete Antwort gegen das Dokument. `--require-all` verlangt,
dass jede der 51 Operationen (40 Pfade) mindestens einmal aufgezeichnet wurde.

Bekannte Differenzen zwischen Dokument und Node-Referenz stehen in
[`baseline-node.txt`](../openapi/baseline-node.txt); sie lassen die Pruefung
gruen, jede neue Differenz laesst sie scheitern. Die Liste ist die
Arbeitsgrundlage fuer den Abgleich von `openapi.yaml` mit der
API-Spezifikation; Eintraege entfallen, sobald das Dokument korrigiert ist
(`check.py --update-baseline` schreibt die Liste neu). Antworten, die ein
Test als erwartete Abweichung markiert, und Aufrufe undokumentierter Routen
(`Undocumented()`) werden getrennt ausgewiesen.
