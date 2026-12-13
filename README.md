# osm-routes

Ein schnelles, mehrkernfähiges und speichereffizientes Go-Kommandozeilenwerkzeug zur Extraktion und Geometrie-Synthese von Routen, Wintersportpisten und Knotenpunktnetzwerken aus OpenStreetMap PBF-Dateien (`.osm.pbf`).

Das Tool verarbeitet relationenbasierte Routen, Way-basierte Wintersportpisten (Waysets) sowie physische Knotenpunkte und erzeugt zwei getrennte Streaming-Dateien im Line-Delimited-GeoJSON-Format (`.jsonl`) für die Weiterverarbeitung in Tilemaker, MapLibre oder QGIS.

---

## Funktionen

- **Speichereffizienter 4-Pass-Ansatz mit Multi-Core-Dekodierung:** Verarbeitet große PBF-Dateien sequenziell (Relationen $\rightarrow$ Ways/Pisten $\rightarrow$ Nodes/Knotenpunkte $\rightarrow$ Way-Chaining & `.jsonl`-Streaming) mit geringem RAM-Bedarf.
- **Umfassende Routen- & Pisten-Erkennung:**
  - Extrahiert `hiking`, `foot`, `walking`, `bicycle`, `mtb`, `horse`, `inline_skates`, `canoe`, `running`, `fitness_trail`, `nordic_walking`, `ski` und `piste`.
  - Unterstützt Semikolon-getrennte Mehrfach-Modi (z. B. `route=hiking;bicycle`) sowie `type=route_master`-Relationen.
  - Aggregiert Standalone-Wintersportpisten (`piste:type=*` ohne Pisten-Relation) über gemeinsame Endpunkte zu zusammenhängenden **Waysets** (`osm_id` mit Präfix `w`) und ergänzt fehlende `piste:*`-Metadaten an Pisten-Relationen aus Mitglieds-Ways.
- **Hierarchische Superrouten-Vererbung (0 % Geometrie-Duplikate):** Übergeordnete Relationen (z. B. EuroVelo, D-Netz) vererben `superroute_ref`, `superroute_name`, `superroute_network`, `symbol`, `colour`, `operator`, `state` und `piste_*` deterministisch per Breitensuche (BFS) an Sub-Relationen. Hybride Superrouten exportieren ausschließlich direkte Ways ohne Abdeckung durch Sub-Relationen.
- **Way-Chaining & OSM-Präzision:** Verkettet zusammenhängende OSM-Ways (vorwärts, rückwärts, Ringe) zu durchgehenden `LineString`-/`MultiLineString`-Geometrien und rundet Koordinaten auf exakt 7 Nachkommastellen.
- **Knotenpunktnetzwerke (Node Networks):** Erkennt Knotennetz-Verbindungen (inkl. automatischer `ref`-Synthese aus `from`/`to`/`note`) sowie physische Knotenpunkte mit Mehrfachrollen für Rad (`*cn_ref`), Wandern (`*wn_ref`), Reiten (`*hn_ref`) und Inline-Skates (`*in_ref`) samt Namensbereinigung und Höhenangabe (`ele`).
- **Attribut-, Distanz- & Zoom-Synthese:** Berechnet Längen (`length_km`), normalisiert offizielle Entfernungen (`official_distance_km`), validiert Wegmarkierungen (`osmc:symbol`), bestimmt `minzoom` über exaktes Token-Matching der Netzwerkebene und übernimmt Detailattribute (`sac_scale`, `mtb_scale`, `piste_*`, `state`, `website`, `wikidata`, `wikipedia`).
- **Detaillierte Kontrollstatistik:** Protokolliert Laufzeiten je Pass, Auflösungsquoten, Way-Chaining-Reduktion, Distanzen und Verteilungen nach Routentyp, Netzwerk und Knotenpunkttyp.

---

## Installation

### Voraussetzungen

