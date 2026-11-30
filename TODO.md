# Prompt: Moodle-Lernplattform mit MCP (Go + Fiber + SQLite)

## Rolle und Ziel

Du bist ein erfahrener Go-Entwickler. Baue eine kleine, lokal selbst gehostete Webanwendung in **Go** mit **Fiber** als Web-Framework und **SQLite** als Datenbank. Zweck der Anwendung ist eine optimale **Klausurvorbereitung**: Inhalte aus Moodle werden gesammelt, im Original gespeichert, pro Fach strukturiert und über eine **MCP-Schnittstelle** für KI-Agenten zugänglich gemacht. Agenten sollen den Stoff didaktisch aufbereiten, mich interaktiv abfragen und gemeinsam mit mir lernen können.

## Moodle-Library (Platzhalter)

```go
// TODO: Eigene Moodle-Library wird hier vom Nutzer selbst eingebunden.
// Sie stellt die Verbindung zu Moodle her und liefert Kurse, Module,
// Dateien und Metadaten. Bitte NICHT selbst implementieren.

https://github.com/OfflineBot/nicht-libs

hier die moodle library ist relevant!
```

- Definiere ein klares Go-Interface (z. B. `MoodleSource`), gegen das die Anwendung programmiert ist, damit ich meine Library später nur noch anschließen muss.
- Liefere eine Mock-Implementierung mit Beispieldaten für Entwicklung und Tests.

## Datenhaltung

- **Originaldaten**: Alle von Moodle gezogenen Dateien und Inhalte werden unverändert gespeichert (Dateien im Dateisystem, Metadaten und Pfade in SQLite).
- **Aufbereitete Daten**: Getrennt von den Originalen gespeichert, versioniert, mit Angabe der Quelle (welches Original, welcher Agent, wann).
- Synchronisation erneut ausführbar, ohne Duplikate (z. B. über Hashes).

## Automatischer Sync

- Ein Scheduler im Hintergrund ruft regelmäßig die Moodle-Library auf und lädt neue oder geänderte Daten.
- Das Intervall ist frei einstellbar (Konfiguration und Frontend), Standard: alle 30 Minuten.
- Manueller Sync bleibt zusätzlich möglich; parallele Sync-Läufe werden verhindert.
- Wird ein Element in Moodle geändert, wird die alte Version ersetzt; wird es entfernt, wird es auch lokal **endgültig gelöscht**. Kein Archiv, keine Versionshistorie der Originale.
- Davon abgeleitete, automatisch extrahierte Inhalte werden beim nächsten Aufbereiten neu erzeugt bzw. mit entfernt.

## Textextraktion

- Teil der Aufbereitung: Aus Originaldateien (z. B. PDF, Folien, Office-Dokumente) wird durchsuchbarer Text extrahiert und als aufbereiteter Inhalt gespeichert.
- Die Originaldatei bleibt unverändert erhalten.

## Bereiche pro Modul

Jedes Modul ist in klar getrennte Bereiche gegliedert. Alle Bereiche sind über Frontend, REST-API und MCP erreichbar.

1. **Original**: Die unveränderten Moodle-Daten. Wird nur vom Sync geschrieben, niemals von Agenten oder manuell verändert.
2. **Übungsaufgaben**: Aus den Originalen extrahierte Probe- und Übungsaufgaben, jeweils mit Verweis auf die Quelldatei.
3. **Übungsklausuren**: Aus den Originalen extrahierte Probe- und Übungsklausuren, getrennt von den Übungsaufgaben.
4. **KI-Bereich** (optional): Von Agenten erstellte Themenübersicht und Zusammenfassungen pro Thema, jeweils mit Quellenverweisen auf die Originale. Dient Agenten als Einstieg und Inhaltsverzeichnis. Inhalte sind als KI-generiert gekennzeichnet und jederzeit neu erzeugbar.
5. **Eigene Inhalte**: Von mir selbst hinzugefügt, wird vom Sync nie verändert. Unterteilt in:
   - **Hinweise vom Prof**: Was sicher drankommt, was nicht drankommt, Schwerpunkte. Agenten sollen das bei der Aufbereitung und beim Abfragen vorrangig berücksichtigen.
   - **Altklausuren**: Eigene Uploads (z. B. PDF, Fotos), inklusive Textextraktion.
   - **Notizen**: Freie Randnotizen in Markdown.
   - **E-Mails**: Relevante E-Mails, als Text eingefügt oder als Datei hochgeladen.

Klausurtermine werden bewusst nicht erfasst.

**Modularität der Bereiche**: Die fünf Bereiche sind vorerst fest definiert, aber modular umgesetzt. Jeder Bereich folgt derselben Schnittstelle (z. B. ein gemeinsames Go-Interface plus zentrale Registrierung), sodass ein neuer Bereich später mit wenig Aufwand ergänzt werden kann, ohne Frontend, REST-API oder MCP grundlegend umzubauen. Keine generische Plugin-Architektur auf Vorrat: nur so viel Abstraktion, wie für saubere Erweiterbarkeit nötig ist.

