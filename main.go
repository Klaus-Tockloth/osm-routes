/*
Purpose:
- osm routes & node networks

Description:
- Ableitung von Routen, Wintersportpisten (Relationen + Waysets) und Knotenpunktnetzwerken
  (Punkte + Linien) aus OSM PBF.
- Verwendet einen speichereffizienten Multi-Pass-Ansatz mit Multi-Core PBF-Dekodierung.
- Attribut-Vererbung für Superrouten (Lösung 2):
	Übergeordnete Relationen (z. B. EuroVelo, D-Netz) vererben 'superroute_ref',
	'superroute_name', 'superroute_network', 'symbol', 'colour', 'operator', 'state'
	und 'piste_*' deterministisch (BFS) auf ihre Sub-Relationen (Etappen).
	Hybride Superrouten exportieren ausschließlich direkte Ways ohne Abdeckung durch
	Sub-Relationen (0 % Geometrie-Duplikate).
- Unterstützt Semikolon-getrennte Mehrfach-Routen (z. B. route=hiking;bicycle) sowie
  Way-basierte Wintersportpisten (piste:type=*) als zusammenhängende Waysets.
- Automatische Ref-Synthese für Knotenpunkt-Verbindungen (from-to / note).
- Way-Chaining zur Verschmelzung zusammenhängender OSM-Ways zu durchgehenden Linienzügen.
- Rundet Koordinaten auf exakt 7 Nachkommastellen (native OSM-Präzision).
- Unterstützt Knotenpunkte mit Mehrfachrollen (Rad-, Wander-, Reit- und Skateknoten).
- Gibt getrennte, Streaming-basierte Line-Delimited GeoJSON (.jsonl)-Dateien für Tilemaker aus.
- Speichert 'osm_id' als String (Waysets mit Präfix 'w'), um Kollisionen und INT32-Überläufe zu verhindern.

Releases:
- v1.0.0 - 2026-08-25:  initial release
- v1.1.0 - 2026-09-04:  Multi-Core-Support, Way-Chaining, Streaming-Export (.jsonl), 7-Dezimalstellen-Rundung,
                        Trennung von Routes & Junctions, Feature-Wiederherstellung, Pass-3-Performance-Fix,
                        Dual-Junction-Support, hierarchische Superrouten-Auflösung, vollständige Attribut-Synthese,
                        Höhenangaben ('ele') an Knotenpunkten, Reit-/Skate-Netzwerke, Outdoor-Sportarten,
                        Superrouten-Attributvererbung (Lösung 2), osm_id als String
- v1.2.0 - 2026-11-25:  Waymarked-Trails-Parität: Semikolon-Splitting für route=*, route_master-Fallback,
                        Standalone-Wintersportpisten (piste:type=*) als Waysets inkl. piste_type/piste_difficulty/
                        piste_grooming & Relation-Backfill, deterministische BFS-Vererbung inkl. state & hybrider
                        Superrouten, Token-basiertes Netzwerk-Zoom-Matching, vollständige Knotenpunkt-Netzkürzel,
                        PBF-Scanner-Fehlerprüfung
- v1.3.0 - 2026-12-10:  Bounding-Box (bbox) hinzugefügt

Copyright:
- © 2026 | Klaus Tockloth

License:
- MIT License

Contact:
- klaus.tockloth@googlemail.com

Remarks:
- Extrahiert alle unterstützten Routenkategorien; Zielgruppen-Filterung erfolgt nachgelagert in Tilemaker.
*/

// main package
package main

import (
	"cmp"
	"flag"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
)

var (
	progName    = os.Args[0]
	progVersion = "v1.3.0"
	progDate    = "2026-12-10"
	progPurpose = "osm routes & node networks"
	progInfo    = "Ableitung von Routen, Wintersport-Waysets & Knotennetzwerken mit Superrouten-Vererbung, Way-Chaining & .jsonl-Streaming."
)

