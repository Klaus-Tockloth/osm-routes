package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"strconv"
	"strings"

	"github.com/paulmach/orb"
	"github.com/paulmach/orb/geo"
	"github.com/paulmach/orb/geojson"
)

// writeRoutesStream exportiert zusammengesetzte Routen fortlaufend in eine .jsonl-Datei.
func writeRoutesStream(outPath string, routes []RouteInfo, wayNodeMap map[int64][]int64, nodeCoords map[int64]orb.Point, stats *RouteStats) error {
	rFile, err := os.Create(outPath)
	if err != nil {
		return fmt.Errorf("datei %s konnte nicht erstellt werden: %w", outPath, err)
	}
	defer func() { _ = rFile.Close() }()

	rBuf := bufio.NewWriterSize(rFile, 1024*1024)
	rEnc := json.NewEncoder(rBuf)

	for i := range routes {
		route := &routes[i]

		geom, origCount, stitchedCount, totalPts := assembleRouteGeometry(route.WayIDs, wayNodeMap, nodeCoords)
		if geom == nil {
			stats.RoutesSkipped++
			continue
		}

		lengthMeters := geo.Length(geom)
		lengthKm := math.Round((lengthMeters/1000.0)*100) / 100
		stats.TotalDistanceKm += lengthKm
		minZoom := calculateRouteMinZoom(route.Network, route.SuperrouteNetwork, route.RouteType, route.IsNodeNetwork)

		osmID := strconv.FormatInt(route.ID, 10)
		if route.OSMType == "way" {
			osmID = "w" + osmID
		}

		feat := geojson.NewFeature(geom)
		feat.Properties["feature_type"] = "route"
		feat.Properties["osm_id"] = osmID
		feat.Properties["route"] = route.RouteType
		feat.Properties["network"] = route.Network
		feat.Properties["is_node_network"] = route.IsNodeNetwork
		feat.Properties["minzoom"] = minZoom
		feat.Properties["length_km"] = lengthKm
		setPropertyIfNotEmpty(feat.Properties, "bbox", formatBBox(geom.Bound()))
		setPropertyIfNotEmpty(feat.Properties, "ref", route.Ref)

		setPropertyIfNotEmpty(feat.Properties, "name", route.Name)
		setPropertyIfNotEmpty(feat.Properties, "note", route.Note)
		setPropertyIfNotEmpty(feat.Properties, "superroute_ref", route.SuperrouteRef)
		setPropertyIfNotEmpty(feat.Properties, "superroute_name", route.SuperrouteName)
		setPropertyIfNotEmpty(feat.Properties, "superroute_network", route.SuperrouteNetwork)
		setPropertyIfNotEmpty(feat.Properties, "symbol", route.Symbol)
		setPropertyIfNotEmpty(feat.Properties, "colour", route.Colour)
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
		setPropertyIfNotEmpty(feat.Properties, "piste_type", route.PisteType)
		setPropertyIfNotEmpty(feat.Properties, "piste_difficulty", route.PisteDifficulty)
		setPropertyIfNotEmpty(feat.Properties, "piste_grooming", route.PisteGrooming)
		setPropertyIfNotEmpty(feat.Properties, "website", route.Website)
		setPropertyIfNotEmpty(feat.Properties, "wikidata", route.Wikidata)
		setPropertyIfNotEmpty(feat.Properties, "wikipedia", route.Wikipedia)

		if route.OfficialDistanceKm > 0 {
			feat.Properties["official_distance_km"] = route.OfficialDistanceKm
		} else {
			setPropertyIfNotEmpty(feat.Properties, "distance", route.OfficialDistance)
		}

		if err := rEnc.Encode(feat); err != nil {
			return fmt.Errorf("schreiben des Route-Features fehlgeschlagen: %w", err)
		}

		stats.RoutesExported++
		stats.OriginalWaySegments += origCount
		stats.StitchedLineStrings += stitchedCount
		stats.TotalPointsExported += totalPts
	}

	if err := rBuf.Flush(); err != nil {
		return fmt.Errorf("leeren des Route-Buffers fehlgeschlagen: %w", err)
	}

	return nil
}

