# Smart Irrigation Viewer (`cmd/viewer`)

Der Viewer ist die neue Web-GUI von Smart Irrigation. Er laeuft als eigener
Container vor dem Go-Backend, meldet Benutzer ueber Keycloak an und rendert
die Seiten serverseitig mit `templ` und HTMX nach dem Vorbild des Phylax
Syslog Viewers. Fachliche Vorgaben: [Web-GUI-Spezifikation](WEB-GUI-SPEZIFIKATION.md),
Reihenfolge: [Implementierungsplan](WEB-GUI-IMPLEMENTIERUNGSPLAN.md).

## Stand

Umgesetzt sind **Schritt 2 (Grundgeruest), Schritt 3 (Keycloak-Anmeldung,
Sitzungen und Rollen) sowie die geschuetzte REST-Weiterleitung aus Schritt 4**:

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
- REST-Aufrufe unter `/api/` werden nur nach Anmeldung, Rollenpruefung pro
  Methode und Pfad sowie CSRF-Pruefung fuer Schreibzugriffe weitergeleitet.
  Die Positivliste entspricht GUI-Core 7.2; nicht freigegebene Methoden und
  Pfade erreichen das Backend nicht. Fuer angemeldete Schreibzugriffe muss
  der Browser den Sitzungs-CSRF-Wert als `X-CSRF-Token` mitsenden.
  Sitzungs-Cookies, Authorization- und CSRF-Header werden nicht ans Backend
  weitergereicht; Backend-`Set-Cookie`-Header werden nicht an den Browser
  ausgegeben.
- Keycloak Authorization-Code-Flow mit vertraulichem Client, `state`,
  `nonce`, PKCE, Signatur-/Issuer-/Audience-Pruefung und Client-Rollen aus
  `resource_access`. Ohne Sitzung werden geschuetzte Seiten zur Anmeldung
  umgeleitet; Konten ohne GUI-Rolle sehen keinen fachlichen Inhalt.
- Opaque `HttpOnly`, `SameSite=Lax` Sitzungscookies (bei HTTPS `Secure`) und
  ausschliesslich serverseitig gehaltene Tokens. Sitzungen laufen unabhaengig
  von Aktivitaet nach 48 Stunden ab; Access-Tokens werden bei Bedarf
  serverseitig erneuert, fehlgeschlagene Erneuerung beendet die Sitzung.
  Abmelden loescht die lokale Sitzung und leitet zum Keycloak-End-Session-
  Endpunkt zurueck. Logout und authentifizierter Sprachwechsel pruefen CSRF.
- OIDC Discovery wird beim Start geprueft. `IRRIGATION_OIDC_INTERNAL_URL`
  kann fuer Discovery, Token-Austausch und JWKS-Zugriff auf dieselbe Realm-URL
  im Container umschreiben; der externe Issuer bleibt fuer die Tokenpruefung
  massgeblich.
- Eingebettete Assets (CSS, Skripte, HTMX 2.0.11, Geist-Schriften mit
  OFL-Datei), strenge Content Security Policy.
- Image `Dockerfile.viewer` (distroless, ohne Root, ohne beschreibbares
  Dateisystem); die CI baut es fuer `linux/amd64` und `linux/arm64` und prueft
  Start, Konfigurationsfehler und Healthcheck.

Die Ansichten selbst sind weiterhin Platzhalter, die ihren Planschritt
nennen. Es gibt noch keine fachlichen GUI-Aufrufe; die geschuetzte REST-Route
kann fuer Integrationstests und die folgenden Oberflaechen verwendet werden.

Noch nicht enthalten: WebSocket-Weiterleitung und -Sitzungsbindung (Schritt 4),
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
`IRRIGATION_` (Entscheidung O-15 in Spezifikation 11.7). Die REST-Backend-URL
muss eine Basis-URL ohne Zugangsdaten, Pfad, Query oder Fragment sein.

## Anmeldung und Sitzungen

