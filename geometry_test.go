package main

import (
	"reflect"
	"testing"

	"github.com/paulmach/orb"
	"github.com/paulmach/osm"
)

func TestStitchNodeSegments(t *testing.T) {
	tests := []struct {
		name     string
		input    [][]int64
		expected [][]int64
	}{
		{
			name:     "Einfache Vorwärtskette",
			input:    [][]int64{{1, 2}, {2, 3}, {3, 4}},
			expected: [][]int64{{1, 2, 3, 4}},
		},
		{
			name:     "Invertiertes Segment (Rückwärts digitalisiert)",
			input:    [][]int64{{1, 2}, {3, 2}, {3, 4}},
			expected: [][]int64{{1, 2, 3, 4}},
		},
		{
			name:     "Verkettung am Anfang (Kopf-an-Kopf)",
			input:    [][]int64{{2, 3}, {2, 1}},
			expected: [][]int64{{1, 2, 3}},
		},
		{
			name:     "Geschlossener Rundkurs (Loop)",
			input:    [][]int64{{1, 2}, {2, 3}, {3, 1}},
			expected: [][]int64{{1, 2, 3, 1}},
		},
		{
			name:     "Getrennte Linienzüge (Disjoint Segments)",
			input:    [][]int64{{1, 2}, {2, 3}, {10, 11}, {11, 12}},
			expected: [][]int64{{1, 2, 3}, {10, 11, 12}},
		},
		{
			name:     "Einzelnes Segment",
			input:    [][]int64{{1, 2, 3}},
			expected: [][]int64{{1, 2, 3}},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := stitchNodeSegments(tt.input)
			if !reflect.DeepEqual(got, tt.expected) {
				t.Errorf("stitchNodeSegments() = %v, erwartet: %v", got, tt.expected)
			}
		})
	}
}

func TestExtractJunctionAttributes_MultiNetwork(t *testing.T) {
	tags := map[string]string{
		"rcn_ref":  "12",
		"rwn_ref":  "42",
		"rcn_name": "Knoten A",
		"ele":      "85",
	}
	pt := orb.Point{7.0, 51.0}

	juncs := extractJunctionAttributes(tags, 1001, pt)

	if len(juncs) != 2 {
		t.Fatalf("Erwartet: 2 Junctions (Rad + Wandern), erhalten: %d", len(juncs))
	}

	bikeFound := false
	hikeFound := false

	for _, j := range juncs {
		if j.RouteType == "bicycle" && j.Ref == "12" && j.NetworkType == "rcn" {
			bikeFound = true
			if j.Elevation != "85" || j.MinZoom != 11 {
				t.Errorf("Unerwartete Rad-Attribute: %+v", j)
			}
		}
		if j.RouteType == "hiking" && j.Ref == "42" && j.NetworkType == "rwn" {
			hikeFound = true
			if j.MinZoom != 11 {
				t.Errorf("Unerwarteter Wander-MinZoom: %d", j.MinZoom)
			}
		}
	}

	if !bikeFound || !hikeFound {
		t.Errorf("Dualer Knotenpunkt wurde nicht vollständig aufgespalten: %+v", juncs)
	}
}

func TestExtractJunctionAttributes_GenericFallback(t *testing.T) {
	tags := map[string]string{
		"network:type": "node_network",
		"ref":          "07",
		"hiking":       "yes",
	}
	pt := orb.Point{7.1, 51.1}

	juncs := extractJunctionAttributes(tags, 1002, pt)

	if len(juncs) != 1 {
		t.Fatalf("Erwartet: 1 Fallback-Junction, erhalten: %d", len(juncs))
	}

	if juncs[0].RouteType != "hiking" || juncs[0].NetworkType != "rwn" {
		t.Errorf("Fallback für Wanderknoten fehlgeschlagen: %+v", juncs[0])
	}
}

