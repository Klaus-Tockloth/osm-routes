/*
Purpose:
- osm routes & node networks

Description:
- Ableitung von Routen und Knotenpunktnetzwerken (Punkte + Linien) aus OSM PBF.
- Verwendet einen speichereffizienten 3-Pass-Ansatz.
- Erzeugt MapLibre-/Tilemaker-kompatibles GeoJSON für bundesweite Auszüge.

Releases:
- v1.0.0 - 2026-08-25: initial release

Copyright:
- © 2026 | Klaus Tockloth

License:
- MIT License

Contact:
- klaus.tockloth@googlemail.com

Remarks:
- none

Links:
- none
*/

// main package
package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/paulmach/orb"
	"github.com/paulmach/orb/geo"
	"github.com/paulmach/orb/geojson"
	"github.com/paulmach/osm"
	"github.com/paulmach/osm/osmpbf"
)

var (
	progName    = os.Args[0]
	progVersion = "v1.0.0"
	progDate    = "2026-08-25"
	progPurpose = "osm routes & node networks"
	progInfo    = "Ableitung von Routen und Knotenpunktnetzwerken inklusive Geometrie- & Metadaten-Synthese."
)

// RouteInfo speichert Attribute und Way-IDs einer Routen-Relation.
type RouteInfo struct {
	ID                 int64
	RouteType          string
	Network            string
	Ref                string
	Name               string
	Symbol             string
	Colour             string
	IsNodeNetwork      bool
	From               string
	To                 string
	Via                string
	Operator           string
	Roundtrip          string
	Description        string
	OfficialDistance   string
	OfficialDistanceKm float64
	Website            string
	Wikidata           string
	Wikipedia          string
	SacScale           string
	TrailVisibility    string
	MtbScale           string
	Wheelchair         string
	State              string
	WayIDs             []int64
}

// NodeJunctionInfo speichert Metadaten eines physischen Knotenpunkts.
type NodeJunctionInfo struct {
	ID          int64
	Point       orb.Point
	Ref         string
	NetworkType string // z. B. rcn, rwn, lcn, lwn
	RouteType   string // z. B. bicycle, hiking
	Name        string
	Operator    string
	MinZoom     int
}

// RouteStats aggregiert Verarbeitungsmetriken.
type RouteStats struct {
	StartTime time.Time

	// Pass 1: Relationen
	DurationPass1      time.Duration
	TotalRelationsRead int
	ValidRoutesFound   int
	NodeNetworkRoutes  int
	InvalidRoutesFound int
	RouteTypes         map[string]int
	NetworkTypes       map[string]int
	TotalWayMemberRefs int
	UniqueWayIDsNeeded int

	// Pass 2: Ways
	DurationPass2       time.Duration
	TotalWaysRead       int
	WaysResolved        int
	WaysMissing         int
	TotalNodeMemberRefs int
	UniqueNodeIDsNeeded int

	// Pass 3: Nodes
	DurationPass3      time.Duration
	TotalNodesRead     int
	NodesResolved      int
	NodesMissing       int
	JunctionNodesFound int
	JunctionsByType    map[string]int

	// Pass 4: Export
	DurationPass4       time.Duration
	RoutesExported      int
	RoutesSkipped       int
	JunctionsExported   int
	TotalLineStrings    int
	TotalPointsExported int
	TotalDistanceKm     float64
	OutputFileSize      int64
}

// TippecanoeMetadata steuert die Zoom- und Layerzuordnung pro Feature in Tippecanoe.
type TippecanoeMetadata struct {
	MinZoom int    `json:"minzoom,omitempty"`
	MaxZoom int    `json:"maxzoom,omitempty"`
	Layer   string `json:"layer,omitempty"`
}

// CustomFeature erweitert das GeoJSON-Feature um das Tippecanoe-Steuerobjekt auf Wurzelebene.
type CustomFeature struct {
	Type       string                 `json:"type"`
	Geometry   *geojson.Geometry      `json:"geometry"`
	Properties map[string]interface{} `json:"properties"`
	Tippecanoe *TippecanoeMetadata    `json:"tippecanoe,omitempty"`
}