// writeJunctionsStream exportiert Knotenpunkt-Features fortlaufend in eine .jsonl-Datei.
func writeJunctionsStream(outPath string, junctionNodes []NodeJunctionInfo, stats *RouteStats) error {
	jFile, err := os.Create(outPath)
	if err != nil {
		return fmt.Errorf("datei %s konnte nicht erstellt werden: %w", outPath, err)
	}
	defer func() { _ = jFile.Close() }()

	jBuf := bufio.NewWriterSize(jFile, 1024*1024)
	jEnc := json.NewEncoder(jBuf)

	for i := range junctionNodes {
		junc := &junctionNodes[i]

		feat := geojson.NewFeature(junc.Point)
		feat.Properties["feature_type"] = "junction"
		feat.Properties["osm_id"] = strconv.FormatInt(junc.ID, 10)
		feat.Properties["ref"] = junc.Ref
		feat.Properties["network"] = junc.NetworkType
		feat.Properties["route"] = junc.RouteType
		feat.Properties["minzoom"] = junc.MinZoom

		setPropertyIfNotEmpty(feat.Properties, "name", junc.Name)
		setPropertyIfNotEmpty(feat.Properties, "operator", junc.Operator)
		setPropertyIfNotEmpty(feat.Properties, "ele", junc.Elevation)

		if err := jEnc.Encode(feat); err != nil {
			return fmt.Errorf("schreiben des Junction-Features fehlgeschlagen: %w", err)
		}
		stats.JunctionsExported++
	}

	if err := jBuf.Flush(); err != nil {
		return fmt.Errorf("leeren des Junction-Buffers fehlgeschlagen: %w", err)
	}

	return nil
}

// calculateRouteMinZoom bestimmt die minimale Zoomstufe über exaktes Token-Matching der Netzwerkebene.
func calculateRouteMinZoom(network, superNetwork, routeType string, isNodeNetwork bool) int {
	if isNodeNetwork {
		return 11
	}

	netScore := func(net string) int {
		best := 12
		for _, tok := range extractNetworkTokens(net) {
			score := 12
			switch tok {
			case "iwn", "icn", "ihn", "iin", "nwn", "ncn", "nhn", "nin":
				score = 6
			case "rwn", "rcn", "rhn", "rin":
				score = 9
			case "lwn", "lcn", "lhn", "lin":
				score = 11
			}
			if score < best {
				best = score
			}
		}
		return best
	}

	zLocal := netScore(network)
	zSuper := netScore(superNetwork)

	minZ := zLocal
	if zSuper < minZ {
		minZ = zSuper
	}

	if minZ == 12 && (routeType == "mtb" || routeType == "piste" || routeType == "ski") {
		return 11
	}
	return minZ
}

// setPropertyIfNotEmpty fügt nicht-leere String-Werte in die Feature-Properties ein.
func setPropertyIfNotEmpty(props geojson.Properties, key, val string) {
	clean := strings.TrimSpace(val)
	if clean != "" {
		props[key] = clean
	}
}

func normalizeZero(v float64) float64 {
	if v == 0 {
		return 0
	}
	return v
}

// formatBBox formatiert eine Bounding-Box nach außen gerundet (4 Nachkommastellen)
// als kompakten CSV-String "minLon,minLat,maxLon,maxLat" für MVT/MapLibre fitBounds.
func formatBBox(b orb.Bound) string {
	if b.IsEmpty() {
		return ""
	}
	minLon := normalizeZero(max(math.Floor(b.Min[0]*1e4)/1e4, -180))
	minLat := normalizeZero(max(math.Floor(b.Min[1]*1e4)/1e4, -90))
	maxLon := normalizeZero(min(math.Ceil(b.Max[0]*1e4)/1e4, 180))
	maxLat := normalizeZero(min(math.Ceil(b.Max[1]*1e4)/1e4, 90))
	return fmt.Sprintf("%.4f,%.4f,%.4f,%.4f", minLon, minLat, maxLon, maxLat)
}
