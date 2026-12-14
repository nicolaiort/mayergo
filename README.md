# mayergo

Überträgt den Lesefortschritt eines Komga-Benutzers nach AniList. Standardmäßig zeigt mayergo nur die vorgeschlagenen Änderungen. Komga wird ausschließlich gelesen.

## Einrichtung

```sh
cp config.example.json config.json
mkdir -m 700 secrets
```

1. Im Komga-Profil des lesenden Benutzers unter **API Keys** einen Schlüssel erstellen und als reinen Text in `secrets/komga` speichern.
2. Unter [AniList Developer](https://anilist.co/settings/developer) einen OAuth-Client mit Redirect-URL `http://localhost:8080/oauth/callback` registrieren. `ANILIST_CLIENT_ID=123` mit der eigenen Client-ID in `.env` eintragen. Das Client-Secret als reinen Text in `secrets/anilist_client` speichern. Beide Secret-Dateien müssen für die Container-UID 65532 lesbar sein. Bei Umstieg von der Token-Datei den bisherigen Redirect ändern.
3. `anilist_user_id` ist die numerische Konto-ID, abrufbar über die GraphQL-Abfrage `query { User(name: "DEIN_NAME") { id } }` an `https://graphql.anilist.co`. Vor jedem Lauf prüft mayergo das angemeldete Konto.
4. `komga_url` inklusive eventuellem Pfadpräfix setzen. `http://komga:25600` funktioniert bei gemeinsamem Netzwerk mit dem Dienst `komga`. Bei getrennten Compose-Projekten beide Dienste an dasselbe externe Netzwerk anschließen oder eine erreichbare HTTPS-Adresse verwenden. `localhost` bezeichnet im Container den Container selbst.
5. Unter `series` nur geprüfte Serien aufnehmen. `komga_id` steht in der URL der Komga-Serienseite. In den Serienmetadaten muss ein Link mit Label `anilist` auf `https://anilist.co/manga/123/Titel` stehen. Die Zahl ist die Manga-ID. Ein zusätzliches `anilist_id` in der Konfiguration dient nur zur Gegenprüfung. Fehlende, widersprüchliche oder doppelt zugeordnete Ziele führen zu Serienfehlern.

## Vorschau und Betrieb

```sh
docker compose config
docker compose build
docker compose up -d
```

[Dashboard öffnen](http://localhost:8080) und mit AniList anmelden. Nur das konfigurierte Konto erhält Zugriff. Der erste Lauf startet nach der Anmeldung. Der Verlauf zeigt die letzten 20 von 100 gespeicherten Läufen. Das Dashboard aktualisiert sich automatisch. Hinter einem Reverse Proxy `PUBLIC_URL=https://mayergo.example.org` in `.env` setzen, den Host-Header weiterreichen und bei AniList exakt diese Basis-URL mit `/oauth/callback` registrieren.

Die Sitzung endet nach 12 Stunden, bei Neustart, erneuter Anmeldung oder Abmeldung. Hintergrundläufe verwenden das gespeicherte Token weiter. Bei Ablauf neu anmelden, zum Entziehen des Zugriffs die App bei AniList widerrufen. Das Volume `data` enthält je Konto die SQLite-Datenbank und separat das Access-Token als Datei mit Modus `0600`. Volume und Sicherungen vertraulich behandeln.

### Inkrementeller Abgleich

Jeder Lauf prüft das Konto, die Komga-Serienlinks, Lesezähler und Änderungszeiten. Unveränderte Serien benötigen keine Buchseiten oder AniList-Detailabfragen. Fehler werden erneut geprüft. Bei fehlenden Zählern oder Zeitstempeln, Wechsel zwischen Vorschau und Schreibmodus oder nach 24 Stunden wird vollständig geprüft. Änderungen nur auf AniList oder mit identischen Komga-Zählern können bis dahin unbemerkt bleiben. Für einen sofortigen Vollabgleich `sync --full` verwenden.

Zunächst bei einer bekannten Serie `old`, `new`, Manga-ID und Einheit vergleichen. Ein Komga-Buch muss genau einem Kapitel (`chapter` → `progress`) oder Band (`volume` → `progressVolumes`) mit identischer Nummerierung entsprechen. Sammelausgaben auslassen. Nur vollständig gelesene Bücher ab der nächsten Nummer zählen lückenlos. Doppelte, fehlende oder nicht ganzzahlige Metadatennummern sperren die Serie. Zurücksetzen in Komga senkt den AniList-Stand nicht.

```sh
docker compose stop mayergo
docker compose run --rm mayergo sync --apply
```

Beide Fortschrittsfelder in AniList prüfen. Bei unveränderten Daten sollte die Wiederholung `changed=0` melden. Nur `CURRENT` wird aktualisiert. `create_missing: true` erlaubt bei positivem Fortschritt neue `CURRENT`-Einträge. Der Status wird beim letzten Buch nicht automatisch geändert.

`docker compose up -d` startet die wiederkehrende Vorschau. Für Schreibbetrieb `command: ["serve", "--apply"]` beim Dienst ergänzen und neu erstellen. `serve` läuft sofort und wartet nach jedem Lauf `interval` (z. B. `30m`). Nur eine Instanz je Konto betreiben: Zwischen erneuter Abfrage und Schreiben sind externe Änderungen möglich. `sync` meldet Fehler über einen Exitcode ungleich null.

## Lokal

Mit Go ab 1.26: `go test -race ./...`, `go vet ./...`. Für `go run ./cmd/mayergo serve` die Variablen `KOMGA_API_KEY_FILE`, `ANILIST_CLIENT_SECRET_FILE`, `ANILIST_CLIENT_ID` und `PUBLIC_URL` exportieren. `LISTEN_ADDR` ist lokal standardmäßig `127.0.0.1:8080`. Mit gesetztem `ANILIST_TOKEN_FILE` läuft mayergo im bisherigen Modus ohne Webserver.