func TestExtractJunctionAttributes_HorseAndSkate(t *testing.T) {
	tags := map[string]string{
		"ihn_ref": "H1",
		"nin_ref": "S9",
	}
	pt := orb.Point{7.2, 51.2}

	juncs := extractJunctionAttributes(tags, 1003, pt)
	if len(juncs) != 2 {
		t.Fatalf("Erwartet: 2 Junctions (Reiten + Skaten), erhalten: %d", len(juncs))
	}

	if juncs[0].RouteType != "horse" || juncs[0].NetworkType != "ihn" || juncs[0].MinZoom != 8 {
		t.Errorf("Unerwarteter Reitknoten: %+v", juncs[0])
	}

	if juncs[1].RouteType != "inline_skates" || juncs[1].NetworkType != "nin" || juncs[1].MinZoom != 9 {
		t.Errorf("Unerwarteter Skateknoten: %+v", juncs[1])
	}
}

func TestExtractJunctionAttributes_IgnoreGuidepostWithoutNodeNetwork(t *testing.T) {
	pt := orb.Point{8.7, 51.7}

	guidepostTags := []map[string]string{
		{
			"tourism":     "information",
			"information": "guidepost",
			"lcn":         "yes",
			"network":     "lcn",
			"ref":         "42PB1580-2",
		},
		{
			"lcn":     "yes",
			"network": "lcn",
			"ref":     "40sg039;40002628-1",
		},
		{
			"rcn": "yes",
			"ref": "93",
		},
	}

	for i, tags := range guidepostTags {
		juncs := extractJunctionAttributes(tags, int64(2000+i), pt)
		if len(juncs) != 0 {
			t.Errorf("Fall %d: Wegweiser ohne node_network darf keine Junction erzeugen, erhalten: %+v", i, juncs)
		}
	}
}

func TestIsPotentialJunction(t *testing.T) {
	tests := []struct {
		name     string
		tags     osm.Tags
		expected bool
	}{
		{"rcn_ref Knoten", osm.Tags{{Key: "rcn_ref", Value: "12"}}, true},
		{"ihn_ref Reitknoten", osm.Tags{{Key: "ihn_ref", Value: "H1"}}, true},
		{"Explizites node_network", osm.Tags{{Key: "network:type", Value: "node_network"}, {Key: "ref", Value: "07"}}, true},
		{"Wegweiser lcn+ref ohne node_network", osm.Tags{{Key: "lcn", Value: "yes"}, {Key: "ref", Value: "42PB1580-2"}}, false},
		{"Bahnhof uic_ref", osm.Tags{{Key: "uic_ref", Value: "8000105"}}, false},
		{"Explizites basic_network", osm.Tags{{Key: "network:type", Value: "basic_network"}, {Key: "ref", Value: "12"}}, false},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := isPotentialJunction(&osm.Node{Tags: tt.tags})
			if got != tt.expected {
				t.Errorf("isPotentialJunction() = %v, erwartet: %v", got, tt.expected)
			}
		})
	}
}

func TestIsNodeNetworkRelation(t *testing.T) {
	tests := []struct {
		name     string
		tags     map[string]string
		from     string
		to       string
		ref      string
		note     string
		expected bool
	}{
		{
			name:     "EuroVelo mit icn_ref kein Knotennetz",
			tags:     map[string]string{"network": "icn", "icn_ref": "EV4"},
			ref:      "EV4",
			expected: false,
		},
		{
			name:     "D-Netz mit ncn_ref kein Knotennetz",
			tags:     map[string]string{"network": "ncn", "ncn_ref": "D8"},
			ref:      "D8",
			expected: false,
		},
		{
			name:     "Kurze Ortsnamen in from/to kein Knotennetz",
			tags:     map[string]string{"network": "rcn"},
			from:     "Bonn",
			to:       "Ulm",
			expected: false,
		},
		{
			name:     "Jahresbereich in note kein Knotennetz",
			tags:     map[string]string{"network": "rcn"},
			note:     "2024-2025",
			expected: false,
		},
		{
			name:     "Explizites basic_network schlägt Heuristik",
			tags:     map[string]string{"network": "rcn", "network:type": "basic_network"},
			from:     "01",
			to:       "02",
			expected: false,
		},
		{
			name:     "Explizites node_network",
			tags:     map[string]string{"network": "rcn", "network:type": "node_network"},
			expected: true,
		},
		{
			name:     "Regionales Knotennetz über from/to Ziffern",
			tags:     map[string]string{"network": "rcn"},
			from:     "01",
			to:       "02",
			expected: true,
		},
		{
			name:     "Regionales Knotennetz über note mit Gedankenstrich",
			tags:     map[string]string{"network": "rwn"},
			note:     "12 – 34",
			expected: true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := isNodeNetworkRelation(tt.tags, tt.from, tt.to, tt.ref, tt.note)
			if got != tt.expected {
				t.Errorf("isNodeNetworkRelation() = %v, erwartet: %v", got, tt.expected)
			}
		})
	}
}