// CustomFeatureCollection kapselt alle erweiterten Features für den JSON-Export.
type CustomFeatureCollection struct {
	Type     string           `json:"type"`
	Features []*CustomFeature `json:"features"`
}

// newRouteStats initialisiert und liefert eine neue RouteStats-Instanz mit leeren Maps.
func newRouteStats() *RouteStats {
	return &RouteStats{
		StartTime:       time.Now(),
		RouteTypes:      make(map[string]int),
		NetworkTypes:    make(map[string]int),
		JunctionsByType: make(map[string]int),
	}
}

/*
main koordiniert den 4-Pass-Prozess: Relationen scannen, Ways auflösen,
Nodes/Knotenpunkte verarbeiten und das finale GeoJSON erzeugen.
*/
func main() {
	inputPBF, outputGeoJSON := parseCommandLine()

	fmt.Printf("\nProgram:\n")
	fmt.Printf("  Name    : %s\n", progName)
	fmt.Printf("  Release : %s - %s\n", progVersion, progDate)
	fmt.Printf("  Purpose : %s\n", progPurpose)
	fmt.Printf("  Info    : %s\n\n", progInfo)

	stats := newRouteStats()

	// --------------------------------------------------------------------------
	// Pass 1: Relationen filtern (Linienverbindungen & Metadaten)
	// --------------------------------------------------------------------------
	log.Println("[1/4] Scanne Routen-Relationen & Knotennetz-Verbindungen...")
	t1 := time.Now()
	routes, neededWayIDs := extractRouteRelations(inputPBF, stats)
	stats.DurationPass1 = time.Since(t1)
	log.Printf("      Gefundene Routen: %d (Knotennetz-Routen: %d), Benötigte Ways: %d (Dauer: %v)\n",
		len(routes), stats.NodeNetworkRoutes, len(neededWayIDs), stats.DurationPass1.Round(time.Millisecond))

	// --------------------------------------------------------------------------
	// Pass 2: Way-Segmente auflösen
	// --------------------------------------------------------------------------
	log.Println("[2/4] Scanne Way-Segmente...")
	t2 := time.Now()
	wayNodeMap, neededNodeIDs := extractWayNodes(inputPBF, neededWayIDs, stats)
	stats.DurationPass2 = time.Since(t2)
	log.Printf("      Aufgelöste Ways: %d, Benötigte eindeutige Nodes: %d (Dauer: %v)\n",
		len(wayNodeMap), len(neededNodeIDs), stats.DurationPass2.Round(time.Millisecond))

	// --------------------------------------------------------------------------
	// Pass 3: Node-Koordinaten & Knotenpunkt-Objekte auflösen
	// --------------------------------------------------------------------------
	log.Println("[3/4] Scanne Node-Koordinaten & Knotenpunkt-Objekte...")
	t3 := time.Now()
	nodeCoords, junctionNodes := extractNodesAndJunctions(inputPBF, neededNodeIDs, stats)
	stats.DurationPass3 = time.Since(t3)
	log.Printf("      Aufgelöste Way-Nodes: %d, Gefundene Knotenpunkte: %d (Dauer: %v)\n",
		len(nodeCoords), len(junctionNodes), stats.DurationPass3.Round(time.Millisecond))

	// --------------------------------------------------------------------------
	// Pass 4: Geometrie-Synthese & GeoJSON Export (Routen + Knotenpunkte)
	// --------------------------------------------------------------------------
	log.Println("[4/4] Erzeuge Geometrien und schreibe GeoJSON...")
	t4 := time.Now()
	fc := &CustomFeatureCollection{
		Type:     "FeatureCollection",
		Features: make([]*CustomFeature, 0, len(routes)+len(junctionNodes)),
	}

	// 1. Routen (LineStrings / MultiLineStrings)
	for _, route := range routes {
		var multiLine orb.MultiLineString
		pointsInRoute := 0

		for _, wid := range route.WayIDs {
			nids, exists := wayNodeMap[wid]
			if !exists || len(nids) < 2 {
				continue
			}

			var line orb.LineString
			for _, nid := range nids {
				if pt, ok := nodeCoords[nid]; ok {
					line = append(line, pt)
				}
			}

			if len(line) >= 2 {
				multiLine = append(multiLine, line)
				pointsInRoute += len(line)
			}
		}

		if len(multiLine) == 0 {
			stats.RoutesSkipped++
			continue
		}

		lengthMeters := geo.Length(multiLine)
		lengthKm := math.Round((lengthMeters/1000.0)*100) / 100
		stats.TotalDistanceKm += lengthKm
		minZoom := calculateRouteMinZoom(route.Network, route.RouteType, route.IsNodeNetwork)

		feat := &CustomFeature{
			Type:       "Feature",
			Geometry:   geojson.NewGeometry(multiLine),
			Properties: make(map[string]interface{}),
			Tippecanoe: &TippecanoeMetadata{
				MinZoom: minZoom,
				Layer:   "routes",
			},
		}

		feat.Properties["feature_type"] = "route"
		feat.Properties["osm_id"] = route.ID
		feat.Properties["route"] = route.RouteType
		feat.Properties["network"] = route.Network
		feat.Properties["is_node_network"] = route.IsNodeNetwork
		feat.Properties["ref"] = route.Ref
		feat.Properties["name"] = route.Name
		feat.Properties["symbol"] = route.Symbol
		feat.Properties["colour"] = route.Colour
		feat.Properties["minzoom"] = minZoom
		feat.Properties["length_km"] = lengthKm

		if route.OfficialDistanceKm > 0 {
			feat.Properties["official_distance_km"] = route.OfficialDistanceKm
		} else if route.OfficialDistance != "" {
			feat.Properties["distance"] = route.OfficialDistance
		}

		setPropertyIfNotEmpty(feat.Properties, "from", route.From)
		setPropertyIfNotEmpty(feat.Properties, "to", route.To)
		setPropertyIfNotEmpty(feat.Properties, "via", route.Via)
		setPropertyIfNotEmpty(feat.Properties, "operator", route.Operator)
		setPropertyIfNotEmpty(feat.Properties, "roundtrip", route.Roundtrip)
		setPropertyIfNotEmpty(feat.Properties, "description", route.Description)
		setPropertyIfNotEmpty(feat.Properties, "sac_scale", route.SacScale)
		setPropertyIfNotEmpty(feat.Properties, "trail_visibility", route.TrailVisibility)
		setPropertyIfNotEmpty(feat.Properties, "mtb_scale", route.MtbScale)
		setPropertyIfNotEmpty(feat.Properties, "wheelchair", route.Wheelchair)
		setPropertyIfNotEmpty(feat.Properties, "state", route.State)
		setPropertyIfNotEmpty(feat.Properties, "website", route.Website)
		setPropertyIfNotEmpty(feat.Properties, "wikidata", route.Wikidata)
		setPropertyIfNotEmpty(feat.Properties, "wikipedia", route.Wikipedia)

		fc.Features = append(fc.Features, feat)
		stats.RoutesExported++
		stats.TotalLineStrings += len(multiLine)
		stats.TotalPointsExported += pointsInRoute
	}

	// 2. Knotenpunkte (Points)
	for _, junc := range junctionNodes {
		feat := &CustomFeature{
			Type:       "Feature",
			Geometry:   geojson.NewGeometry(junc.Point),
			Properties: make(map[string]interface{}),
			Tippecanoe: &TippecanoeMetadata{
				MinZoom: junc.MinZoom,
				Layer:   "junctions",
			},
		}

		feat.Properties["feature_type"] = "junction"
		feat.Properties["osm_id"] = junc.ID
		feat.Properties["ref"] = junc.Ref
		feat.Properties["network"] = junc.NetworkType
		feat.Properties["route"] = junc.RouteType
		feat.Properties["minzoom"] = junc.MinZoom
		setPropertyIfNotEmpty(feat.Properties, "name", junc.Name)
		setPropertyIfNotEmpty(feat.Properties, "operator", junc.Operator)

		fc.Features = append(fc.Features, feat)
		stats.JunctionsExported++
	}

	rawJSON, err := json.Marshal(fc)
	if err != nil {
		log.Fatalf("Fehler bei der GeoJSON-Serialisierung: %v", err)
	}

	if err := os.WriteFile(outputGeoJSON, rawJSON, 0600); err != nil {
		log.Fatalf("Fehler beim Schreiben der Datei %s: %v", outputGeoJSON, err)
	}

	if fi, err := os.Stat(outputGeoJSON); err == nil {
		stats.OutputFileSize = fi.Size()
	}
	stats.DurationPass4 = time.Since(t4)

	printDetailedStatistics(stats, inputPBF, outputGeoJSON)
}