func main() {
	inputPBF, routesOutJSONL, junctionsOutJSONL := parseCommandLine()
	numWorkers := runtime.GOMAXPROCS(0)

	fmt.Printf("\nProgram:\n")
	fmt.Printf("  Name       : %s\n", progName)
	fmt.Printf("  Release    : %s - %s\n", progVersion, progDate)
	fmt.Printf("  Purpose    : %s\n", progPurpose)
	fmt.Printf("  Info       : %s\n", progInfo)
	fmt.Printf("  CPU Cores  : %d Worker\n\n", numWorkers)

	stats := newRouteStats()

	// --------------------------------------------------------------------------
	// Pass 1: Relationen scannen & Superrouten-Attribute vererben
	// --------------------------------------------------------------------------
	log.Println("[1/4] Scanne Routen-Relationen & vererbe Superrouten-Attribute...")
	t1 := time.Now()
	routes, neededWayIDs, pisteRelWayIDs, err := extractRouteRelations(inputPBF, numWorkers, stats)
	if err != nil {
		log.Fatalf("Fehler in Pass 1 (Relationen): %v", err)
	}
	stats.DurationPass1 = time.Since(t1)
	log.Printf("      Gefundene Routen: %d (Superrouten: %d, Hybride: %d, Leaf-Einträge: %d, Knotennetz: %d), Benötigte Ways: %d (Dauer: %v)\n",
		stats.ValidRoutesFound, stats.SuperroutesFound, stats.HybridSuperroutes, len(routes), stats.NodeNetworkRoutes, len(neededWayIDs), stats.DurationPass1.Round(time.Millisecond))

	// --------------------------------------------------------------------------
	// Pass 2: Way-Segmente & Standalone-Wintersportpisten auflösen
	// --------------------------------------------------------------------------
	log.Println("[2/4] Scanne Way-Segmente & Standalone-Wintersportpisten...")
	t2 := time.Now()
	wayNodeMap, neededNodeIDs, routes, err := extractWayNodesAndPistes(inputPBF, neededWayIDs, pisteRelWayIDs, routes, numWorkers, stats)
	if err != nil {
		log.Fatalf("Fehler in Pass 2 (Ways/Pisten): %v", err)
	}
	stats.DurationPass2 = time.Since(t2)
	log.Printf("      Aufgelöste Relations-Ways: %d, Standalone-Pisten-Ways: %d (%d Waysets), Benötigte eindeutige Nodes: %d (Dauer: %v)\n",
		stats.WaysResolved, stats.StandalonePisteWays, stats.PisteWaysetsCreated, len(neededNodeIDs), stats.DurationPass2.Round(time.Millisecond))

	// --------------------------------------------------------------------------
	// Pass 3: Node-Koordinaten & Knotenpunkt-Objekte auflösen
	// --------------------------------------------------------------------------
	log.Println("[3/4] Scanne Node-Koordinaten & Knotenpunkte (7 Dezimalstellen)...")
	t3 := time.Now()
	nodeCoords, junctionNodes, err := extractNodesAndJunctions(inputPBF, neededNodeIDs, numWorkers, stats)
	if err != nil {
		log.Fatalf("Fehler in Pass 3 (Nodes): %v", err)
	}
	stats.DurationPass3 = time.Since(t3)
	log.Printf("      Aufgelöste Way-Nodes: %d, Gefundene Knotenpunkte: %d (Dauer: %v)\n",
		len(nodeCoords), len(junctionNodes), stats.DurationPass3.Round(time.Millisecond))

	// --------------------------------------------------------------------------
	// Pass 4: Way-Chaining & Streaming-Export
	// --------------------------------------------------------------------------

	log.Println("[4/4] Führe Way-Chaining durch und schreibe .jsonl Streams...")
	t4 := time.Now()

	if err := writeRoutesStream(routesOutJSONL, routes, wayNodeMap, nodeCoords, stats); err != nil {
		log.Fatalf("Fehler beim Routen-Export: %v", err)
	}
	if err := writeJunctionsStream(junctionsOutJSONL, junctionNodes, stats); err != nil {
		log.Fatalf("Fehler beim Knotenpunkt-Export: %v", err)
	}

	if fi, err := os.Stat(routesOutJSONL); err == nil {
		stats.RoutesOutputFileSize = fi.Size()
	}
	if fi, err := os.Stat(junctionsOutJSONL); err == nil {
		stats.JunctsOutputFileSize = fi.Size()
	}
	stats.DurationPass4 = time.Since(t4)

	printDetailedStatistics(stats, inputPBF, routesOutJSONL, junctionsOutJSONL)
}

