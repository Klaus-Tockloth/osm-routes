package main

import (
	"context"
	"log"
	"os"
	"sort"
	"strings"

	"github.com/paulmach/orb"
	"github.com/paulmach/osm"
	"github.com/paulmach/osm/osmpbf"
)

/*
extractRouteRelations führt Pass 1 durch:
Liest Relationen ein und vererbt Superrouten-Attribute hierarchisch nach unten (Lösung 2).
Superrouten selbst werden nicht als Geometrien exportiert, um Duplikate zu vermeiden.
*/
func extractRouteRelations(pbfPath string, workers int, stats *RouteStats) ([]RouteInfo, map[int64]struct{}) {
	f, err := os.Open(pbfPath)
	if err != nil {
		log.Fatalf("PBF Datei konnte nicht geöffnet werden: %v", err)
	}
	defer func() { _ = f.Close() }()

	scanner := osmpbf.New(context.Background(), f, workers)
	scanner.SkipNodes = true
	scanner.SkipWays = true
	defer func() { _ = scanner.Close() }()

	validRoutes := map[string]bool{
		"hiking":         true,
		"foot":           true,
		"walking":        true,
		"bicycle":        true,
		"mtb":            true,
		"horse":          true,
		"inline_skates":  true,
		"canoe":          true,
		"running":        true,
		"fitness_trail":  true,
		"nordic_walking": true,
		"ski":            true,
		"piste":          true,
	}

	relStore := make(map[int64]*rawRelation)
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

		if (relType != "route" && relType != "superroute" && relType != "route_master") || !validRoutes[routeType] {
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

		from := strings.TrimSpace(tags["from"])
		to := strings.TrimSpace(tags["to"])
		ref := strings.TrimSpace(tags["ref"])
		note := strings.TrimSpace(tags["note"])

		isNodeNetwork := tags["network:type"] == "node_network" ||
			tags["rcn_ref"] != "" || tags["rwn_ref"] != "" || tags["lcn_ref"] != "" || tags["lwn_ref"] != "" ||
			tags["ncn_ref"] != "" || tags["nwn_ref"] != "" || tags["rhn_ref"] != "" || tags["lhn_ref"] != "" ||
			(from != "" && to != "" && len(from) <= 4 && len(to) <= 4) ||
			nodeToNodeRegex.MatchString(ref) || nodeToNodeRegex.MatchString(note)

		if isNodeNetwork {
			stats.NodeNetworkRoutes++
			if ref == "" {
				if from != "" && to != "" {
					ref = from + "-" + to
				} else if nodeToNodeRegex.MatchString(note) {
					ref = note
				}
			}
		}

		var wayIDs []int64
		var subRelIDs []int64
		for _, member := range rel.Members {
			switch member.Type {
			case osm.TypeWay:
				wid := int64(member.Ref)
				wayIDs = append(wayIDs, wid)
				stats.TotalWayMemberRefs++
			case osm.TypeRelation:
				subRelIDs = append(subRelIDs, int64(member.Ref))
			}
		}

		website := tags["website"]
		if website == "" {
			website = tags["contact:website"]
		}
		if website == "" {
			website = tags["url"]
		}

		rawOSMC := tags["osmc:symbol"]
		rawSymbol := tags["symbol"]

		var symbol string
		if norm, ok := normalizeOSMCSymbol(rawOSMC); ok {
			symbol = norm
		} else if norm, ok := normalizeOSMCSymbol(rawSymbol); ok {
			symbol = norm
		}

		rawDist := tags["distance"]
		distKm := parseOSMDistance(rawDist)

		info := RouteInfo{
			ID:                 int64(rel.ID),
			RouteType:          routeType,
			Network:            tags["network"],
			Ref:                ref,
			Name:               tags["name"],
			Note:               note,
			Symbol:             symbol,
			Colour:             tags["colour"],
			IsNodeNetwork:      isNodeNetwork,
			From:               from,
			To:                 to,
			Via:                tags["via"],
			Operator:           tags["operator"],
			Roundtrip:          tags["roundtrip"],
			Description:        tags["description"],
			OfficialDistance:   rawDist,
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
		}

		relStore[info.ID] = &rawRelation{info: info, subRelIDs: subRelIDs}
	}

	// Vererbungshierarchie von Superrouten zu Leaf-Routen auflösen
	parentOf := make(map[int64][]int64)
	for pid, r := range relStore {
		for _, cid := range r.subRelIDs {
			parentOf[cid] = append(parentOf[cid], pid)
		}
	}

	var collectAncestors func(id int64, visited map[int64]bool) []*rawRelation
	collectAncestors = func(id int64, visited map[int64]bool) []*rawRelation {
		var ancestors []*rawRelation
		for _, pid := range parentOf[id] {
			if visited[pid] {
				continue
			}
			visited[pid] = true
			if pRel, exists := relStore[pid]; exists {
				ancestors = append(ancestors, pRel)
				grandparents := collectAncestors(pid, visited)
				ancestors = append(ancestors, grandparents...)
			}
		}
		return ancestors
	}

	for _, r := range relStore {
		if len(r.subRelIDs) > 0 {
			continue
		}

		ancestors := collectAncestors(r.info.ID, make(map[int64]bool))
		if len(ancestors) == 0 {
			continue
		}

		var superRefs, superNames, superNets []string
		for _, anc := range ancestors {
			if anc.info.Ref != "" {
				superRefs = append(superRefs, anc.info.Ref)
			}
			if anc.info.Name != "" {
				superNames = append(superNames, anc.info.Name)
			}
			if anc.info.Network != "" {
				superNets = append(superNets, anc.info.Network)
			}
			if r.info.Symbol == "" && anc.info.Symbol != "" {
				r.info.Symbol = anc.info.Symbol
			}
			if r.info.Colour == "" && anc.info.Colour != "" {
				r.info.Colour = anc.info.Colour
			}
			if r.info.Operator == "" && anc.info.Operator != "" {
				r.info.Operator = anc.info.Operator
			}
		}

		r.info.SuperrouteRef = joinUnique(superRefs, "; ")
		r.info.SuperrouteName = joinUnique(superNames, "; ")
		r.info.SuperrouteNetwork = joinUnique(superNets, "; ")
	}

	var routes []RouteInfo
	for _, r := range relStore {
		if len(r.subRelIDs) > 0 {
			stats.SuperroutesFound++
			continue
		}
		if len(r.info.WayIDs) == 0 {
			continue
		}
		stats.LeafRoutesFound++

		seenWay := make(map[int64]bool, len(r.info.WayIDs))
		var uniqueWays []int64
		for _, wid := range r.info.WayIDs {
			if !seenWay[wid] {
				seenWay[wid] = true
				uniqueWays = append(uniqueWays, wid)
				neededWays[wid] = struct{}{}
			}
		}
		r.info.WayIDs = uniqueWays
		routes = append(routes, r.info)
	}

	sort.Slice(routes, func(i, j int) bool {
		return routes[i].ID < routes[j].ID
	})

	stats.UniqueWayIDsNeeded = len(neededWays)
	return routes, neededWays
}

