# Release und Wartung

Arbeitszweig ist `development`; `main` erhaelt nur Releases (E-13). Images
entstehen nur in GitHub Actions und erst nach bestandenen
API-Konformitaetstests.

## Images (`.github/workflows/release.yml`)

| Ausloeser | Images in `ghcr.io/noschvie/loxberry-smart-irrigation` |
|---|---|
| Push auf `development` | `edge`, `sha-<commit>`, `development` |
| manueller Lauf mit `version` = `vX.Y.Z` | `vX.Y.Z`, `latest`; dazu Tag `vX.Y.Z`, `main` per Fast-Forward auf den Stand, GitHub-Release mit generierten Notizen |
| woechentlich (Montag) oder manueller Lauf ohne `version` | Neubau von `edge` und des neuesten Release-Tags (gleicher Tag, neuer Digest) |
| Pull Request, der `release.yml`, `Dockerfile` oder `Dockerfile.irrigationd` aendert | Probelauf ohne Push |

Jeder Lauf fuehrt zuerst `conformance.yml` (Go-Pruefungen und
API-Konformitaetstests) fuer den zu bauenden Stand aus. Danach wird das Image
fuer `linux/amd64` und `linux/arm64` gebaut, gepusht und geprueft (beide
Architekturen im Manifest, `GET /api/health` antwortet).

Das Go-Backend (`cmd/irrigationd`, [GO-BACKEND.md](GO-BACKEND.md)) entsteht
im selben Lauf aus `Dockerfile.irrigationd` als eigenes Image
`ghcr.io/noschvie/irrigationd`, bis zur Umstellung (Plan 5.9) nur aus
`development` (`edge`, `sha-<commit>`, `development`) und als Probelauf in
Pull Requests, nicht bei Releases und Neubauten von Release-Tags. Geprueft
werden beide Architekturen, Version, Benutzer-ID 10001 und ein Start mit
read-only Root-Dateisystem und leerem Volume.

Release erstellen: Actions → Release → Run workflow, Branch `development`,
Version `vX.Y.Z` eintragen. Der Lauf bricht vor dem Bauen ab, wenn die Version
nicht `vX.Y.Z` lautet, der Tag schon existiert oder `main` kein Vorgaenger von
`development` ist. `main` wird nie per Force-Push geaendert.

## Wartung

- `.github/dependabot.yml`: woechentlich Go-Module, Actions und Basis-Images
  (`Dockerfile`, `Dockerfile.irrigationd`, `test/devicesim/Dockerfile`), monatlich Mosquitto der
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