Ablauf (Schritt 3, vom Product Owner am 2026-12-09 bestaetigte Festlegungen O-18 bis O-22 in
[Spezifikation 11.7](WEB-GUI-SPEZIFIKATION.md#117-festgelegte-und-offene-entscheidungen)):

1. Ein Aufruf ohne Sitzung wird nach `BASE_PATH/auth/login?return=<Seite>`
   umgeleitet, von dort zu Keycloak (Authorization Code mit `state`, `nonce`
   und PKCE S256). HTMX-Navigation erhaelt stattdessen `401` mit
   `HX-Redirect`, damit die Anmeldung als ganze Seite laedt.
2. Keycloak leitet zurueck auf `BASE_PATH/auth/callback`. Der Viewer prueft
   `state` (auch gegen ein kurzlebiges Cookie des Browsers), tauscht den Code
   mit dem Client-Secret, prueft Signatur, Issuer, Audience und `nonce` des
   ID-Tokens und legt erst dann die Sitzung an. Danach geht es zurueck zur
   urspruenglichen Seite (nur lokale Pfade, sonst Startseite).
3. Bei jedem Seitenaufruf sucht der Viewer die Sitzung. Laeuft das
   Access-Token in weniger als 30 Sekunden ab, erneuert er es per
   Refresh-Token und uebernimmt die Rollen aus dem neuen ID-Token.
   Scheitert die Erneuerung, ist die Sitzung beendet.
4. Abmelden (`POST BASE_PATH/auth/logout` mit CSRF-Token) loescht die
   Sitzung und leitet ueber den `end_session_endpoint` von Keycloak auf die
   Startseite zurueck.

Festlegungen im Ueberblick:

| Punkt | Festlegung | Folge im Betrieb |
|---|---|---|
| Ablage (O-18) | Sitzungen und Tokens nur im Speicher; Cookie `irrigation_session` enthaelt eine Zufallskennung (`HttpOnly`, `SameSite=Lax`, `Secure` bei HTTPS, Pfad `BASE_PATH/`) | Neustart oder Update des Containers verlangt erneute Anmeldung; mit bestehender Keycloak-Sitzung geschieht das ohne Passworteingabe |
| Dauer | hoechstens 48 Stunden ab Anmeldung, unabhaengig von Aktivitaet | danach Weiterleitung zur Anmeldung, auch am Wall-Panel |
| Rollen (O-19) | nur Client-Rollen `resource_access.<CLIENT_ID>.roles` aus dem ID-Token; Scopes `openid profile` | Mapper fuer Client-Rollen braucht *Add to ID token*; Rollenaenderung wirkt mit der naechsten Erneuerung |
| Erneuerung (O-20) | 30 Sekunden vor Ablauf des Access-Tokens, beim naechsten Seitenaufruf; ohne Refresh-Token oder neues ID-Token endet die Sitzung | Keycloak darf die Sitzung nicht frueher beenden (siehe unten) |
| Anmeldeversuch (O-20) | gilt 10 Minuten; hoechstens 1024 gleichzeitig offen | danach Fehlerseite mit "Erneut anmelden" |
| Fehlerseite (O-21) | `BASE_PATH/auth/error`, Status `401`, Deutsch/Englisch | keine Details im Browser; Keycloak-Fehler stehen im Keycloak-Log |
| CSRF (O-22) | Token je Sitzung, Pflicht fuer Abmelden und fuer den Sprachwechsel angemeldeter Benutzer | spaetere Schreibaktionen (Schritt 4 ff.) verwenden dasselbe Token |
| CSP (O-22) | `form-action 'self'` plus Ursprung des `end_session_endpoint` | Browser lassen die Abmelde-Weiterleitung zu Keycloak zu |

Keycloak-Client einrichten (Realm aus `IRRIGATION_OIDC_ISSUER_URL`):

- *Client authentication* an (vertraulicher Client), Standard-Flow an,
  Client-ID = `IRRIGATION_OIDC_CLIENT_ID` (Standard `smart-irrigation`).
- *Valid redirect URIs*: `https://<host><BASE_PATH>/auth/callback`;
  *Valid post logout redirect URIs*: `https://<host><BASE_PATH>/`;
  *Web origins*: `https://<host>`.
- Client-Rollen `irrigation-users` und `irrigation-admins` anlegen und
  vergeben; im Client-Scope `roles` beim Mapper *client roles* die Option
  *Add to ID token* einschalten.
- *SSO Session Idle* und *SSO Session Max* (Realm oder Client) auf mindestens
  48 Stunden setzen, sonst endet die Sitzung mit der ersten gescheiterten
  Erneuerung frueher.
- Ist Keycloak aus dem Container unter einer anderen Adresse erreichbar als
  aus dem Browser, `IRRIGATION_OIDC_INTERNAL_URL` setzen: Discovery,
  Token-Austausch und Schluesselabruf gehen dann dorthin, geprueft wird
  weiterhin gegen den externen Issuer.

Noch offen fuer Schritt 4: offene WebSocket-Verbindungen beim Sitzungsende
schliessen (bisher gibt es keine) und REST/WebSocket ueber dieselbe Sitzung
schuetzen.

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
und unter `/irrigation`. Die OIDC-Tests verwenden eine simulierte
Keycloak-Gegenstelle; ein simuliertes Backend folgt mit Schritt 4.

## Aufbau

| Pfad | Inhalt |
|---|---|
| `cmd/viewer` | Startpunkt, Healthcheck, geordnetes Beenden |
| `internal/viewer/config` | Umgebungsvariablen und ihre Pruefung |
| `internal/viewer/auth` | OIDC Authorization-Code-Flow, serverseitige Sitzungen, CSRF, Identitaet und GUI-Rollen |
| `internal/viewer/i18n` | Sprachdateien und Sprachauswahl |
| `internal/viewer/web` | Routen, Unterpfad, Shell-Templates, statische Dateien |

## Herkunft

Shell, CSS-Tokens, Benutzermenue, Darstellungsumschaltung und
Unterpfad-Behandlung stammen aus dem Phylax Syslog Viewer
(`github.com/Noschvie/phylax-syslog-service`, `viewer/`,
AGPL-3.0-or-later) und tragen dort einen Herkunftsvermerk. Die Geist-Schriften
stehen unter der SIL Open Font License (`static/geist-OFL.txt`), HTMX unter
0BSD (`static/HTMX-LICENSE.txt`).