/*
extractRouteRelations führt Pass 1 durch:
Extrahiert Standard-Routen und markiert Knotenpunktnetzwerk-Verbindungen.
*/
func extractRouteRelations(pbfPath string, stats *RouteStats) ([]RouteInfo, map[int64]struct{}) {
	f, err := os.Open(pbfPath)
	if err != nil {
		log.Fatalf("PBF Datei konnte nicht geöffnet werden: %v", err)
	}
	defer func() { _ = f.Close() }()

	scanner := osmpbf.New(context.Background(), f, 1)
	scanner.SkipNodes = true
	scanner.SkipWays = true
	defer func() { _ = scanner.Close() }()

	validRoutes := map[string]bool{
		"hiking":        true,
		"foot":          true,
		"walking":       true,
		"bicycle":       true,
		"mtb":           true,
		"horse":         true,
		"inline_skates": true,
		"canoe":         true,
	}

	var routes []RouteInfo
	neededWays := make(map[int64]struct{})

	for scanner.Scan() {
		obj := scanner.Object()
		rel, ok := obj.(*osm.Relation)
		if !ok {
			continue
		}
		stats.TotalRelationsRead++

		tags := rel.TagMap()
		routeType := strings.ToLower(tags["route"])
		relType := strings.ToLower(tags["type"])

		if relType != "route" || !validRoutes[routeType] {
			stats.InvalidRoutesFound++
			continue
		}

		stats.ValidRoutesFound++
		stats.RouteTypes[routeType]++

		net := strings.ToLower(tags["network"])
		if net == "" {
			net = "<kein network-tag>"
		}
		stats.NetworkTypes[net]++

		// Erkennung Knotenpunktnetzwerk-Verbindung
		isNodeNetwork := tags["network:type"] == "node_network" ||
			tags["rcn_ref"] != "" || tags["rwn_ref"] != "" || tags["lcn_ref"] != "" || tags["lwn_ref"] != "" ||
			(tags["from"] != "" && tags["to"] != "" && len(tags["from"]) <= 3 && len(tags["to"]) <= 3)

		if isNodeNetwork {
			stats.NodeNetworkRoutes++
		}

		var wayIDs []int64
		for _, member := range rel.Members {
			if member.Type == osm.TypeWay {
				wid := int64(member.Ref)
				wayIDs = append(wayIDs, wid)
				neededWays[wid] = struct{}{}
				stats.TotalWayMemberRefs++
			}
		}

		website := tags["website"]
		if website == "" {
			website = tags["contact:website"]
		}
		if website == "" {
			website = tags["url"]
		}

		symbol := tags["osmc:symbol"]
		if symbol == "" {
			symbol = tags["symbol"]
		}

		distRaw := tags["distance"]
		distKm := parseOSMDistance(distRaw)

		routes = append(routes, RouteInfo{
			ID:                 int64(rel.ID),
			RouteType:          routeType,
			Network:            tags["network"],
			Ref:                tags["ref"],
			Name:               tags["name"],
			Symbol:             symbol,
			Colour:             tags["colour"],
			IsNodeNetwork:      isNodeNetwork,
			From:               tags["from"],
			To:                 tags["to"],
			Via:                tags["via"],
			Operator:           tags["operator"],
			Roundtrip:          tags["roundtrip"],
			Description:        tags["description"],
			OfficialDistance:   distRaw,
			OfficialDistanceKm: distKm,
			Website:            website,
			Wikidata:           tags["wikidata"],
			Wikipedia:          tags["wikipedia"],
			SacScale:           tags["sac_scale"],
			TrailVisibility:    tags["trail_visibility"],
			MtbScale:           tags["mtb:scale"],
			Wheelchair:         tags["wheelchair"],
			State:              tags["state"],
			WayIDs:             wayIDs,
		})
	}

	stats.UniqueWayIDsNeeded = len(neededWays)
	return routes, neededWays
}

