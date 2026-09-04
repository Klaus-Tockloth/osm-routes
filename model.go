package main

import (
	"time"

	"github.com/paulmach/orb"
)

// RouteInfo speichert Attribute und Way-IDs einer Routen-Relation.
type RouteInfo struct {
	ID                 int64
	RouteType          string
	Network            string
	Ref                string
	Name               string
	Note               string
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

	// Superrouten-Attribute (geerbt von übergeordneten Relationen)
	SuperrouteRef     string
	SuperrouteName    string
	SuperrouteNetwork string
}

// NodeJunctionInfo speichert Metadaten eines physischen Knotenpunkts.
type NodeJunctionInfo struct {
	ID          int64
	Point       orb.Point
	Ref         string
	NetworkType string // z. B. rcn, rwn, lcn, lwn, rhn, rin
	RouteType   string // z. B. bicycle, hiking, horse, inline_skates
	Name        string
	Operator    string
	Elevation   string
	MinZoom     int
}

// RouteStats aggregiert Verarbeitungsmetriken.
type RouteStats struct {
	StartTime time.Time

	// Pass 1: Relationen
	DurationPass1      time.Duration
	TotalRelationsRead int
	ValidRoutesFound   int
	SuperroutesFound   int // Relationen mit Sub-Relationen (Attribute vererbt, nicht als Geometrie exportiert)
	LeafRoutesFound    int // Tatsächlich exportierte Routen-Relationen mit eigenen Wegen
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

	// Pass 4: Export & Synthese
	DurationPass4        time.Duration
	RoutesExported       int
	RoutesSkipped        int
	JunctionsExported    int
	OriginalWaySegments  int
	StitchedLineStrings  int
	TotalPointsExported  int
	TotalDistanceKm      float64
	RoutesOutputFileSize int64
	JunctsOutputFileSize int64
}

// segment repräsentiert ein geordnetes Teilstück von Node-IDs für das Chaining.
type segment struct {
	nodes []int64
	used  bool
}

// rawRelation speichert Zwischendaten von Relationen zur hierarchischen Auflösung.
type rawRelation struct {
	info      RouteInfo
	subRelIDs []int64
}

// newRouteStats initialisiert einen neuen Statistik-Container.
func newRouteStats() *RouteStats {
	return &RouteStats{
		StartTime:       time.Now(),
		RouteTypes:      make(map[string]int),
		NetworkTypes:    make(map[string]int),
		JunctionsByType: make(map[string]int),
	}
}