func parseCommandLine() (string, string, string) {
	var inputFlag, outputFlag, routesFlag, junctionsFlag string

	flag.StringVar(&inputFlag, "input", "", "Pfad zur OSM PBF-Datei")
	flag.StringVar(&inputFlag, "i", "", "Pfad zur OSM PBF-Datei (Kurzform)")
	flag.StringVar(&outputFlag, "output", "", "Basis-Pfad/Präfix für die Ausgabedateien")
	flag.StringVar(&outputFlag, "o", "", "Basis-Pfad/Präfix für die Ausgabedateien (Kurzform)")
	flag.StringVar(&routesFlag, "routes-out", "", "Expliziter Pfad für Routes .jsonl")
	flag.StringVar(&junctionsFlag, "junctions-out", "", "Expliziter Pfad für Junctions .jsonl")

	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Verwendung:\n")
		fmt.Fprintf(os.Stderr, "  %s [Optionen] <datei.osm.pbf> [ausgabe-basis]\n", os.Args[0])
		fmt.Fprintf(os.Stderr, "  %s -i <datei.osm.pbf> -o <ausgabe-basis>\n\n", os.Args[0])
		fmt.Fprintf(os.Stderr, "Ausgabe:\n")
		fmt.Fprintf(os.Stderr, "  Erzeugt standardmäßig <basis>-routes.jsonl und <basis>-junctions.jsonl\n\n")
		fmt.Fprintf(os.Stderr, "Optionen:\n")
		flag.PrintDefaults()
	}

	flag.Parse()

	inputPath := inputFlag
	outputBase := outputFlag
	args := flag.Args()

	if inputPath == "" && len(args) > 0 {
		inputPath = args[0]
	}
	if outputBase == "" && len(args) > 1 {
		outputBase = args[1]
	}

	if inputPath == "" {
		flag.Usage()
		log.Fatalf("\nFehler: Keine PBF-Eingabedatei angegeben.")
	}

	fi, err := os.Stat(inputPath)
	if err != nil || fi.IsDir() {
		log.Fatalf("Fehler: Eingabedatei '%s' existiert nicht oder ist ungültig: %v", inputPath, err)
	}

	if outputBase == "" {
		base := filepath.Base(inputPath)
		ext := filepath.Ext(base)
		if strings.EqualFold(ext, ".pbf") {
			base = strings.TrimSuffix(base, ext)
			if strings.HasSuffix(strings.ToLower(base), ".osm") {
				base = strings.TrimSuffix(base, ".osm")
			}
		}
		outputBase = base
	} else {
		for _, ext := range []string{".geojson", ".jsonl", ".json"} {
			if strings.HasSuffix(strings.ToLower(outputBase), ext) {
				outputBase = strings.TrimSuffix(outputBase, ext)
				break
			}
		}
	}

	routesOut := routesFlag
	if routesOut == "" {
		routesOut = outputBase + "-routes.jsonl"
	}

	junctionsOut := junctionsFlag
	if junctionsOut == "" {
		junctionsOut = outputBase + "-junctions.jsonl"
	}

	return inputPath, routesOut, junctionsOut
}