/*
extractWayNodes führt Pass 2 durch:
Filtert Ways nach den in Pass 1 gesammelten IDs und erfasst Node-Referenzen.
*/
func extractWayNodes(pbfPath string, neededWayIDs map[int64]struct{}, stats *RouteStats) (map[int64][]int64, map[int64]struct{}) {
	f, err := os.Open(pbfPath)
	if err != nil {
		log.Fatalf("PBF Datei konnte nicht geöffnet werden: %v", err)
	}
	defer func() { _ = f.Close() }()

	scanner := osmpbf.New(context.Background(), f, 1)
	scanner.SkipNodes = true
	scanner.SkipRelations = true
	defer func() { _ = scanner.Close() }()

	wayNodeMap := make(map[int64][]int64, len(neededWayIDs))
	neededNodes := make(map[int64]struct{})

	for scanner.Scan() {
		obj := scanner.Object()
		way, ok := obj.(*osm.Way)
		if !ok {
			continue
		}
		stats.TotalWaysRead++

		wid := int64(way.ID)
		if _, needed := neededWayIDs[wid]; !needed {
			continue
		}

		var nodeIDs []int64
		for _, nodeRef := range way.Nodes {
			nid := int64(nodeRef.ID)
			nodeIDs = append(nodeIDs, nid)
			neededNodes[nid] = struct{}{}
			stats.TotalNodeMemberRefs++
		}
		wayNodeMap[wid] = nodeIDs
	}

	stats.WaysResolved = len(wayNodeMap)
	stats.WaysMissing = len(neededWayIDs) - stats.WaysResolved
	stats.UniqueNodeIDsNeeded = len(neededNodes)

	return wayNodeMap, neededNodes
}

