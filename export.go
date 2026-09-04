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

	for _, route := range routes {
		geom, origCount, stitchedCount, totalPts := assembleRouteGeometry(route.WayIDs, wayNodeMap, nodeCoords)
		if geom == nil {
			stats.RoutesSkipped++
			continue
		}

		lengthMeters := geo.Length(geom)
		lengthKm := math.Round((lengthMeters/1000.0)*100) / 100
		stats.TotalDistanceKm += lengthKm
		minZoom := calculateRouteMinZoom(route.Network, route.SuperrouteNetwork, route.RouteType, route.IsNodeNetwork)

		feat := geojson.NewFeature(geom)
		feat.Properties["feature_type"] = "route"
		feat.Properties["osm_id"] = strconv.FormatInt(route.ID, 10)
		feat.Properties["route"] = route.RouteType
		feat.Properties["network"] = route.Network
		feat.Properties["is_node_network"] = route.IsNodeNetwork
		feat.Properties["minzoom"] = minZoom
		feat.Properties["length_km"] = lengthKm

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

	for _, junc := range junctionNodes {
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

// calculateRouteMinZoom bestimmt die minimale Zoomstufe basierend auf der Netzwerkebene.
func calculateRouteMinZoom(network, superNetwork, routeType string, isNodeNetwork bool) int {
	if isNodeNetwork {
		return 11
	}

	netScore := func(net string) int {
		net = strings.ToLower(net)
		switch {
		case strings.Contains(net, "iwn") || strings.Contains(net, "icn"):
			return 6
		case strings.Contains(net, "nwn") || strings.Contains(net, "ncn"):
			return 6
		case strings.Contains(net, "rwn") || strings.Contains(net, "rcn") ||
			strings.Contains(net, "rhn") || strings.Contains(net, "rin"):
			return 9
		case strings.Contains(net, "lwn") || strings.Contains(net, "lcn") ||
			strings.Contains(net, "lhn") || strings.Contains(net, "lin"):
			return 11
		default:
			return 12
		}
	}

	zLocal := netScore(network)
	zSuper := netScore(superNetwork)

	minZ := zLocal
	if zSuper < minZ {
		minZ = zSuper
	}

	if minZ == 12 && routeType == "mtb" {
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