## Fach-Module

- Jedes Moodle-Fach bzw. jeder Kurs bekommt ein eigenes **Modul** in der Anwendung.
- Jedes Modul enthält eine bearbeitbare **Markdown-Beschreibung**, u. a. mit:
  - Aufbau und Format der Klausur (Dauer, Aufgabentypen, Hilfsmittel, Gewichtung)
  - Prüfungsrelevante Themen und Schwerpunkte
  - Eigene Notizen und Hinweise
- Bearbeitung möglich über **Browser** (Markdown-Editor mit Vorschau), **REST-API** und **MCP**.
- Zuordnung aller Originaldateien und aufbereiteten Inhalte zum jeweiligen Modul.

## MCP-Schnittstelle

Stelle einen MCP-Server bereit (z. B. per HTTP/SSE bzw. Streamable HTTP), der Agenten Folgendes ermöglicht:

- **Lesen**: Module auflisten, Modulbeschreibungen lesen, Originaldateien und deren extrahierten Text abrufen, aufbereitete Inhalte lesen, Volltextsuche.
- **Aufbereiten**: Neue aufbereitete Inhalte anlegen (z. B. Zusammenfassungen, Karteikarten, Übungsfragen, Lernpfade), ohne Originale zu verändern.
- **Modulbeschreibung bearbeiten**: Markdown-Beschreibung eines Moduls aktualisieren.
- **Interaktives Lernen**: Agenten können Übungsfragen und Quizze als aufbereitete Inhalte speichern und im Gespräch mit mir nutzen. Ein Tracking des Lernfortschritts ist bewusst NICHT Teil dieser Version; die Architektur soll es aber erlauben, das später als optionales Zusatzmodul zu ergänzen.
- Berechtigungen trennen: Lese-Token und Schreib-Token.

## REST-API

- Ergänzend zu MCP eine schlanke REST-API für dieselben Funktionen (Module, Beschreibungen, Dateien, aufbereitete Inhalte, Sync anstoßen).

## Sicherheit

- Keine Benutzerverwaltung, da lokal selbst gehostet.
- Alle API- und MCP-Endpunkte sind über **selbst definierbare API-Tokens** geschützt (Bearer-Token), konfigurierbar per Konfigurationsdatei oder Umgebungsvariable.
- Getrennte Tokens für Lesen und Schreiben.
- Tokens nur gehasht vergleichen (konstante Zeit), Rate-Limiting, sinnvolle Eingabevalidierung, Schutz vor Path Traversal bei Dateizugriffen.
- Frontend ebenfalls über Token oder einfaches Passwort geschützt.
- Standardmäßig nur an `127.0.0.1` binden.

## Frontend

- Kleines, schlichtes Web-Frontend (serverseitig gerendert mit Fiber-Templates, optional etwas htmx).
- Übersicht aller Module mit Anzahl der Dateien und aufbereiteten Inhalte.
- Detailansicht pro Modul: Beschreibung, Originaldateien, aufbereitete Inhalte.
- Markdown-Editor für Modulbeschreibungen.
- Button zum manuellen Anstoßen der Moodle-Synchronisation und Anzeige des letzten Sync-Status.

## Technische Anforderungen

- Saubere Projektstruktur (z. B. `cmd/`, `internal/`, `web/`), Konfiguration über Datei und Umgebungsvariablen.
- Datenbank-Migrationen für SQLite.
- Strukturiertes Logging.
- Tests für Kernlogik.
- Dockerfile und kurze README mit Setup, Token-Konfiguration und Anbindung eines MCP-Clients.

## Programmierstil

```text
// TODO: Eigene Projekt- und Codestruktur folgt in einer separaten Datei.
// Diese Vorgaben haben Vorrang vor allen Strukturvorschlägen in diesem Prompt.

halte dich an das aktuelle system!
```

- **YAGNI**: Nur umsetzen, was hier verlangt ist. Keine spekulativen Features, Abstraktionen oder Konfigurationsoptionen.
- **Einfache Funktionen**: Kurz, mit einer klaren Aufgabe, sprechend benannt.
- **Wiederverwendung**: Gemeinsame Logik in wiederverwendbare Funktionen auslagern, statt Code zu duplizieren (DRY), aber ohne künstliche Verallgemeinerung.
- **Go-Konventionen**: Idiomatisches Go, explizite Fehlerbehandlung, `gofmt` und `go vet` sauber, wenige externe Abhängigkeiten.

## Lieferumfang

1. Projektstruktur und Architekturüberblick
2. Vollständiger, lauffähiger Code
3. Datenbankschema
4. Liste aller MCP-Tools und REST-Endpunkte mit kurzer Beschreibung
5. README
