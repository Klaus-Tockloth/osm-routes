package main

import (
	"testing"
)

func TestSanitizeJunctionName(t *testing.T) {
	tests := []struct {
		name     string
		rawName  string
		ref      string
		expected string
	}{
		// --- Synthetische Testfälle ---
		{
			name:     "Identisch mit Ref",
			rawName:  "42",
			ref:      "42",
			expected: "",
		},
		{
			name:     "Reines deutsches Schlüsselwort",
			rawName:  "Knotenpunkt",
			ref:      "12",
			expected: "",
		},
		{
			name:     "Reines niederländisches Schlüsselwort mit Punkt",
			rawName:  "Knp.",
			ref:      "05",
			expected: "",
		},
		{
			name:     "Reines französisches Schlüsselwort",
			rawName:  "point-nœud",
			ref:      "88",
			expected: "",
		},
		{
			name:     "Präfix mit Trennzeichen und Name",
			rawName:  "Knotenpunkt: Marktplatz",
			ref:      "12",
			expected: "Marktplatz",
		},
		{
			name:     "Präfix mit Ref und Name",
			rawName:  "Knotenpunkt 12 Marktplatz",
			ref:      "12",
			expected: "Marktplatz",
		},
		{
			name:     "Name mit nachgestellter Ref in Klammern",
			rawName:  "Kirchplatz (12)",
			ref:      "12",
			expected: "Kirchplatz",
		},
		{
			name:     "Name mit nachgestelltem Knooppunt-Suffix",
			rawName:  "Dorfmitte - Knooppunt 45",
			ref:      "45",
			expected: "Dorfmitte",
		},
		{
			name:     "Führende Klammer mit Ref",
			rawName:  "(12) Hauptbahnhof",
			ref:      "12",
			expected: "Hauptbahnhof",
		},
		{
			name:     "Leere Eingaben",
			rawName:  "   ",
			ref:      "01",
			expected: "",
		},

		// --- Reale NRW Testfälle ---
		{
			name:     "NRW: Fahrradknotenpunkt ohne Leerzeichen an Ziffer",
			rawName:  "Fahrradknotenpunkt02",
			ref:      "1",
			expected: "",
		},
		{
			name:     "NRW: Fahrradknotenpunkt mit anderer Nummer",
			rawName:  "Fahrradknotenpunkt52",
			ref:      "1",
			expected: "",
		},
		{
			name:     "NRW: Radknotenpunkt mit gleicher Nummer",
			rawName:  "Radknotenpunkt 11",
			ref:      "11",
			expected: "",
		},
		{
			name:     "NRW: Valider Stationsname mit Abkürzung",
			rawName:  "Bf. Rheinberg",
			ref:      "10",
			expected: "Bf. Rheinberg",
		},
		{
			name:     "NRW: Sehr kurzer Ortsname (Gemeinde Bedburg-Hau/Kleve)",
			rawName:  "Mehr",
			ref:      "70",
			expected: "Mehr",
		},
		{
			name:     "NRW: Kombinierter Orts- und Funktionsname",
			rawName:  "Preußenhafen, Lünen",
			ref:      "20",
			expected: "Preußenhafen, Lünen",
		},
		{
			name:     "NRW: Name mit Attributen",
			rawName:  "Marktplatz Erholungsort Elten",
			ref:      "25",
			expected: "Marktplatz Erholungsort Elten",
		},
		{
			name:     "NRW: Name mit Bindestrich-Details",
			rawName:  "Eltenberg Kuckucksdahl/Wild",
			ref:      "08",
			expected: "Eltenberg Kuckucksdahl/Wild",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := sanitizeJunctionName(tt.rawName, tt.ref)
			if got != tt.expected {
				t.Errorf("sanitizeJunctionName(%q, %q) = %q; erwartet: %q", tt.rawName, tt.ref, got, tt.expected)
			}
		})
	}
}

