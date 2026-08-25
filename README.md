# osm-routes

Ein schnelles und speichereffizientes Go-Kommandozeilenwerkzeug zur Extraktion und Geometrie-Synthese von Routen und Knotenpunktnetzwerken aus OpenStreetMap PBF-Dateien (`.osm.pbf`).

Das Tool verarbeitet relationenbasierte Routen sowie physische Knotenpunkte und erzeugt MapLibre-, Tilemaker- und Tippecanoe-kompatibles GeoJSON für regionale und bundesweite Auszüge.

---

## Funktionen

- **Speichereffizienter Multi-Pass-Ansatz:** Verarbeitet große PBF-Dateien in vier sequenziellen Durchläufen (Relationen $\rightarrow$ Ways $\rightarrow$ Nodes/Knotenpunkte $\rightarrow$ GeoJSON-Synthese) mit minimalem RAM-Bedarf.
- **Umfassende Routenerkennung:** Extrahiert Wander- (`hiking`, `foot`, `walking`), Rad- (`bicycle`, `mtb`), Reit- (`horse`), Inline-Skate- (`inline_skates`) und Kanurouten (`canoe`).
- **Knotenpunktnetzwerke (Node Networks):** Erkennt und synthetisiert sowohl Knotennetz-Verbindungen als auch physische Knotenpunkt-Objekte (`rcn_ref`, `rwn_ref`, `lcn_ref`, `lwn_ref`, `ncn_ref`, `nwn_ref` etc.).
- **Tippecanoe- & Vektortile-Ready:** Bettet Tippecanoe-Metadaten (`minzoom`, `layer`) direkt in die GeoJSON-Wurzel ein, aufgeteilt in die Layer `routes` und `junctions`.
- **Attribut- & Distanz-Synthese:** Berechnet Längen in Kilometern (`length_km`), normalisiert offizielle Entfernungsangaben (`distance`), integriert Wegesymbole (`osmc:symbol`), Wegekategorien (`sac_scale`, `mtb:scale`) sowie Referenz- und Weblinks.
- **Detaillierte Kontrollstatistik:** Gibt nach Abschluss eine strukturierte Übersicht zu Laufzeiten, Auflösungsquoten, Elementzählern und Netzwerkhierarchien auf der Konsole aus.

---

## Installation

### Voraussetzungen

- [Go](https://go.dev/) 1.26 oder neuer

### Aus dem Quellcode bauen

```bash
git clone https://github.com/klaus-tockloth/osm-routes.git
cd osm-routes
go build -o osm-routes
```

---

## Verwendung

```bash
./osm-routes [Optionen] <datei.osm.pbf> [ausgabe.geojson]
```

### Befehlszeilen-Optionen

| Parameter | Kurzform | Standard | Beschreibung |
| :--- | :--- | :--- | :--- |
| `--input <pfad>` | `-i` | | Pfad zur OSM PBF-Eingabedatei. |
| `--output <pfad>` | `-o` | `<basename>.geojson` | Pfad zur GeoJSON-Ausgabedatei. |
| `--help` | `-h` | | Hilfe und Parameterübersicht anzeigen. |

*Hinweis: Eingabe- und Ausgabedatei können auch direkt als Positionsargumente ohne Flags übergeben werden.*

### Beispielaufruf

```bash
# Direkte Angabe der Pfade
./osm-routes nordrhein-westfalen-latest.osm.pbf nrw-routes.geojson

# Verwendung von Parametern
./osm-routes -i germany-latest.osm.pbf -o germany-routes.geojson
```

---

## Ausgabe & Layerstruktur

Die erzeugte GeoJSON-FeatureCollection enthält zwei Feature-Typen mit vordefinierten Tippecanoe-Layern:

| Layer | Geometrie | Feature-Typ | Beschreibung & wesentliche Attribute |
| :--- | :--- | :--- | :--- |
| `routes` | `MultiLineString` | `route` | Wander- und Radrouten, Mountainbike-Trails und Knotennetz-Verbindungen (`route`, `network`, `ref`, `name`, `symbol`, `colour`, `length_km`, `minzoom`, `sac_scale`, `mtb_scale` u. a.). |
| `junctions` | `Point` | `junction` | Physische Knotenpunkte mit Nummerierung/Beschilderung (`ref`, `network`, `route`, `name`, `operator`, `minzoom`). |

---

## Abhängigkeiten

- [paulmach/osm](https://github.com/paulmach/osm) – Parser für OpenStreetMap PBF-Dateien.
- [paulmach/orb](https://github.com/paulmach/orb) – 2D-Geometrieoperationen und GeoJSON-Serialisierung.

---

## Lizenz & Autor

- **Autor:** Klaus Tockloth
- **Kontakt:** klaus.tockloth@googlemail.com
- **Copyright:** © 2026 Klaus Tockloth
- **Lizenz:** MIT

