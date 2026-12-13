package main

import (
	"bufio"
	"os"
	"path/filepath"
	"testing"

	"github.com/paulmach/orb"
	"github.com/paulmach/orb/geojson"
)

func TestFormatBBox(t *testing.T) {
	tests := []struct {
		name     string
		bound    orb.Bound
		expected string
	}{
		{
			name: "Standard-Route nach außen gerundet",
			bound: orb.Bound{
				Min: orb.Point{8.3685212, 49.9138225},
				Max: orb.Point{9.0299739, 50.0180089},
			},
			expected: "8.3685,49.9138,9.0300,50.0181",
		},
		{
			name: "Negatives Null-Artefakt normalisieren",
			bound: orb.Bound{
				Min: orb.Point{-0.00004, -0.00004},
				Max: orb.Point{-0.00001, -0.00001},
			},
			expected: "-0.0001,-0.0001,0.0000,0.0000",
		},
		{
			name: "Leere Bounding-Box",
			bound: orb.Bound{
				Min: orb.Point{1, 1},
				Max: orb.Point{-1, -1},
			},
			expected: "",
		},
		{
			name: "Weltgrenzen klammern",
			bound: orb.Bound{
				Min: orb.Point{-180.00001, -90.00001},
				Max: orb.Point{180.00001, 90.00001},
			},
			expected: "-180.0000,-90.0000,180.0000,90.0000",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := formatBBox(tt.bound)
			if got != tt.expected {
				t.Errorf("formatBBox(%+v) = %q, erwartet: %q", tt.bound, got, tt.expected)
			}
		})
	}
}

func TestWriteRoutesStream_ExportsOsmIDBBoxAndMetadata(t *testing.T) {
	outPath := filepath.Join(t.TempDir(), "routes.jsonl")

	routes := []RouteInfo{
		{
			ID:             2281,
			OSMType:        "relation",
			RouteType:      "bicycle",
			Network:        "rcn",
			Ref:            "14",
			Name:           "Südhessen-Route 14",
			SuperrouteName: "Südhessen-Netz",
			Description:    "Trebur -> Groß-Gerau -> Ringheim",
			From:           "Trebur",
			To:             "Ringheim",
			WayIDs:         []int64{10},
		},
		{
			ID:              5500,
			OSMType:         "way",
			RouteType:       "piste",
			PisteType:       "downhill",
			PisteDifficulty: "intermediate",
			Name:            "Talabfahrt",
			WayIDs:          []int64{20},
		},
	}

	wayNodeMap := map[int64][]int64{
		10: {1, 2},
		20: {3, 4},
	}
	nodeCoords := map[int64]orb.Point{
		1: {8.3685212, 49.9176354},
		2: {9.0299739, 49.9274837},
		3: {11.10101, 47.42102},
		4: {11.11209, 47.43208},
	}

	stats := newRouteStats()
	if err := writeRoutesStream(outPath, routes, wayNodeMap, nodeCoords, stats); err != nil {
		t.Fatalf("writeRoutesStream fehlgeschlagen: %v", err)
	}

	f, err := os.Open(outPath)
	if err != nil {
		t.Fatalf("Ausgabedatei konnte nicht geöffnet werden: %v", err)
	}
	defer func() { _ = f.Close() }()

	var features []*geojson.Feature
	scanner := bufio.NewScanner(f)
	for scanner.Scan() {
		feat, unmarshalErr := geojson.UnmarshalFeature(scanner.Bytes())
		if unmarshalErr != nil {
			t.Fatalf("GeoJSONL-Zeile ungültig: %v", unmarshalErr)
		}
		features = append(features, feat)
	}
	if err := scanner.Err(); err != nil {
		t.Fatalf("Lesen der Ausgabedatei fehlgeschlagen: %v", err)
	}

	if len(features) != 2 {
		t.Fatalf("Erwartet: 2 Features, erhalten: %d", len(features))
	}

	p0 := features[0].Properties
	if p0["osm_id"] != "2281" {
		t.Errorf("Feature 0 osm_id = %v, erwartet: 2281", p0["osm_id"])
	}
	if p0["bbox"] != "8.3685,49.9176,9.0300,49.9275" {
		t.Errorf("Feature 0 bbox = %v, erwartet: 8.3685,49.9176,9.0300,49.9275", p0["bbox"])
	}
	if p0["description"] != "Trebur -> Groß-Gerau -> Ringheim" {
		t.Errorf("Feature 0 description = %v", p0["description"])
	}
	if p0["superroute_name"] != "Südhessen-Netz" {
		t.Errorf("Feature 0 superroute_name = %v", p0["superroute_name"])
	}

	p1 := features[1].Properties
	if p1["osm_id"] != "w5500" {
		t.Errorf("Feature 1 osm_id = %v, erwartet: w5500", p1["osm_id"])
	}
	if p1["bbox"] != "11.1010,47.4210,11.1121,47.4321" {
		t.Errorf("Feature 1 bbox = %v, erwartet: 11.1010,47.4210,11.1121,47.4321", p1["bbox"])
	}
}