/*
extractNodesAndJunctions führt Pass 3 durch:
1. Extrahiert Koordinaten für referenzierte Way-Nodes.
2. Identifiziert physische Knotenpunkt-Nodes (rcn_ref, rwn_ref, lcn_ref etc.).
*/
func extractNodesAndJunctions(pbfPath string, neededNodeIDs map[int64]struct{}, stats *RouteStats) (map[int64]orb.Point, []NodeJunctionInfo) {
	f, err := os.Open(pbfPath)
	if err != nil {
		log.Fatalf("PBF Datei konnte nicht geöffnet werden: %v", err)
	}
	defer func() { _ = f.Close() }()

	scanner := osmpbf.New(context.Background(), f, 1)
	scanner.SkipWays = true
	scanner.SkipRelations = true
	defer func() { _ = scanner.Close() }()

	coords := make(map[int64]orb.Point, len(neededNodeIDs))
	var junctions []NodeJunctionInfo

	for scanner.Scan() {
		obj := scanner.Object()
		node, ok := obj.(*osm.Node)
		if !ok {
			continue
		}
		stats.TotalNodesRead++
		nid := int64(node.ID)
		pt := orb.Point{node.Lon, node.Lat}

		// 1. Way-Geometrie-Koordinate speichern
		if _, needed := neededNodeIDs[nid]; needed {
			coords[nid] = pt
		}

		// 2. Prüfung auf Knotenpunkt-Tags
		tags := node.TagMap()
		refVal, netType, routeType, minZoom := extractJunctionAttributes(tags)
		if refVal != "" {
			stats.JunctionNodesFound++
			stats.JunctionsByType[netType]++

			junctions = append(junctions, NodeJunctionInfo{
				ID:          nid,
				Point:       pt,
				Ref:         refVal,
				NetworkType: netType,
				RouteType:   routeType,
				Name:        tags["name"],
				Operator:    tags["operator"],
				MinZoom:     minZoom,
			})
		}
	}

	stats.NodesResolved = len(coords)
	stats.NodesMissing = len(neededNodeIDs) - stats.NodesResolved

	return coords, junctions
}