func TestAssembleRouteGeometry_MissingNodeHandling(t *testing.T) {
	wayIDs := []int64{100}
	wayNodeMap := map[int64][]int64{
		100: {1, 2, 999, 3, 4}, // Node 999 fehlt in den Koordinaten
	}
	nodeCoords := map[int64]orb.Point{
		1: {7.0, 51.0},
		2: {7.01, 51.01},
		3: {7.05, 51.05},
		4: {7.06, 51.06},
	}

	geom, origSegs, stitchedCount, totalPts := assembleRouteGeometry(wayIDs, wayNodeMap, nodeCoords)

	if geom == nil {
		t.Fatal("Geometrie darf trotz fehlendem Zwischenpunkt nicht nil sein")
	}

	// Es müssen 2 Subsegmente ([1,2] und [3,4]) entstanden sein
	if origSegs != 2 || stitchedCount != 2 || totalPts != 4 {
		t.Errorf("Erwartet: 2 Segmente und 4 Punkte, erhalten: segs=%d, stitched=%d, pts=%d",
			origSegs, stitchedCount, totalPts)
	}

	ml, ok := geom.(orb.MultiLineString)
	if !ok || len(ml) != 2 {
		t.Errorf("Erwartet: orb.MultiLineString mit 2 Linien, erhalten: %T mit %d", geom, len(ml))
	}
}

func TestBuildPisteWaysets(t *testing.T) {
	wayNodeMap := map[int64][]int64{
		10: {1, 2, 3},
		20: {3, 4, 5},       // Verbunden mit Way 10 (gleiche Attribute)
		30: {100, 101, 102}, // Getrenntes Skigebiet, gleicher Name "Talabfahrt"
		40: {5, 6},          // Verbunden mit Way 20, aber andere Schwierigkeit
	}

	keyEasy := pisteWaysetKey{pisteType: "downhill", pisteDifficulty: "easy", name: "Talabfahrt"}
	keyHard := pisteWaysetKey{pisteType: "downhill", pisteDifficulty: "advanced", name: "Talabfahrt"}

	entries := []pisteWayEntry{
		{wayID: 20, key: keyEasy},
		{wayID: 10, key: keyEasy},
		{wayID: 30, key: keyEasy},
		{wayID: 40, key: keyHard},
	}

	waysets := buildPisteWaysets(entries, wayNodeMap)

	if len(waysets) != 3 {
		t.Fatalf("Erwartet: 3 Waysets, erhalten: %d (%+v)", len(waysets), waysets)
	}

	if waysets[0].ID != 10 || !reflect.DeepEqual(waysets[0].WayIDs, []int64{10, 20}) || waysets[0].OSMType != "way" {
		t.Errorf("Wayset 0 unerwartet: %+v", waysets[0])
	}
	if waysets[1].ID != 30 || !reflect.DeepEqual(waysets[1].WayIDs, []int64{30}) {
		t.Errorf("Wayset 1 unerwartet: %+v", waysets[1])
	}
	if waysets[2].ID != 40 || waysets[2].PisteDifficulty != "advanced" {
		t.Errorf("Wayset 2 unerwartet: %+v", waysets[2])
	}
}

