# mayergo

Überträgt den Lesefortschritt eines Komga-Benutzers nach AniList. Standardmäßig zeigt mayergo nur die vorgeschlagenen Änderungen. Komga wird ausschließlich gelesen.

## Einrichtung

```sh
cp config.example.json config.json
mkdir -m 700 secrets
```

1. Im Komga-Profil des lesenden Benutzers unter **API Keys** einen Schlüssel erstellen und als reinen Text in `secrets/komga` speichern.
2. Unter [AniList Developer](https://anilist.co/settings/developer) einen OAuth-Client mit Redirect-URL `https://anilist.co/api/v2/oauth/pin` registrieren. `https://anilist.co/api/v2/oauth/authorize?client_id=CLIENT_ID&response_type=token` mit der eigenen Client-ID öffnen, Zugriff erlauben und das Access-Token ohne `Bearer` in `secrets/anilist` speichern. Siehe [OAuth-Anleitung](https://docs.anilist.co/guide/auth/). Bei Ablauf erneut autorisieren. Zum Schlüsselwechsel neue Datei einrichten, Container neu erstellen und alten Schlüssel widerrufen. Beide Dateien müssen für die Container-UID 65532 lesbar sein.
3. `anilist_user_id` ist die numerische Konto-ID, abrufbar über die GraphQL-Abfrage `query { User(name: "DEIN_NAME") { id } }` an `https://graphql.anilist.co`. Vor jedem Lauf prüft mayergo das angemeldete Konto.
4. `komga_url` inklusive eventuellem Pfadpräfix setzen. `http://komga:25600` funktioniert bei gemeinsamem Netzwerk mit dem Dienst `komga`. Bei getrennten Compose-Projekten beide Dienste an dasselbe externe Netzwerk anschließen oder eine erreichbare HTTPS-Adresse verwenden. `localhost` bezeichnet den Container selbst. Es sind keine eingehenden Ports nötig.
5. Unter `series` nur geprüfte Serien aufnehmen. `komga_id` steht in der URL der Komga-Serienseite. In den Serienmetadaten muss ein Link mit Label `anilist` auf `https://anilist.co/manga/123/Titel` stehen. Die Zahl ist die Manga-ID. Ein zusätzliches `anilist_id` in der Konfiguration dient nur zur Gegenprüfung. Fehlende, widersprüchliche oder doppelt zugeordnete Ziele führen zu Serienfehlern.

## Vorschau und Betrieb

```sh
docker compose config
docker compose build
docker compose run --rm mayergo sync
```

Zunächst bei einer bekannten Serie `old`, `new`, Manga-ID und Einheit vergleichen. Ein Komga-Buch muss genau einem Kapitel (`chapter` → `progress`) oder Band (`volume` → `progressVolumes`) mit identischer Nummerierung entsprechen. Sammelausgaben auslassen. Nur vollständig gelesene Bücher ab der nächsten Nummer zählen lückenlos. Doppelte, fehlende oder nicht ganzzahlige Metadatennummern sperren die Serie. Zurücksetzen in Komga senkt den AniList-Stand nicht.

```sh
docker compose run --rm mayergo sync --apply
```

Beide Fortschrittsfelder in AniList prüfen. Bei unveränderten Daten sollte die Wiederholung `changed=0` melden. Nur `CURRENT` wird aktualisiert. `create_missing: true` erlaubt bei positivem Fortschritt neue `CURRENT`-Einträge. Der Status wird beim letzten Buch nicht automatisch geändert.

`docker compose up -d` startet die wiederkehrende Vorschau. Für Schreibbetrieb `command: ["serve", "--apply"]` beim Dienst ergänzen und neu erstellen. `serve` läuft sofort und wartet nach jedem Lauf `interval` (z. B. `30m`). Nur eine Instanz je Konto betreiben: Zwischen erneuter Abfrage und Schreiben sind externe Änderungen möglich. `sync` meldet Fehler über einen Exitcode ungleich null.

## Lokal

Mit Go ab 1.26: `go test -race ./...`, `go vet ./...`. Für `go run ./cmd/mayergo sync --config config.json` die Dateipfade über `KOMGA_API_KEY_FILE` und `ANILIST_TOKEN_FILE` setzen.