func TestNormalizeOSMCSymbol(t *testing.T) {
	tests := []struct {
		name      string
		rawSymbol string
		expected  string
		valid     bool
	}{
		// --- Synthetische Testfälle ---
		{
			name:      "Minimaler valider 2-Teiler",
			rawSymbol: "red:white",
			expected:  "red:white",
			valid:     true,
		},
		{
			name:      "Standard 3-Teiler",
			rawSymbol: "blue:white:blue_bar",
			expected:  "blue:white:blue_bar",
			valid:     true,
		},
		{
			name:      "Standard 5-Teiler mit Text",
			rawSymbol: "black:white:black_dot:A:white",
			expected:  "black:white:black_dot:A:white",
			valid:     true,
		},
		{
			name:      "Semikolon-Liste: Erstes Element valide",
			rawSymbol: "invalid;red:white:red_bar",
			expected:  "red:white:red_bar",
			valid:     true,
		},
		{
			name:      "Ungültig: Fehlende Pflichtfarbe",
			rawSymbol: ":white:red_bar",
			expected:  "",
			valid:     false,
		},
		{
			name:      "Ungültig: Zu viele Segmente",
			rawSymbol: "red:white:bar:sub:text:color:extra",
			expected:  "",
			valid:     false,
		},
		{
			name:      "Ungültig: Leerzeichen in Farbfeld",
			rawSymbol: "dark red:white:bar",
			expected:  "",
			valid:     false,
		},

		// --- Reale NRW Testfälle ---
		{
			name:      "NRW: Trailing Colon bei aqua",
			rawSymbol: "aqua:aqua::E6:",
			expected:  "aqua:aqua::E6",
			valid:     true,
		},
		{
			name:      "NRW: 6-Teiler mit Unicode-Kreis",
			rawSymbol: "black:black_rectangle:○:white",
			expected:  "black:black_rectangle:○:white",
			valid:     true,
		},
		{
			name:      "NRW: Trailing Colons am Ende",
			rawSymbol: "black:black_frame:black_hiker:::",
			expected:  "black:black_frame:black_hiker",
			valid:     true,
		},
		{
			name:      "NRW: Komplexe 5-Segment Markierung",
			rawSymbol: "yellow:white:white_rectangle:=:black",
			expected:  "yellow:white:white_rectangle:=:black",
			valid:     true,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := normalizeOSMCSymbol(tt.rawSymbol)
			if ok != tt.valid {
				t.Fatalf("normalizeOSMCSymbol(%q) valid = %v; erwartet: %v", tt.rawSymbol, ok, tt.valid)
			}
			if got != tt.expected {
				t.Errorf("normalizeOSMCSymbol(%q) = %q; erwartet: %q", tt.rawSymbol, got, tt.expected)
			}
		})
	}
}

func TestParseOSMDistance(t *testing.T) {
	tests := []struct {
		name     string
		input    string
		expected float64
	}{
		{"Kilometer Standard", "12.5 km", 12.5},
		{"Kilometer ohne Leerzeichen", "15km", 15.0},
		{"Kilometer mit Komma", "24,8 km", 24.8},
		{"Meter Umrechnung", "750 m", 0.75},
		{"Meilen Umrechnung", "10 miles", 16.09},
		{"Kurzzeichen Meilen", "5 mi", 8.05},
		{"Reine Zahl", "42.2", 42.2},
		{"Ungültiger Text", "rundweg", 0.0},
		{"Leerstring", "", 0.0},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := parseOSMDistance(tt.input)
			if got != tt.expected {
				t.Errorf("parseOSMDistance(%q) = %v; erwartet: %v", tt.input, got, tt.expected)
			}
		})
	}
}

func TestCalculateRouteMinZoom(t *testing.T) {
	tests := []struct {
		name          string
		network       string
		superNetwork  string
		routeType     string
		isNodeNetwork bool
		expected      int
	}{
		{"Internationaler Wanderweg", "iwn", "", "hiking", false, 6},
		{"Nationaler Radweg D-Netz", "ncn", "", "bicycle", false, 6},
		{"Regionaler Radweg", "rcn", "", "bicycle", false, 9},
		{"Lokaler Wanderweg", "lwn", "", "hiking", false, 11},
		{"Knotennetzwerk Vorrang", "rcn", "", "bicycle", true, 11},
		{"Superroute Vererbung ncn auf rcn", "rcn", "ncn", "bicycle", false, 6},
		{"Unbekanntes Netzwerk MTB", "", "", "mtb", false, 11},
		{"Unbekanntes Netzwerk Standard", "", "", "hiking", false, 12},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := calculateRouteMinZoom(tt.network, tt.superNetwork, tt.routeType, tt.isNodeNetwork)
			if got != tt.expected {
				t.Errorf("calculateRouteMinZoom(%q, %q, %q, %v) = %d; erwartet: %d",
					tt.network, tt.superNetwork, tt.routeType, tt.isNodeNetwork, got, tt.expected)
			}
		})
	}
}