/*
extractWayNodes führt Pass 2 durch:
Filtert Ways nach benötigten IDs und erfasst Node-Referenzen parallel.
*/
func extractWayNodes(pbfPath string, neededWayIDs map[int64]struct{}, workers int, stats *RouteStats) (map[int64][]int64, map[int64]struct{}) {
	f, err := os.Open(pbfPath)
	if err != nil {
		log.Fatalf("PBF Datei konnte nicht geöffnet werden: %v", err)
	}
	defer func() { _ = f.Close() }()

	scanner := osmpbf.New(context.Background(), f, workers)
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

// isPotentialJunction prüft ohne Map-Allokation, ob ein Node Knotenpunkt-Tags aufweist.
func isPotentialJunction(node *osm.Node) bool {
	for _, t := range node.Tags {
		k := t.Key
		if k == "ref" || k == "network:type" ||
			strings.HasSuffix(k, "_ref") ||
			k == "rcn" || k == "rwn" || k == "lcn" || k == "lwn" ||
			k == "rhn" || k == "lhn" || k == "nhn" ||
			k == "rin" || k == "lin" {
			return true
		}
	}
	return false
}

/*
extractNodesAndJunctions führt Pass 3 durch:
1. Extrahiert und rundet Koordinaten auf exakt 7 Nachkommastellen.
2. Identifiziert physische Knotenpunkte (unterstützt Rad, Wandern, Reiten, Skaten).
3. Verhindert unnötige Allokationen durch isPotentialJunction.
*/
func extractNodesAndJunctions(pbfPath string, neededNodeIDs map[int64]struct{}, workers int, stats *RouteStats) (map[int64]orb.Point, []NodeJunctionInfo) {
	f, err := os.Open(pbfPath)
	if err != nil {
		log.Fatalf("PBF Datei konnte nicht geöffnet werden: %v", err)
	}
	defer func() { _ = f.Close() }()

	scanner := osmpbf.New(context.Background(), f, workers)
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

		_, needed := neededNodeIDs[nid]
		hasTags := len(node.Tags) > 0
		isJunc := hasTags && isPotentialJunction(node)

		if !needed && !isJunc {
			continue
		}

		pt := orb.Point{roundCoord7(node.Lon), roundCoord7(node.Lat)}

		if needed {
			coords[nid] = pt
		}

		if isJunc {
			tags := node.TagMap()
			juncList := extractJunctionAttributes(tags, nid, pt)
			for _, junc := range juncList {
				stats.JunctionNodesFound++
				stats.JunctionsByType[junc.NetworkType]++
				junctions = append(junctions, junc)
			}
		}
	}

	sort.Slice(junctions, func(i, j int) bool {
		if junctions[i].ID == junctions[j].ID {
			return junctions[i].RouteType < junctions[j].RouteType
		}
		return junctions[i].ID < junctions[j].ID
	})

	stats.NodesResolved = len(coords)
	stats.NodesMissing = len(neededNodeIDs) - stats.NodesResolved

	return coords, junctions
}

