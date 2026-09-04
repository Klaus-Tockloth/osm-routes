package main

import (
	"reflect"
	"testing"

	"github.com/paulmach/orb"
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

func TestJoinUnique(t *testing.T) {
	input := []string{"EV15", "D3", "EV15", "", "  ", "D3", "R1"}
	expected := "EV15; D3; R1"
	got := joinUnique(input, "; ")
	if got != expected {
		t.Errorf("joinUnique() = %q, erwartet: %q", got, expected)
	}
}