// extractJunctionAttributes extrahiert Referenznummer, Netzwerktyp und Zoomstufe für Knotenpunkte.
func extractJunctionAttributes(tags map[string]string) (ref, netType, routeType string, minZoom int) {
	// Priorisierte Auswertung von Knotenpunkt-Tags
	switch {
	// Fahrradknotenpunkte
	case tags["rcn_ref"] != "":
		return tags["rcn_ref"], "rcn", "bicycle", 11
	case tags["lcn_ref"] != "":
		return tags["lcn_ref"], "lcn", "bicycle", 12
	case tags["ncn_ref"] != "":
		return tags["ncn_ref"], "ncn", "bicycle", 9
	case tags["icn_ref"] != "":
		return tags["icn_ref"], "icn", "bicycle", 8

	// Wanderknotenpunkte
	case tags["rwn_ref"] != "":
		return tags["rwn_ref"], "rwn", "hiking", 11
	case tags["lwn_ref"] != "":
		return tags["lwn_ref"], "lwn", "hiking", 12
	case tags["nwn_ref"] != "":
		return tags["nwn_ref"], "nwn", "hiking", 9
	case tags["iwn_ref"] != "":
		return tags["iwn_ref"], "iwn", "hiking", 8

	// Generischer Knotenpunkt mit network:type=node_network
	case tags["network:type"] == "node_network" && tags["ref"] != "":
		net := tags["network"]
		if net == "" {
			net = "rcn"
		}
		rType := "bicycle"
		if strings.Contains(net, "w") || tags["hiking"] == "yes" {
			rType = "hiking"
		}
		return tags["ref"], net, rType, 11
	}

	return "", "", "", 0
}

// calculateRouteMinZoom bestimmt die minimale Zoomstufe basierend auf Netzwerkebene und Routenart.
func calculateRouteMinZoom(network, routeType string, isNodeNetwork bool) int {
	if isNodeNetwork {
		return 11
	}
	net := strings.ToLower(network)
	switch net {
	case "iwn", "icn", "nwn", "ncn":
		return 6
	case "rwn", "rcn":
		return 9
	case "lwn", "lcn":
		return 11
	default:
		if routeType == "mtb" {
			return 11
		}
		return 12
	}
}

// setPropertyIfNotEmpty fügt dem Property-Map einen bereinigten Schlüssel-Wert-Eintrag hinzu, falls der Wert nicht leer ist.
func setPropertyIfNotEmpty(props map[string]interface{}, key, val string) {
	clean := strings.TrimSpace(val)
	if clean != "" {
		props[key] = clean
	}
}

var distRegex = regexp.MustCompile(`^([\d\.,]+)\s*(km|m|miles|mi)?$`)

// parseOSMDistance parst und normalisiert Distanzangaben aus OSM-Tags in Kilometerwerte.
func parseOSMDistance(raw string) float64 {
	raw = strings.TrimSpace(strings.ToLower(raw))
	if raw == "" {
		return 0
	}
	matches := distRegex.FindStringSubmatch(raw)
	if len(matches) < 2 {
		return 0
	}
	numStr := strings.ReplaceAll(matches[1], ",", ".")
	val, err := strconv.ParseFloat(numStr, 64)
	if err != nil {
		return 0
	}
	unit := ""
	if len(matches) >= 3 {
		unit = matches[2]
	}
	switch unit {
	case "m":
		return math.Round((val/1000.0)*100) / 100
	case "miles", "mi":
		return math.Round((val*1.60934)*100) / 100
	default:
		return math.Round(val*100) / 100
	}
}

