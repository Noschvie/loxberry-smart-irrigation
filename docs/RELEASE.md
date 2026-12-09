# Release und Wartung

Arbeitszweig ist `development`; `main` erhaelt nur Releases (E-13). Images
entstehen nur in GitHub Actions und erst nach bestandenen
API-Konformitaetstests.

## Images (`.github/workflows/release.yml`)

| Ausloeser | Images in `ghcr.io/noschvie/loxberry-smart-irrigation` |
|---|---|
| Push auf `development` | `edge`, `sha-<commit>`, `development` |
| manueller Lauf mit `version` = `vYYYY.MM.DD` (z. B. `v2026.12.09`) | `vYYYY.MM.DD`, `latest`; dazu Tag `vYYYY.MM.DD`, `main` per Fast-Forward auf den Stand, GitHub-Release mit generierten Notizen |
| woechentlich (Montag) oder manueller Lauf ohne `version` | Neubau von `edge` und des neuesten Release-Tags (gleicher Tag, neuer Digest) |
| Pull Request, der `release.yml` oder `Dockerfile` aendert | Probelauf ohne Push |

Jeder Lauf fuehrt zuerst `conformance.yml` (Go-Pruefungen und
API-Konformitaetstests) fuer den zu bauenden Stand aus. Danach wird das Image
fuer `linux/amd64` und `linux/arm64` gebaut, gepusht und geprueft.

Das Image enthaelt das Go-Backend (`cmd/irrigationd`,
[GO-BACKEND.md](GO-BACKEND.md)) aus dem `Dockerfile`. Node-Images werden von
GitHub nicht mehr veroeffentlicht (festgelegt 2026-12-08): das eingefrorene
Node-Backend entsteht ausserhalb dieses Repositorys und wird hier nur aus
`Dockerfile.node` als Referenz der API-Konformitaetstests gebaut. Release-Tags
aus der Zeit vor dem Go-Backend werden beim woechentlichen Lauf nicht neu
gebaut. Bis zum Abschluss der Portierung (Plan 4) ist das Go-Image nicht fuer
den Betrieb gedacht; `edge` und ein Release `vYYYY.MM.DD` zeigen den jeweiligen
Stand der Portierung.

Geprueft wird jedes gepushte Image: beide Architekturen im Manifest, Version,
Benutzer-ID 10001 und ein Start mit read-only Root-Dateisystem und leerem
Volume, nach dem `GET /api/health` antwortet.

Release erstellen: vorher in `CHANGELOG.md` den Abschnitt `[Unreleased]` in
`[vYYYY.MM.DD] - YYYY-MM-DD` umbenennen (ueber einen Pull Request nach
`development`, darueber einen neuen leeren `[Unreleased]`), dann Actions →
Release → Run workflow, Branch `development`, Version eintragen. Der Lauf
bricht vor dem Bauen ab, wenn die Version kein gueltiges Datum im Format
`vYYYY.MM.DD` oder `vYYYY.MM.DD.N` ist, der Tag schon existiert oder `main`
kein Vorgaenger von `development` ist. `main` wird nie per Force-Push
geaendert.

## Versionsschema

Wie in `phylax-syslog-service` sind Versionen Daten (festgelegt 2026-12-09,
loest das geplante SemVer `v4.0.0` ab):

| Fall | Version | Beispiel |
|---|---|---|
| erstes Release eines Tages | `vYYYY.MM.DD` | `v2026.12.09` |
| weiteres Release am selben Tag | `vYYYY.MM.DD.N`, N ab 1 | `v2026.12.09.1`, `v2026.12.09.2` |

- Git-Tag, Image-Tag, GitHub-Release, `org.opencontainers.image.version` und
  die Ausgabe von `irrigationd version` (per `-ldflags -X main.version`)
  tragen dieselbe Zeichenkette mit `v`. Ausserhalb von Releases meldet das
  Binary `edge-<commit>`, `pr-<commit>` oder lokal `dev`.
- Das Datum ist das Datum des Releases (UTC des Workflow-Laufs genuegt; der
  Workflow prueft nur, dass es ein gueltiges Kalenderdatum ist).
- Die Versionen sind kein SemVer (fuehrende Nullen, optional vierter Teil).
  Nichts im Repository wertet sie als SemVer aus: der Workflow prueft sie mit
  einem eigenen Ausdruck, das neueste Release findet
  `git tag --sort=-v:refname`, das Datum, Tagesfolge und zweistellige
  Folgenummern richtig ordnet (`v2026.12.09.10` nach `v2026.12.09.2`).
  Docker-Tags erlauben die Zeichen ohne Einschraenkung; `docker/metadata-action`
  mit `type=semver` wuerde sie ablehnen und wird hier nicht verwendet.
- Die Image-Tags behalten das `v` (`:v2026.12.09`), wie bisher fuer
  Releases dieses Repositorys vorgesehen; `phylax-syslog-service` taggt
  seine Images ohne `v` (`:2026.12.09`).
- Das eingefrorene Node-Backend behaelt seine Version 3.0.0 in
  `package.json`.

## Wartung

- `.github/dependabot.yml`: woechentlich Go-Module, Actions und Basis-Images
  (`Dockerfile`, `Dockerfile.node`, `test/devicesim/Dockerfile`), monatlich Mosquitto der
  Testumgebung und die Python-Pakete der OpenAPI-Pruefung. Alle Pull Requests
  gehen nach `development`. npm ist ausgenommen, solange das Node-Backend
  eingefroren ist.
- `.github/workflows/maintenance.yml` (Montag): prueft, dass `go.mod` und das
  golang-Build-Image dieselbe, aktuelle Go-Minor-Version nutzen, und fuehrt
  `govulncheck` aus. Ein fehlgeschlagener Lauf ist die Benachrichtigung.

## Abgeloeste Workflows

`docker-publish.yml` (Images ohne Tests) und `ci.yml` (Jest-Tests des
eingefrorenen Node-Backends, dauerhaft rot) sind entfernt. Pruefungen fuer
Pull Requests laufen ueber `conformance.yml`.
