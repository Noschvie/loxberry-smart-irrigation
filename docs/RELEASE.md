# Release und Wartung

Arbeitszweig ist `development`; `main` erhaelt nur Releases (E-13). Images
entstehen nur in GitHub Actions und erst nach bestandenen
API-Konformitaetstests.

## Images (`.github/workflows/release.yml`)

| Ausloeser | Images in `ghcr.io/noschvie/smart-irrigation-service` |
|---|---|
| Push auf `development` | `edge`, `sha-<commit>`, `development` |
| manueller Lauf mit `version` = `vX.Y.Z` | `vX.Y.Z`, `latest`; dazu Tag `vX.Y.Z`, `main` per Fast-Forward auf den Stand, GitHub-Release mit generierten Notizen |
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
den Betrieb gedacht; `edge` und ein Release `vX.Y.Z` zeigen den jeweiligen
Stand der Portierung.

Geprueft wird jedes gepushte Image: beide Architekturen im Manifest, Version,
Benutzer-ID 10001 und ein Start mit read-only Root-Dateisystem und leerem
Volume, nach dem `GET /api/health` antwortet.

Release erstellen: Actions → Release → Run workflow, Branch `development`,
Version `vX.Y.Z` eintragen. Der Lauf bricht vor dem Bauen ab, wenn die Version
nicht `vX.Y.Z` lautet, der Tag schon existiert oder `main` kein Vorgaenger von
`development` ist. `main` wird nie per Force-Push geaendert.

## Image-Name

Seit der Umbenennung des Repositorys in `smart-irrigation-service`
(2026-12-09) heisst das Image `ghcr.io/noschvie/smart-irrigation-service`.
GitHub benennt Container-Pakete beim Umbenennen nicht mit um: das alte Paket
`ghcr.io/noschvie/loxberry-smart-irrigation` bleibt mit seinen bisherigen
Images bestehen, erhaelt aber keine neuen mehr und kann nach der Umstellung
aller Installationen geloescht werden. Das neue Paket entsteht beim ersten
Push des Workflows; seine Sichtbarkeit (oeffentlich/privat) und die
Verknuepfung mit dem Repository sind danach in den Paket-Einstellungen zu
pruefen.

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
