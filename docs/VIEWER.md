# Smart Irrigation Viewer (`cmd/viewer`)

Der Viewer ist die neue Web-GUI von Smart Irrigation. Er laeuft als eigener
Container vor dem Go-Backend, meldet Benutzer ueber Keycloak an und rendert
die Seiten serverseitig mit `templ` und HTMX nach dem Vorbild des Phylax
Syslog Viewers. Fachliche Vorgaben: [Web-GUI-Spezifikation](WEB-GUI-SPEZIFIKATION.md),
Reihenfolge: [Implementierungsplan](WEB-GUI-IMPLEMENTIERUNGSPLAN.md).

## Stand

Umgesetzt ist **Schritt 2 (Grundgeruest)**:

- Programm `cmd/viewer` mit `version` und `healthcheck`, JSON-Log auf stdout.
- Konfiguration nur ueber Umgebungsvariablen `IRRIGATION_*`; der Viewer prueft
  alle Werte beim Start und nennt jede fehlerhafte Variable im Log. Ohne
  Keycloak-Konfiguration startet er nicht (Spezifikation 11.9).
- Routen im Root und unter `IRRIGATION_BASE_PATH`; alle Links, Formulare und
  Assets werden zentral mit dem Unterpfad erzeugt. `/healthz` antwortet ohne
  Anmeldung im Root und unter dem Unterpfad, nur mit Status und Version.
- App-Shell mit den Navigationsgruppen aus 11.2 (Uebersicht, Planung,
  Einstellungen, System, Hilfe), zweiter Zeile mit den Seiten der aktuellen
  Gruppe, Benutzermenue rechts oben (Name und Rolle, Darstellung
  Hell/Dunkel/Auto, Sprache, Abmelden) und Statusleiste.
- Deutsch und Englisch von Anfang an: Sprachdateien
  `internal/viewer/i18n/locales/de.json` und `en.json` mit englischen
  Schluesseln. Auswahl: gespeicherte Wahl aus dem Benutzermenue (Cookie
  `irrigation_lang`), sonst `Accept-Language`, sonst Deutsch. Ein Test
  stellt sicher, dass beide Dateien dieselben Schluessel haben.
- Rollen `irrigation-users` und `irrigation-admins` (11.10) als Grundlage:
  Admin-Seiten (Setup, MQTT/Sensoren, Systemlogs, API-Dokumentation) sind
  fuer `irrigation-users` ausgeblendet und liefern `403`; ohne eine der
  beiden Rollen gibt es nur eine Hinweisseite.
- Eingebettete Assets (CSS, Skripte, HTMX 2.0.11, Geist-Schriften mit
  OFL-Datei), strenge Content Security Policy.
- Image `Dockerfile.viewer` (distroless, ohne Root, ohne beschreibbares
  Dateisystem); die CI baut es fuer `linux/amd64` und `linux/arm64` und prueft
  Start, Konfigurationsfehler und Healthcheck.

**Wichtig:** Die Keycloak-Anmeldung entsteht erst in Schritt 3. Bis dahin
erkennt der Viewer niemanden und gibt **keine Inhalte frei**: jede Ansicht
antwortet mit `503` und dem Hinweis "Anmeldung nicht verfuegbar" (O-16). Die
Ansichten selbst sind Platzhalter, die ihren Planschritt nennen.

Noch nicht enthalten (spaetere Schritte): Anmeldung, Sitzung und CSRF
(Schritt 3), Weiterleitung von REST und WebSocket an das Backend (4),
vollstaendiges Design (5), Fachansichten (6 bis 9), Veroeffentlichung des
Images im Release-Workflow und Compose-Profil `viewer` (10, O-17).

## Umgebungsvariablen

| Variable | Standard | Bedeutung |
|---|---|---|
| `IRRIGATION_VIEWER_LISTEN_ADDR` | `:8080` | HTTP-Adresse im Container |
| `IRRIGATION_BASE_PATH` | leer (Root) | Unterpfad hinter dem Reverse-Proxy, z. B. `/irrigation` |
| `IRRIGATION_BACKEND_URL` | `http://smart-irrigation:3000` | REST des Go-Backends aus Sicht des Containers |
| `IRRIGATION_BACKEND_WS_URL` | `ws://smart-irrigation:3001` | WebSocket des Go-Backends |
| `IRRIGATION_LOG_LEVEL` | `info` | `debug`, `info`, `warn` oder `error` |
| `IRRIGATION_SHUTDOWN_TIMEOUT` | `10s` | Zeit fuer das geordnete Beenden (1s bis 5m) |
| `IRRIGATION_OIDC_ISSUER_URL` | **Pflicht** | Realm-URL aus Browsersicht |
| `IRRIGATION_OIDC_INTERNAL_URL` | leer | derselbe Realm aus dem Container erreichbar |
| `IRRIGATION_OIDC_CLIENT_ID` | `smart-irrigation` | vertraulicher Client; seine Client-Rollen gelten |
| `IRRIGATION_OIDC_CLIENT_SECRET` | **Pflicht** | Client-Secret |
| `IRRIGATION_OIDC_CALLBACK_URL` | **Pflicht** | muss auf `<BASE_PATH>/auth/callback` enden, ohne Query und Fragment |
| `IRRIGATION_OIDC_COOKIE_SECURE` | `true` | Cookies nur ueber HTTPS |

Die Namen entsprechen den Variablen des Syslog Viewers (`BASE_PATH`,
`OIDC_*`), tragen aber wie alle Betriebsparameter des Projekts das Praefix
`IRRIGATION_` (Entscheidung O-15 in Spezifikation 11.7). Backend-URLs werden in Schritt 4 verwendet, aber schon jetzt
geprueft.

## Entwicklung

```sh
go generate ./internal/viewer/...   # templ-Dateien neu erzeugen (Ergebnis einchecken)
go test ./cmd/viewer ./internal/viewer/...
go build -o viewer ./cmd/viewer

IRRIGATION_OIDC_ISSUER_URL=https://keycloak.example.org/realms/home \
IRRIGATION_OIDC_CLIENT_SECRET=secret \
IRRIGATION_OIDC_CALLBACK_URL=http://localhost:8080/auth/callback \
IRRIGATION_OIDC_COOKIE_SECURE=false ./viewer
```

Die Handler-Tests ersetzen die Anmeldung durch eine feste Identitaet
(`auth.Authenticator`) und pruefen Shell, Rollen, Sprache und Routen im Root
und unter `/irrigation`. Eine simulierte Keycloak-Gegenstelle fuer
Entwicklung und Tests folgt mit Schritt 3, ein simuliertes Backend mit
Schritt 4.

## Aufbau

| Pfad | Inhalt |
|---|---|
| `cmd/viewer` | Startpunkt, Healthcheck, geordnetes Beenden |
| `internal/viewer/config` | Umgebungsvariablen und ihre Pruefung |
| `internal/viewer/auth` | Identitaet und GUI-Rollen; Anmeldung ab Schritt 3 |
| `internal/viewer/i18n` | Sprachdateien und Sprachauswahl |
| `internal/viewer/web` | Routen, Unterpfad, Shell-Templates, statische Dateien |

## Herkunft

Shell, CSS-Tokens, Benutzermenue, Darstellungsumschaltung und
Unterpfad-Behandlung stammen aus dem Phylax Syslog Viewer
(`github.com/Noschvie/phylax-syslog-service`, `viewer/`,
AGPL-3.0-or-later) und tragen dort einen Herkunftsvermerk. Die Geist-Schriften
stehen unter der SIL Open Font License (`static/geist-OFL.txt`), HTMX unter
0BSD (`static/HTMX-LICENSE.txt`).
