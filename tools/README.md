# Werkzeuge

## find-sensitive-data.py

Listet moeglicherweise sensible Daten in einer **Kopie** der Datenbank auf,
bevor sie anonymisiert als Testdatenbank fuer die API-Konformitaetstests
(Issue #14) dient. Das Skript liest nur (`mode=ro`) und aendert nichts.
Es braucht nur Python 3, keine weiteren Pakete.

### Ablauf

1. Backend stoppen und die Datenbank kopieren; nur mit der Kopie arbeiten:

   ```sh
   docker stop smart-irrigation
   docker cp smart-irrigation:/app/data/irrigation.db ./irrigation-kopie.db
   docker cp smart-irrigation:/app/config/config.json ./config-kopie.json   # optional
   docker start smart-irrigation
   ```

   Mit der mitgelieferten `docker-compose.yml` liegen die Dateien auch direkt
   auf dem Host unter `volumes/data/irrigation.db` und
   `volumes/config/config.json`; bei gestopptem Container reicht `cp`.

2. Befunde auflisten:

   ```sh
   python3 tools/find-sensitive-data.py irrigation-kopie.db --config config-kopie.json --csv befunde.csv
   ```

3. Anhand der Liste festlegen, welche Werte ersetzt werden. Das
   Ersetzungsskript folgt im naechsten Schritt.

### Was gemeldet wird

| Art | Inhalt |
|---|---|
| bekannt | Spalten mit Anlagen- oder Personendaten: Zonen-, Ventil-, Sequenz- und Zeitplannamen, Loxone-Ein-/Ausgaenge, Benutzer und Passwort-Hashes, Zonennamen in der Historie, Einstellungen mit Schluesseln wie host, user, pass, key, lat/lon |
| Muster | jeder Textwert, der wie IP-Adresse, Hostname, URL (auch mit Zugangsdaten), E-Mail, Passwort/Token, Koordinate oder MAC-Adresse aussieht |
| Konfiguration | mit `--config`: Loxone-Host und -Zugangsdaten, MQTT-Broker und -Zugangsdaten, API-Key, Koordinaten |

MQTT- und Tasmota-Topics werden nicht gemeldet (Entscheidung 2026-12-08: sie
haben keine Aussagekraft); `--include-topics` nimmt sie wieder auf.

Die Ausgabe und die CSV-Datei enthalten die gefundenen Werte im Klartext:
lokal verwenden, nicht weitergeben und nicht einchecken.

## prepare-probe.py

Bereitet den Probelauf des Go-Backends vor (Schritt 9,
[UMSTELLUNG.md](../docs/UMSTELLUNG.md)): Kopie der produktiven Datenbank
ueber die SQLite-Backup-Schnittstelle (auch bei laufendem Backend
konsistent) und der Konfiguration, in der Loxone auf den Geraetesimulator
und MQTT auf den Broker des Probelaufs umgeschrieben werden, sowie dessen
`mosquitto.conf`. Mit `--bridge` empfaengt der Probe-Broker Feuchte-,
Befehls- und Sensor-Topics vom produktiven Broker; er sendet nie dorthin.

```sh
python3 tools/prepare-probe.py --db volumes/data/irrigation.db \
  --config volumes/config/config.json --out /srv/irrigation-probe --bridge
```

## compare-history.py

Vergleicht die automatischen Bewaesserungslaeufe zweier Backends ueber
dieselben Tage (produktives Node-Backend und Go-Probelauf) aus
`GET /api/history`: Paare aus Zone, Ausloeser und Startzeit (Toleranz drei
Minuten), andere Dauern, Starts nur eines Backends. Liest nur.

```sh
python3 tools/compare-history.py --node http://<host>:8030 \
  --go http://<host>:8031 --since "2026-12-10 00:00"
```

## anonymize-db.py

Ersetzt Begriffe in den Namen einer **Datenbankkopie**: `zones.name`,
`history.zone_name`, `sequences.name` und `schedules.name`. Alles andere
(Zeitplaene, Historie, Feuchtewerte, Loxone-Bezeichner) bleibt unveraendert.
Gross-/Kleinschreibung zaehlt; verbleibende Treffer in anderer Schreibweise
meldet das Skript als Hinweis.

```sh
# Probelauf: zeigt nur, wie viele Zeilen sich aendern wuerden
python3 tools/anonymize-db.py irrigation-kopie.db --replace Alt=Neu --replace Alt2=Neu2

# Schreiben (eine Transaktion, danach VACUUM, damit alte Werte nicht im
# freien Speicher der Datei bleiben)
python3 tools/anonymize-db.py irrigation-kopie.db --replace Alt=Neu --replace Alt2=Neu2 --apply

# Kontrolle
python3 tools/find-sensitive-data.py irrigation-kopie.db
```

Wichtig:

- Ohne `--apply` ist es nur ein Probelauf. Die Ausgabe beginnt dann mit
  `PROBELAUF` und endet mit „nichts geschrieben“.
- Das Backend betreibt die Datenbank im WAL-Modus. Solange ein anderes
  Programm die Datei offen hat (Backend, DB-Browser, `sqlite3`), landen
  Aenderungen nur in `irrigation-kopie.db-wal`, und die `.db`-Datei allein
  enthaelt sie nicht. Mit `--apply` stellt das Skript die Kopie deshalb auf
  das normale Journal um und bricht mit `FEHLER` ab, wenn die Datei noch
  geoeffnet ist. Danach oeffnet es die `.db`-Datei allein und meldet unter
  „Kontrolle“, ob noch ein alter Begriff enthalten ist.
- Weitergeben nur die `.db`-Datei, nachdem „Kontrolle: … keinen der alten
  Begriffe mehr“ erschienen ist.