- [Go](https://go.dev/) 1.27 oder neuer

### Aus dem Quellcode bauen

```bash
git clone https://github.com/klaus-tockloth/osm-routes.git
cd osm-routes
go build -o osm-routes
```

### Tests & Qualitätssicherung

```bash
go test -v ./...
```

---

## Verwendung

```bash
./osm-routes [Optionen] <datei.osm.pbf> [ausgabe-basis]
```

Standardmäßig werden zwei Dateien erzeugt: `<ausgabe-basis>-routes.jsonl` und `<ausgabe-basis>-junctions.jsonl`. Eventuell angegebene Dateiendungen (`.jsonl`, `.geojson`, `.json`) an der Ausgabe-Basis werden automatisch entfernt.

### Befehlszeilen-Optionen

| Parameter | Kurzform | Standard | Beschreibung |
| :--- | :--- | :--- | :--- |
| `--input <pfad>` | `-i` | | Pfad zur OSM PBF-Eingabedatei. |
| `--output <basis>` | `-o` | `<pbf-basename>` | Basis-Pfad/Präfix für die Ausgabedateien. |
| `--routes-out <pfad>` | | `<basis>-routes.jsonl` | Expliziter Ausgabepfad für Routen. |
| `--junctions-out <pfad>` | | `<basis>-junctions.jsonl` | Expliziter Ausgabepfad für Knotenpunkte. |
| `--help` | `-h` | | Hilfe und Parameterübersicht anzeigen. |

*Hinweis: Eingabedatei und Ausgabe-Basis können auch direkt als Positionsargumente ohne Flags übergeben werden.*

### Beispielaufrufe

```bash
# Positionsargumente (erzeugt nrw-routes.jsonl und nrw-junctions.jsonl)
./osm-routes nordrhein-westfalen-latest.osm.pbf nrw

# Mit Flags
./osm-routes -i germany-latest.osm.pbf -o freizeitkarte

# Explizite Zieldateien
./osm-routes -i germany-latest.osm.pbf \
  --routes-out out/routes.jsonl \
  --junctions-out out/junctions.jsonl
```

---

## Ausgabeformat (`.jsonl`)

Jede Zeile der Ausgabedateien ist ein eigenständiges GeoJSON-`Feature` (Line-Delimited GeoJSON / GeoJSONSeq). `osm_id` wird stets als String gespeichert, um INT32-Überläufe und Kollisionen zwischen Relationen und Waysets (`w`-Präfix) auszuschließen.

| Datei | Geometrie | `feature_type` | Wesentliche Properties |
| :--- | :--- | :--- | :--- |
| `*-routes.jsonl` | `LineString`, `MultiLineString` | `route` | `osm_id`, `bbox`, `route`, `network`, `is_node_network`, `minzoom`, `length_km`, `ref`, `name`, `superroute_ref`, `superroute_name`, `superroute_network`, `symbol`, `colour`, `from`, `to`, `via`, `operator`, `roundtrip`, `state`, `sac_scale`, `trail_visibility`, `mtb_scale`, `wheelchair`, `piste_type`, `piste_difficulty`, `piste_grooming`, `official_distance_km` / `distance`, `description`, `note`, `website`, `wikidata`, `wikipedia` |
| `*-junctions.jsonl` | `Point` | `junction` | `osm_id`, `ref`, `network`, `route`, `minzoom`, `name`, `operator`, `ele` |

---

## Abhängigkeiten

- [paulmach/osm](https://github.com/paulmach/osm) – Multi-Core-Parser für OpenStreetMap PBF-Dateien.
- [paulmach/orb](https://github.com/paulmach/orb) – 2D-Geometrieoperationen, Längenberechnung und GeoJSON-Serialisierung.

---

## Lizenz & Autor

- **Autor:** Klaus Tockloth
- **Kontakt:** klaus.tockloth@googlemail.com
- **Copyright:** © 2026 Klaus Tockloth
- **Lizenz:** MIT