// printDetailedStatistics gibt einen tabellarischen Ausführungsbericht auf der Konsole aus.
func printDetailedStatistics(stats *RouteStats, inputPath, outputPath string) {
	totalDuration := time.Since(stats.StartTime)

	fmt.Println("\n================================================================================")
	fmt.Println("                 KONTROLLSTATISTIK & BERICHT (v1.3.0)                           ")
	fmt.Println("================================================================================")
	fmt.Printf("Eingabedatei       : %s\n", inputPath)
	fmt.Printf("Ausgabedatei       : %s (%.2f MB)\n", outputPath, float64(stats.OutputFileSize)/(1024*1024))
	fmt.Printf("Gesamtlaufzeit     : %v\n", totalDuration.Round(time.Millisecond))
	fmt.Println("--------------------------------------------------------------------------------")

	fmt.Println("1. LAUFZEITEN NACH DURCHLAUF (PASSES):")
	fmt.Printf("  - Pass 1 (Relationen) : %10v (%4.1f%%)\n", stats.DurationPass1.Round(time.Millisecond), 100*float64(stats.DurationPass1)/float64(totalDuration))
	fmt.Printf("  - Pass 2 (Ways)       : %10v (%4.1f%%)\n", stats.DurationPass2.Round(time.Millisecond), 100*float64(stats.DurationPass2)/float64(totalDuration))
	fmt.Printf("  - Pass 3 (Nodes)      : %10v (%4.1f%%)\n", stats.DurationPass3.Round(time.Millisecond), 100*float64(stats.DurationPass3)/float64(totalDuration))
	fmt.Printf("  - Pass 4 (Export)     : %10v (%4.1f%%)\n", stats.DurationPass4.Round(time.Millisecond), 100*float64(stats.DurationPass4)/float64(totalDuration))
	fmt.Println("--------------------------------------------------------------------------------")

	fmt.Println("2. ELEMENT- & AUFLÖSUNGSSTATISTIK:")
	fmt.Printf("  - Relationen gesamt   : %10d (Routen: %d, davon Knotennetz: %d)\n",
		stats.TotalRelationsRead, stats.ValidRoutesFound, stats.NodeNetworkRoutes)
	fmt.Printf("  - Way-Referenzen      : %10d (Benötigt: %d eindeutig)\n",
		stats.TotalWayMemberRefs, stats.UniqueWayIDsNeeded)
	fmt.Printf("  - Ways aufgelöst      : %10d / %d (%5.2f%%, Nicht im Auszug: %d)\n",
		stats.WaysResolved, stats.UniqueWayIDsNeeded,
		calcPercentage(stats.WaysResolved, stats.UniqueWayIDsNeeded), stats.WaysMissing)
	fmt.Printf("  - Node-Referenzen     : %10d (Benötigt: %d eindeutig)\n",
		stats.TotalNodeMemberRefs, stats.UniqueNodeIDsNeeded)
	fmt.Printf("  - Nodes aufgelöst     : %10d / %d (%5.2f%%, Nicht im Auszug: %d)\n",
		stats.NodesResolved, stats.UniqueNodeIDsNeeded,
		calcPercentage(stats.NodesResolved, stats.UniqueNodeIDsNeeded), stats.NodesMissing)
	fmt.Println("--------------------------------------------------------------------------------")

	fmt.Println("3. KNOTENPUNKT-NETZWERKE (JUNCTION POINTS):")
	fmt.Printf("  - %-25s : %6d\n", "Knotenpunkte gesamt", stats.JunctionNodesFound)
	printSortedMap(stats.JunctionsByType, stats.JunctionNodesFound)
	fmt.Println("--------------------------------------------------------------------------------")

	fmt.Println("4. ROUTENTYPEN (route=*):")
	printSortedMap(stats.RouteTypes, stats.ValidRoutesFound)
	fmt.Println("--------------------------------------------------------------------------------")

	fmt.Println("5. NETZWERKHIERARCHIE (network=*):")
	printSortedMap(stats.NetworkTypes, stats.ValidRoutesFound)
	fmt.Println("--------------------------------------------------------------------------------")

	fmt.Println("6. EXPORT-ERGEBNIS (GeoJSON):")
	fmt.Printf("  - Routen exportiert   : %10d (%5.2f%%)\n", stats.RoutesExported, calcPercentage(stats.RoutesExported, stats.ValidRoutesFound))
	fmt.Printf("  - Knoten exportiert   : %10d\n", stats.JunctionsExported)
	fmt.Printf("  - Routen verworfen    : %10d (Außerhalb Auszug)\n", stats.RoutesSkipped)
	fmt.Printf("  - Liniensegmente      : %10d\n", stats.TotalLineStrings)
	fmt.Printf("  - Koordinatenpunkte   : %10d\n", stats.TotalPointsExported)
	fmt.Printf("  - Gesamtdistanz       : %10.2f km\n", stats.TotalDistanceKm)
	if stats.RoutesExported > 0 {
		fmt.Printf("  - Ø Segmente / Route  : %10.1f\n", float64(stats.TotalLineStrings)/float64(stats.RoutesExported))
		fmt.Printf("  - Ø Länge / Route     : %10.2f km\n", stats.TotalDistanceKm/float64(stats.RoutesExported))
	}
	fmt.Println("================================================================================\n")
}