// extractJunctionAttributes extrahiert alle relevanten Attribute physischer Knotenpunkte.
func extractJunctionAttributes(tags map[string]string, id int64, pt orb.Point) []NodeJunctionInfo {
	var list []NodeJunctionInfo
	ele := tags["ele"]

	resolveName := func(netPrefix, ref string) string {
		name := tags[netPrefix+"_name"]
		if name == "" {
			name = tags[netPrefix+":name"]
		}
		if name == "" {
			name = tags["name"]
		}
		return sanitizeJunctionName(name, ref)
	}

	// 1. Fahrradknotenpunkte
	var bikeRef, bikeNet string
	var bikeZoom int
	switch {
	case tags["rcn_ref"] != "":
		bikeRef, bikeNet, bikeZoom = tags["rcn_ref"], "rcn", 11
	case tags["lcn_ref"] != "":
		bikeRef, bikeNet, bikeZoom = tags["lcn_ref"], "lcn", 12
	case tags["ncn_ref"] != "":
		bikeRef, bikeNet, bikeZoom = tags["ncn_ref"], "ncn", 9
	case tags["icn_ref"] != "":
		bikeRef, bikeNet, bikeZoom = tags["icn_ref"], "icn", 8
	}
	if bikeRef != "" {
		list = append(list, NodeJunctionInfo{
			ID:          id,
			Point:       pt,
			Ref:         bikeRef,
			NetworkType: bikeNet,
			RouteType:   "bicycle",
			Name:        resolveName(bikeNet, bikeRef),
			Operator:    tags["operator"],
			Elevation:   ele,
			MinZoom:     bikeZoom,
		})
	}

	// 2. Wanderknotenpunkte
	var hikeRef, hikeNet string
	var hikeZoom int
	switch {
	case tags["rwn_ref"] != "":
		hikeRef, hikeNet, hikeZoom = tags["rwn_ref"], "rwn", 11
	case tags["lwn_ref"] != "":
		hikeRef, hikeNet, hikeZoom = tags["lwn_ref"], "lwn", 12
	case tags["nwn_ref"] != "":
		hikeRef, hikeNet, hikeZoom = tags["nwn_ref"], "nwn", 9
	case tags["iwn_ref"] != "":
		hikeRef, hikeNet, hikeZoom = tags["iwn_ref"], "iwn", 8
	}
	if hikeRef != "" {
		list = append(list, NodeJunctionInfo{
			ID:          id,
			Point:       pt,
			Ref:         hikeRef,
			NetworkType: hikeNet,
			RouteType:   "hiking",
			Name:        resolveName(hikeNet, hikeRef),
			Operator:    tags["operator"],
			Elevation:   ele,
			MinZoom:     hikeZoom,
		})
	}

	// 3. Reitknotenpunkte (Horse)
	var horseRef, horseNet string
	var horseZoom int
	switch {
	case tags["rhn_ref"] != "":
		horseRef, horseNet, horseZoom = tags["rhn_ref"], "rhn", 11
	case tags["lhn_ref"] != "":
		horseRef, horseNet, horseZoom = tags["lhn_ref"], "lhn", 12
	case tags["nhn_ref"] != "":
		horseRef, horseNet, horseZoom = tags["nhn_ref"], "nhn", 9
	}
	if horseRef != "" {
		list = append(list, NodeJunctionInfo{
			ID:          id,
			Point:       pt,
			Ref:         horseRef,
			NetworkType: horseNet,
			RouteType:   "horse",
			Name:        resolveName(horseNet, horseRef),
			Operator:    tags["operator"],
			Elevation:   ele,
			MinZoom:     horseZoom,
		})
	}

	// 4. Inline Skates
	var skateRef, skateNet string
	var skateZoom int
	switch {
	case tags["rin_ref"] != "":
		skateRef, skateNet, skateZoom = tags["rin_ref"], "rin", 11
	case tags["lin_ref"] != "":
		skateRef, skateNet, skateZoom = tags["lin_ref"], "lin", 12
	}
	if skateRef != "" {
		list = append(list, NodeJunctionInfo{
			ID:          id,
			Point:       pt,
			Ref:         skateRef,
			NetworkType: skateNet,
			RouteType:   "inline_skates",
			Name:        resolveName(skateNet, skateRef),
			Operator:    tags["operator"],
			Elevation:   ele,
			MinZoom:     skateZoom,
		})
	}

	// 5. Generische Knotenpunkte
	if len(list) == 0 && (tags["network:type"] == "node_network" || tags["rcn"] == "yes" || tags["rwn"] == "yes") && tags["ref"] != "" {
		net := tags["network"]
		if net == "" {
			if tags["rwn"] == "yes" || tags["hiking"] == "yes" {
				net = "rwn"
			} else {
				net = "rcn"
			}
		}
		rType := "bicycle"
		if strings.Contains(net, "w") || tags["hiking"] == "yes" {
			rType = "hiking"
		}
		genRef := tags["ref"]
		list = append(list, NodeJunctionInfo{
			ID:          id,
			Point:       pt,
			Ref:         genRef,
			NetworkType: net,
			RouteType:   rType,
			Name:        resolveName(net, genRef),
			Operator:    tags["operator"],
			Elevation:   ele,
			MinZoom:     11,
		})
	}

	return list
}