func TestResolveRouteRelations_InheritanceHybridAndMultiMode(t *testing.T) {
	relStore := map[int64]*rawRelation{
		1: {
			relType:    "superroute",
			routeTypes: []string{"bicycle"},
			info: RouteInfo{
				ID:      1,
				Ref:     "EV15",
				Name:    "Rheinradweg",
				Network: "icn",
				Colour:  "blue",
				State:   "proposed",
			},
			subRelIDs: []int64{2},
		},
		2: {
			relType:    "route",
			routeTypes: []string{"bicycle"},
			info: RouteInfo{
				ID:      2,
				Ref:     "D8",
				Name:    "Etappe NRW",
				Network: "ncn",
				WayIDs:  []int64{100, 101}, // 100 in Sub-Rel 3, 101 verwaist -> hybride Superroute
			},
			subRelIDs: []int64{3},
		},
		3: {
			relType:    "route",
			routeTypes: []string{"hiking", "bicycle"},
			info: RouteInfo{
				ID:      3,
				Ref:     "E1",
				Network: "rcn",
				State:   "alternate",
				WayIDs:  []int64{100},
			},
		},
	}

	stats := newRouteStats()
	routes, neededWays, _ := resolveRouteRelations(relStore, stats)

	if stats.SuperroutesFound != 2 || stats.HybridSuperroutes != 1 {
		t.Fatalf("Superrouten-Zähler unerwartet: super=%d, hybrid=%d", stats.SuperroutesFound, stats.HybridSuperroutes)
	}

	// Erwartet: Hybride Rel 2 (Way 101, bicycle) + Rel 3 (Way 100, bicycle) + Rel 3 (Way 100, hiking) = 3 Einträge
	if len(routes) != 3 {
		t.Fatalf("Erwartet: 3 Routen-Einträge, erhalten: %d (%+v)", len(routes), routes)
	}

	if len(neededWays) != 2 {
		t.Fatalf("Erwartet: 2 eindeutige Ways, erhalten: %d", len(neededWays))
	}

	// Hybride Rel 2 exportiert nur verwaisten Way 101 und erbt von Rel 1
	if routes[0].ID != 2 || !reflect.DeepEqual(routes[0].WayIDs, []int64{101}) || routes[0].SuperrouteRef != "EV15" || routes[0].State != "proposed" {
		t.Errorf("Hybride Superroute unerwartet: %+v", routes[0])
	}

	// Rel 3: BFS-Reihenfolge (Eltern Rel 2 vor Großeltern Rel 1), restriktiver State "proposed" setzt sich durch
	if routes[1].ID != 3 || routes[1].RouteType != "bicycle" || routes[1].SuperrouteRef != "D8; EV15" || routes[1].Colour != "blue" || routes[1].State != "proposed" {
		t.Errorf("Multi-Mode Route 3 (bicycle) unerwartet: %+v", routes[1])
	}
	if routes[2].ID != 3 || routes[2].RouteType != "hiking" || routes[2].SuperrouteRef != "D8; EV15" {
		t.Errorf("Multi-Mode Route 3 (hiking) unerwartet: %+v", routes[2])
	}
}

func TestBackfillRelationPisteMetadata(t *testing.T) {
	routes := []RouteInfo{
		{
			ID:        500,
			RouteType: "piste",
			WayIDs:    []int64{10, 11},
		},
	}
	wayMeta := map[int64]pisteMeta{
		11: {
			pisteType:       "nordic",
			pisteDifficulty: "easy",
			pisteGrooming:   "classic+skating",
		},
	}

	backfillRelationPisteMetadata(routes, wayMeta)

	if routes[0].PisteType != "nordic" || routes[0].PisteDifficulty != "easy" || routes[0].PisteGrooming != "classic+skating" {
		t.Errorf("Piste-Backfill fehlgeschlagen: %+v", routes[0])
	}
}

func TestJoinUnique(t *testing.T) {
	input := []string{"EV15", "D3", "EV15", "", "  ", "D3", "R1"}
	expected := "EV15; D3; R1"
	got := joinUnique(input, "; ")
	if got != expected {
		t.Errorf("joinUnique() = %q, erwartet: %q", got, expected)
	}
}