func calcPercentage(part, total int) float64 {
	if total == 0 {
		return 0.0
	}
	return (float64(part) / float64(total)) * 100.0
}

func printSortedMap(m map[string]int, total int) {
	type kv struct {
		Key   string
		Value int
	}
	var sorted []kv
	for k, v := range m {
		sorted = append(sorted, kv{Key: k, Value: v})
	}
	sort.Slice(sorted, func(i, j int) bool {
		return sorted[i].Value > sorted[j].Value
	})

	for _, item := range sorted {
		pct := calcPercentage(item.Value, total)
		fmt.Printf("  - %-25s : %6d (%5.1f%%)\n", item.Key, item.Value, pct)
	}
}

// parseCommandLine verarbeitet Flags und positionale Parameter robust.
func parseCommandLine() (string, string) {
	var inputFlag, outputFlag string

	flag.StringVar(&inputFlag, "input", "", "Pfad zur OSM PBF-Datei")
	flag.StringVar(&inputFlag, "i", "", "Pfad zur OSM PBF-Datei (Kurzform)")
	flag.StringVar(&outputFlag, "output", "", "Pfad zur GeoJSON-Ausgabedatei")
	flag.StringVar(&outputFlag, "o", "", "Pfad zur GeoJSON-Ausgabedatei (Kurzform)")

	flag.Usage = func() {
		fmt.Fprintf(os.Stderr, "Verwendung:\n")
		fmt.Fprintf(os.Stderr, "  %s [Optionen] <datei.osm.pbf> [ausgabe.geojson]\n", os.Args[0])
		fmt.Fprintf(os.Stderr, "  %s -i <datei.osm.pbf> -o <ausgabe.geojson>\n\n", os.Args[0])
		fmt.Fprintf(os.Stderr, "Optionen:\n")
		flag.PrintDefaults()
	}

	flag.Parse()

	inputPath := inputFlag
	outputPath := outputFlag
	args := flag.Args()

	// Positionsargumente als Fallback/Priorität prüfen
	if inputPath == "" && len(args) > 0 {
		inputPath = args[0]
	}
	if outputPath == "" && len(args) > 1 {
		outputPath = args[1]
	}

	// Validierung der Eingabe
	if inputPath == "" {
		flag.Usage()
		log.Fatalf("\nFehler: Keine PBF-Eingabedatei angegeben.")
	}

	fi, err := os.Stat(inputPath)
	if err != nil || fi.IsDir() {
		log.Fatalf("Fehler: Eingabedatei '%s' existiert nicht oder ist ungültig: %v", inputPath, err)
	}

	// Standardausgabepfad ableiten, falls nicht gesetzt
	if outputPath == "" {
		base := filepath.Base(inputPath)
		ext := filepath.Ext(base)
		if strings.EqualFold(ext, ".pbf") {
			base = strings.TrimSuffix(base, ext)
			if strings.HasSuffix(strings.ToLower(base), ".osm") {
				base = strings.TrimSuffix(base, ".osm")
			}
		}
		outputPath = base + ".geojson"
	}

	return inputPath, outputPath
}