func printDetailedStatistics(stats *RouteStats, inputPath, routesPath, junctionsPath string) {
	totalDuration := time.Since(stats.StartTime)

	fmt.Println("\n================================================================================")
	fmt.Printf("                 KONTROLLSTATISTIK & BERICHT (%s)\n", progVersion)
	fmt.Println("================================================================================")
	fmt.Printf("Eingabedatei         : %s\n", inputPath)
	fmt.Printf("Routen-Ausgabe       : %s (%.2f MB)\n", routesPath, float64(stats.RoutesOutputFileSize)/(1024*1024))
	fmt.Printf("Knoten-Ausgabe       : %s (%.2f MB)\n", junctionsPath, float64(stats.JunctsOutputFileSize)/(1024*1024))
	fmt.Printf("Gesamtlaufzeit       : %v\n", totalDuration.Round(time.Millisecond))
	fmt.Println("--------------------------------------------------------------------------------")

	fmt.Println("1. LAUFZEITEN NACH DURCHLAUF (PASSES):")
	fmt.Printf("  - Pass 1 (Relationen)   : %10v (%4.1f%%)\n", stats.DurationPass1.Round(time.Millisecond), 100*float64(stats.DurationPass1)/float64(totalDuration))
	fmt.Printf("  - Pass 2 (Ways/Pisten)  : %10v (%4.1f%%)\n", stats.DurationPass2.Round(time.Millisecond), 100*float64(stats.DurationPass2)/float64(totalDuration))
	fmt.Printf("  - Pass 3 (Nodes)        : %10v (%4.1f%%)\n", stats.DurationPass3.Round(time.Millisecond), 100*float64(stats.DurationPass3)/float64(totalDuration))
	fmt.Printf("  - Pass 4 (Export/Chain) : %10v (%4.1f%%)\n", stats.DurationPass4.Round(time.Millisecond), 100*float64(stats.DurationPass4)/float64(totalDuration))
	fmt.Println("--------------------------------------------------------------------------------")

	fmt.Println("2. ELEMENT- & AUFLÖSUNGSSTATISTIK:")
	fmt.Printf("  - Relationen gesamt     : %10d (Gültig: %d, Superrouten: %d, Hybride: %d)\n",
		stats.TotalRelationsRead, stats.ValidRoutesFound, stats.SuperroutesFound, stats.HybridSuperroutes)
	fmt.Printf("  - Knotennetz-Routen     : %10d\n", stats.NodeNetworkRoutes)
	fmt.Printf("  - Way-Referenzen (Rel.) : %10d (Benötigt: %d eindeutig)\n",
		stats.TotalWayMemberRefs, stats.UniqueWayIDsNeeded)
	fmt.Printf("  - Relations-Ways gelöst : %10d / %d (%5.2f%%, Fehlt: %d)\n",
		stats.WaysResolved, stats.UniqueWayIDsNeeded,
		calcPercentage(stats.WaysResolved, stats.UniqueWayIDsNeeded), stats.WaysMissing)
	fmt.Printf("  - Standalone-Pisten     : %10d Ways -> %d Waysets\n",
		stats.StandalonePisteWays, stats.PisteWaysetsCreated)
	fmt.Printf("  - Node-Referenzen       : %10d (Benötigt: %d eindeutig)\n",
		stats.TotalNodeMemberRefs, stats.UniqueNodeIDsNeeded)
	fmt.Printf("  - Nodes aufgelöst       : %10d / %d (%5.2f%%, Fehlt: %d)\n",
		stats.NodesResolved, stats.UniqueNodeIDsNeeded,
		calcPercentage(stats.NodesResolved, stats.UniqueNodeIDsNeeded), stats.NodesMissing)
	fmt.Println("--------------------------------------------------------------------------------")

	fmt.Println("3. GEOMETRIE-SYNTHESE & WAY-CHAINING:")
	reductionPct := 0.0
	if stats.OriginalWaySegments > 0 {
		reductionPct = 100.0 * (1.0 - float64(stats.StitchedLineStrings)/float64(stats.OriginalWaySegments))
	}
	fmt.Printf("  - Way-Segmente eingangs : %10d\n", stats.OriginalWaySegments)
	fmt.Printf("  - Linien nach Chaining  : %10d (Reduktion/Verschmelzung: %5.1f%%)\n", stats.StitchedLineStrings, reductionPct)
	fmt.Printf("  - Koordinatenpunkte     : %10d (Exakt gerundet auf 7 Dezimalstellen)\n", stats.TotalPointsExported)
	fmt.Printf("  - Gesamtdistanz         : %10.2f km\n", stats.TotalDistanceKm)
	if stats.RoutesExported > 0 {
		fmt.Printf("  - Ø Linien / Route      : %10.2f\n", float64(stats.StitchedLineStrings)/float64(stats.RoutesExported))
		fmt.Printf("  - Ø Länge / Route       : %10.2f km\n", stats.TotalDistanceKm/float64(stats.RoutesExported))
	}
	fmt.Println("--------------------------------------------------------------------------------")

	fmt.Println("4. KNOTENPUNKT-NETZWERKE (JUNCTION POINTS):")
	fmt.Printf("  - %-25s : %6d\n", "Knotenpunkte gesamt", stats.JunctionNodesFound)
	printSortedMap(stats.JunctionsByType, stats.JunctionNodesFound)
	fmt.Println("--------------------------------------------------------------------------------")

	fmt.Println("5. ROUTENTYPEN (route=* inkl. Pisten-Waysets):")
	printSortedMap(stats.RouteTypes, sumMapValues(stats.RouteTypes))
	fmt.Println("--------------------------------------------------------------------------------")

	fmt.Println("6. NETZWERKHIERARCHIE (network=*):")
	printSortedMap(stats.NetworkTypes, stats.ValidRoutesFound)
	fmt.Println("--------------------------------------------------------------------------------")

	fmt.Println("7. EXPORT-ERGEBNIS (Tilemaker .jsonl):")
	fmt.Printf("  - Routen exportiert     : %10d (%5.2f%% von %d Kandidaten)\n",
		stats.RoutesExported, calcPercentage(stats.RoutesExported, stats.LeafRoutesFound), stats.LeafRoutesFound)
	fmt.Printf("  - Superrouten vererbt   : %10d (0%% Geometrie-Duplikate)\n", stats.SuperroutesFound)
	fmt.Printf("  - Knoten exportiert     : %10d\n", stats.JunctionsExported)
	fmt.Printf("  - Routen außerhalb PBF  : %10d\n", stats.RoutesSkipped)
	fmt.Println("================================================================================")
	fmt.Println()
}

func calcPercentage(part, total int) float64 {
	if total == 0 {
		return 0.0
	}
	return (float64(part) / float64(total)) * 100.0
}

func sumMapValues(m map[string]int) int {
	total := 0
	for _, v := range m {
		total += v
	}
	return total
}

func printSortedMap(m map[string]int, total int) {
	type kv struct {
		Key   string
		Value int
	}
	sorted := make([]kv, 0, len(m))
	for k, v := range m {
		sorted = append(sorted, kv{Key: k, Value: v})
	}
	slices.SortFunc(sorted, func(a, b kv) int {
		if c := cmp.Compare(b.Value, a.Value); c != 0 {
			return c
		}
		return cmp.Compare(a.Key, b.Key)
	})

	for _, item := range sorted {
		pct := calcPercentage(item.Value, total)
		fmt.Printf("  - %-25s : %6d (%5.1f%%)\n", item.Key, item.Value, pct)
	}
}
