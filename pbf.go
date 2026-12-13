package main

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/paulmach/orb"
	"github.com/paulmach/osm"
	"github.com/paulmach/osm/osmpbf"
)

/*
extractRouteRelations führt Pass 1 durch:
Liest Relationen ein, löst Semikolon-getrennte route=*-Tags auf und vererbt
Superrouten-Attribute hierarchisch und deterministisch nach unten.
Gibt exportierbare Leaf-Routen, benötigte Way-IDs sowie Way-IDs aus Pisten-Relationen zurück.
*/
func extractRouteRelations(pbfPath string, workers int, stats *RouteStats) ([]RouteInfo, map[int64]struct{}, map[int64]struct{}, error) {
	f, err := os.Open(pbfPath)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("datei %s konnte nicht geöffnet werden: %w", pbfPath, err)
	}
	defer func() { _ = f.Close() }()

	scanner := osmpbf.New(context.Background(), f, workers)
	scanner.SkipNodes = true
	scanner.SkipWays = true
	defer func() { _ = scanner.Close() }()

	relStore := make(map[int64]*rawRelation)

	for scanner.Scan() {
		obj := scanner.Object()
		rel, ok := obj.(*osm.Relation)
		if !ok {
			continue
		}
		stats.TotalRelationsRead++

		tags := rel.TagMap()
		relType := strings.ToLower(tags["type"])
		if relType != "route" && relType != "superroute" && relType != "route_master" {
			stats.InvalidRoutesFound++
			continue
		}

		rawRoute := tags["route"]
		if rawRoute == "" && relType == "route_master" {
			rawRoute = tags["route_master"]
		}
		routeTypes := parseRouteTypes(rawRoute)
		if len(routeTypes) == 0 {
			stats.InvalidRoutesFound++
			continue
		}

		stats.ValidRoutesFound++
		for _, rt := range routeTypes {
			stats.RouteTypes[rt]++
		}

		net := strings.ToLower(strings.TrimSpace(tags["network"]))
		if net == "" {
			net = "<kein network-tag>"
		}
		stats.NetworkTypes[net]++

		from := strings.TrimSpace(tags["from"])
		to := strings.TrimSpace(tags["to"])
		ref := firstNonEmpty(tags["ref"], tags["piste:ref"])
		note := strings.TrimSpace(tags["note"])

		isNodeNetwork := isNodeNetworkRelation(tags, from, to, ref, note)
		if isNodeNetwork {
			stats.NodeNetworkRoutes++
			if ref == "" {
				if from != "" && to != "" {
					ref = from + "-" + to
				} else if isNodeToNodeRef(note) {
					ref = note
				}
			}
		}

		var wayIDs []int64
		var subRelIDs []int64
		for _, member := range rel.Members {
			switch member.Type {
			case osm.TypeWay:
				wayIDs = append(wayIDs, int64(member.Ref))
				stats.TotalWayMemberRefs++
			case osm.TypeRelation:
				subRelIDs = append(subRelIDs, int64(member.Ref))
			}
		}

		website := firstNonEmpty(tags["website"], tags["contact:website"], tags["url"])
		symbol := extractNormalizedSymbol(tags)

		rawDist := tags["distance"]
		distKm := parseOSMDistance(rawDist)

		name := firstNonEmpty(tags["name"], tags["piste:name"])
		colour := firstNonEmpty(tags["colour"], tags["piste:colour"])

		info := RouteInfo{
			ID:                 int64(rel.ID),
			OSMType:            "relation",
			RouteType:          routeTypes[0],
			Network:            tags["network"],
			Ref:                ref,
			Name:               name,
			Note:               note,
			Symbol:             symbol,
			Colour:             colour,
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
			State:              extractRouteState(tags),
			PisteType:          normalizePisteType(tags["piste:type"]),
			PisteDifficulty:    normalizePisteDifficulty(tags["piste:difficulty"]),
			PisteGrooming:      normalizePisteGrooming(tags["piste:grooming"]),
			WayIDs:             wayIDs,
		}

		relStore[info.ID] = &rawRelation{
			relType:    relType,
			routeTypes: routeTypes,
			info:       info,
			subRelIDs:  subRelIDs,
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, nil, nil, fmt.Errorf("scannen der Relationen fehlgeschlagen: %w", err)
	}

	routes, neededWays, pisteRelWays := resolveRouteRelations(relStore, stats)
	return routes, neededWays, pisteRelWays, nil
}

// resolveRouteRelations führt die deterministische Superrouten-Vererbung, Hybriden-Behandlung
// und Multi-Modus-Expansion auf dem Relationen-Graph durch.
func resolveRouteRelations(relStore map[int64]*rawRelation, stats *RouteStats) ([]RouteInfo, map[int64]struct{}, map[int64]struct{}) {
	relIDs := make([]int64, 0, len(relStore))
	for id := range relStore {
		relIDs = append(relIDs, id)
	}
	slices.Sort(relIDs)

	parentOf := make(map[int64][]int64)
	for _, pid := range relIDs {
		r := relStore[pid]
		for _, cid := range r.subRelIDs {
			parentOf[cid] = append(parentOf[cid], pid)
		}
	}
	for cid := range parentOf {
		slices.Sort(parentOf[cid])
	}

	neededWays := make(map[int64]struct{})
	pisteRelWays := make(map[int64]struct{})
	var routes []RouteInfo

	for _, id := range relIDs {
		r := relStore[id]
		isSuper := r.relType == "superroute" || r.relType == "route_master" || hasKnownSubRelation(r, relStore)

		var exportWayIDs []int64
		if isSuper {
			stats.SuperroutesFound++
			if len(r.info.WayIDs) == 0 {
				continue
			}
			// Hybride Superroute: nur direkte Ways exportieren, die nicht schon in Sub-Relationen liegen
			descWays := collectDescendantWayIDs(id, relStore)
			for _, wid := range r.info.WayIDs {
				if _, covered := descWays[wid]; !covered {
					exportWayIDs = append(exportWayIDs, wid)
				}
			}
			if len(exportWayIDs) == 0 {
				continue
			}
			stats.HybridSuperroutes++
		} else {
			if len(r.info.WayIDs) == 0 {
				continue
			}
			exportWayIDs = r.info.WayIDs
		}

		uniqueWays := deduplicateWayIDs(exportWayIDs)
		if len(uniqueWays) == 0 {
			continue
		}

		// Vererbung auf Kopie durchführen, damit relStore unverändert bleibt
		baseInfo := r.info
		baseInfo.WayIDs = uniqueWays
		if baseInfo.OSMType == "" {
			baseInfo.OSMType = "relation"
		}

		ancestors := collectAncestorsBFS(id, parentOf, relStore)
		applySuperrouteInheritance(&baseInfo, ancestors)

		routeTypes := r.routeTypes
		if len(routeTypes) == 0 && baseInfo.RouteType != "" {
			routeTypes = []string{baseInfo.RouteType}
		}

		for _, wid := range uniqueWays {
			neededWays[wid] = struct{}{}
		}

		for _, rt := range routeTypes {
			entry := baseInfo
			entry.RouteType = rt
			routes = append(routes, entry)
			stats.LeafRoutesFound++

			if rt == "piste" || rt == "ski" {
				for _, wid := range uniqueWays {
					pisteRelWays[wid] = struct{}{}
				}
			}
		}
	}

	slices.SortFunc(routes, func(a, b RouteInfo) int {
		if c := cmp.Compare(a.ID, b.ID); c != 0 {
			return c
		}
		return cmp.Compare(a.RouteType, b.RouteType)
	})

	stats.UniqueWayIDsNeeded = len(neededWays)
	return routes, neededWays, pisteRelWays
}

func hasKnownSubRelation(r *rawRelation, relStore map[int64]*rawRelation) bool {
	for _, cid := range r.subRelIDs {
		if _, ok := relStore[cid]; ok {
			return true
		}
	}
	return false
}

// collectAncestorsBFS sammelt alle übergeordneten Relationen per Breitensuche (Eltern vor Großeltern).
func collectAncestorsBFS(id int64, parentOf map[int64][]int64, relStore map[int64]*rawRelation) []*rawRelation {
	visited := map[int64]bool{id: true}
	queue := []int64{id}
	var ancestors []*rawRelation

	for len(queue) > 0 {
		curr := queue[0]
		queue = queue[1:]
		for _, pid := range parentOf[curr] {
			if visited[pid] {
				continue
			}
			visited[pid] = true
			if pRel, exists := relStore[pid]; exists {
				ancestors = append(ancestors, pRel)
				queue = append(queue, pid)
			}
		}
	}

	return ancestors
}

// applySuperrouteInheritance überträgt Attribute von Vorfahren-Relationen auf eine Leaf-Route.
func applySuperrouteInheritance(dst *RouteInfo, ancestors []*rawRelation) {
	if len(ancestors) == 0 {
		return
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
		if dst.Symbol == "" && anc.info.Symbol != "" {
			dst.Symbol = anc.info.Symbol
		}
		if dst.Colour == "" && anc.info.Colour != "" {
			dst.Colour = anc.info.Colour
		}
		if dst.Operator == "" && anc.info.Operator != "" {
			dst.Operator = anc.info.Operator
		}
		if dst.PisteType == "" && anc.info.PisteType != "" {
			dst.PisteType = anc.info.PisteType
		}
		if dst.PisteDifficulty == "" && anc.info.PisteDifficulty != "" {
			dst.PisteDifficulty = anc.info.PisteDifficulty
		}
		if dst.PisteGrooming == "" && anc.info.PisteGrooming != "" {
			dst.PisteGrooming = anc.info.PisteGrooming
		}
		if anc.info.State != "" {
			if isInactiveRouteState(anc.info.State) && !isInactiveRouteState(dst.State) {
				dst.State = anc.info.State
			} else if dst.State == "" {
				dst.State = anc.info.State
			}
		}
	}

	dst.SuperrouteRef = joinUnique(superRefs, "; ")
	dst.SuperrouteName = joinUnique(superNames, "; ")
	dst.SuperrouteNetwork = joinUnique(superNets, "; ")
}

// collectDescendantWayIDs sammelt alle Way-IDs transitiver Sub-Relationen mit Zyklusschutz.
func collectDescendantWayIDs(relID int64, relStore map[int64]*rawRelation) map[int64]struct{} {
	descWays := make(map[int64]struct{})
	visited := map[int64]bool{relID: true}

	var walk func(id int64)
	walk = func(id int64) {
		r, ok := relStore[id]
		if !ok {
			return
		}
		for _, cid := range r.subRelIDs {
			if visited[cid] {
				continue
			}
			visited[cid] = true
			child, exists := relStore[cid]
			if !exists {
				continue
			}
			for _, wid := range child.info.WayIDs {
				descWays[wid] = struct{}{}
			}
			walk(cid)
		}
	}

	walk(relID)
	return descWays
}

func deduplicateWayIDs(wayIDs []int64) []int64 {
	seen := make(map[int64]bool, len(wayIDs))
	unique := make([]int64, 0, len(wayIDs))
	for _, wid := range wayIDs {
		if !seen[wid] {
			seen[wid] = true
			unique = append(unique, wid)
		}
	}
	return unique
}

func isNodeNetworkRelation(tags map[string]string, from, to, ref, note string) bool {
	if netType := strings.ToLower(strings.TrimSpace(tags["network:type"])); netType != "" {
		return netType == "node_network"
	}

	if isLongDistanceNetwork(tags["network"]) {
		return false
	}

	return tags["rcn_ref"] != "" || tags["rwn_ref"] != "" ||
		tags["lcn_ref"] != "" || tags["lwn_ref"] != "" ||
		tags["rhn_ref"] != "" || tags["lhn_ref"] != "" ||
		tags["rin_ref"] != "" || tags["lin_ref"] != "" ||
		(isNodeEndpointRef(from) && isNodeEndpointRef(to)) ||
		isNodeToNodeRef(ref) || isNodeToNodeRef(note)
}

func extractNormalizedSymbol(tags map[string]string) string {
	if norm, ok := normalizeOSMCSymbol(tags["osmc:symbol"]); ok {
		return norm
	}
	if norm, ok := normalizeOSMCSymbol(tags["symbol"]); ok {
		return norm
	}
	return ""
}

func extractRouteState(tags map[string]string) string {
	if st := strings.TrimSpace(tags["state"]); st != "" {
		return st
	}
	switch {
	case strings.EqualFold(tags["disused"], "yes"):
		return "disused"
	case strings.EqualFold(tags["abandoned"], "yes"):
		return "abandoned"
	case strings.EqualFold(tags["proposed"], "yes"):
		return "proposed"
	default:
		return ""
	}
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}

// inspectPisteWayTags prüft allokationsfrei, ob ein Way piste:type-Tags oder area=yes trägt.
func inspectPisteWayTags(way *osm.Way) (hasPiste, isArea bool) {
	for _, t := range way.Tags {
		switch t.Key {
		case "piste:type":
			if t.Value != "" {
				hasPiste = true
			}
		case "area":
			if strings.EqualFold(t.Value, "yes") {
				isArea = true
			}
		}
	}
	return hasPiste, isArea
}

/*
extractWayNodesAndPistes führt Pass 2 durch:
 1. Löst alle von Relationen benötigten Ways auf.
 2. Ergänzt fehlende piste:*-Metadaten an Pisten-Relationen aus Mitglieds-Ways.
 3. Extrahiert Standalone-Wintersportpisten (Ways mit piste:type=* ohne Pisten-Relation)
    und aggregiert zusammenhängende Segmente zu Waysets.
*/
func extractWayNodesAndPistes(
	pbfPath string,
	neededWayIDs map[int64]struct{},
	pisteRelWayIDs map[int64]struct{},
	routes []RouteInfo,
	workers int,
	stats *RouteStats,
) (map[int64][]int64, map[int64]struct{}, []RouteInfo, error) {
	f, err := os.Open(pbfPath)
	if err != nil {
		return nil, nil, nil, fmt.Errorf("datei %s konnte nicht geöffnet werden: %w", pbfPath, err)
	}
	defer func() { _ = f.Close() }()

	scanner := osmpbf.New(context.Background(), f, workers)
	scanner.SkipNodes = true
	scanner.SkipRelations = true
	defer func() { _ = scanner.Close() }()

	wayNodeMap := make(map[int64][]int64, len(neededWayIDs))
	neededNodes := make(map[int64]struct{})
	wayPisteMeta := make(map[int64]pisteMeta)
	var pisteEntries []pisteWayEntry
	relWaysResolved := 0

	for scanner.Scan() {
		obj := scanner.Object()
		way, ok := obj.(*osm.Way)
		if !ok {
			continue
		}
		stats.TotalWaysRead++

		wid := int64(way.ID)
		_, neededByRel := neededWayIDs[wid]
		_, inPisteRel := pisteRelWayIDs[wid]

		hasPisteTag, isArea := false, false
		if len(way.Tags) > 0 {
			hasPisteTag, isArea = inspectPisteWayTags(way)
		}

		// Geschlossene Pistenflächen (area=yes) nicht als Standalone-Linie aufnehmen
		isClosedArea := isArea && len(way.Nodes) >= 3 && way.Nodes[0].ID == way.Nodes[len(way.Nodes)-1].ID
		isStandalonePiste := hasPisteTag && !inPisteRel && !isClosedArea && len(way.Nodes) >= 2

		if !neededByRel && !isStandalonePiste {
			continue
		}

		var standaloneEntry pisteWayEntry
		keepStandalone := false

		if hasPisteTag && (inPisteRel || isStandalonePiste) {
			tags := way.TagMap()
			pType := normalizePisteType(tags["piste:type"])
			pDiff := normalizePisteDifficulty(tags["piste:difficulty"])
			pGroom := normalizePisteGrooming(tags["piste:grooming"])

			if inPisteRel && (pType != "" || pDiff != "" || pGroom != "") {
				wayPisteMeta[wid] = pisteMeta{
					pisteType:       pType,
					pisteDifficulty: pDiff,
					pisteGrooming:   pGroom,
				}
			}

			if isStandalonePiste && pType != "" {
				// Auf Straßen/Forstwegen (highway=*) keine Straßen-Namen/-Refs als Pistenname übernehmen
				hasHighway := strings.TrimSpace(tags["highway"]) != ""
				pName := strings.TrimSpace(tags["piste:name"])
				if pName == "" && !hasHighway {
					pName = strings.TrimSpace(tags["name"])
				}
				pRef := strings.TrimSpace(tags["piste:ref"])
				if pRef == "" && !hasHighway {
					pRef = strings.TrimSpace(tags["ref"])
				}

				rawDist := tags["distance"]
				standaloneEntry = pisteWayEntry{
					wayID: wid,
					key: pisteWaysetKey{
						pisteType:       pType,
						pisteDifficulty: pDiff,
						pisteGrooming:   pGroom,
						name:            pName,
						ref:             pRef,
						colour:          firstNonEmpty(tags["piste:colour"], tags["colour"]),
						symbol:          extractNormalizedSymbol(tags),
						operator:        strings.TrimSpace(tags["operator"]),
						state:           extractRouteState(tags),
					},
					description:        strings.TrimSpace(tags["description"]),
					officialDistance:   rawDist,
					officialDistanceKm: parseOSMDistance(rawDist),
					website:            firstNonEmpty(tags["website"], tags["contact:website"], tags["url"]),
					wikidata:           strings.TrimSpace(tags["wikidata"]),
					wikipedia:          strings.TrimSpace(tags["wikipedia"]),
				}
				keepStandalone = true
			}
		}

		if !neededByRel && !keepStandalone {
			continue
		}

		if neededByRel {
			relWaysResolved++
		}

		nodeIDs := make([]int64, 0, len(way.Nodes))
		for _, nodeRef := range way.Nodes {
			nid := int64(nodeRef.ID)
			nodeIDs = append(nodeIDs, nid)
			neededNodes[nid] = struct{}{}
			stats.TotalNodeMemberRefs++
		}
		wayNodeMap[wid] = nodeIDs

		if keepStandalone {
			pisteEntries = append(pisteEntries, standaloneEntry)
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, nil, nil, fmt.Errorf("scannen der Ways fehlgeschlagen: %w", err)
	}

	backfillRelationPisteMetadata(routes, wayPisteMeta)

	pisteWaysets := buildPisteWaysets(pisteEntries, wayNodeMap)
	stats.WaysResolved = relWaysResolved
	stats.WaysMissing = len(neededWayIDs) - relWaysResolved
	stats.StandalonePisteWays = len(pisteEntries)
	stats.PisteWaysetsCreated = len(pisteWaysets)
	stats.UniqueNodeIDsNeeded = len(neededNodes)

	if len(pisteWaysets) > 0 {
		routes = append(routes, pisteWaysets...)
		stats.LeafRoutesFound += len(pisteWaysets)
		stats.RouteTypes["piste"] += len(pisteWaysets)
	}

	return wayNodeMap, neededNodes, routes, nil
}

// backfillRelationPisteMetadata ergänzt fehlende piste:*-Felder an Pisten-Relationen aus Mitglieds-Ways.
func backfillRelationPisteMetadata(routes []RouteInfo, wayPisteMeta map[int64]pisteMeta) {
	if len(wayPisteMeta) == 0 {
		return
	}
	for i := range routes {
		r := &routes[i]
		if r.RouteType != "piste" && r.RouteType != "ski" {
			continue
		}
		if r.PisteType != "" && r.PisteDifficulty != "" && r.PisteGrooming != "" {
			continue
		}
		for _, wid := range r.WayIDs {
			meta, ok := wayPisteMeta[wid]
			if !ok {
				continue
			}
			if r.PisteType == "" && meta.pisteType != "" {
				r.PisteType = meta.pisteType
			}
			if r.PisteDifficulty == "" && meta.pisteDifficulty != "" {
				r.PisteDifficulty = meta.pisteDifficulty
			}
			if r.PisteGrooming == "" && meta.pisteGrooming != "" {
				r.PisteGrooming = meta.pisteGrooming
			}
			if r.PisteType != "" && r.PisteDifficulty != "" && r.PisteGrooming != "" {
				break
			}
		}
	}
}

// isPotentialJunction prüft allokationsfrei, ob ein Node Knotenpunkt-Tags aufweist.
func isPotentialJunction(node *osm.Node) bool {
	for _, t := range node.Tags {
		if t.Value == "" {
			continue
		}
		switch t.Key {
		case "rcn_ref", "lcn_ref", "ncn_ref", "icn_ref",
			"rwn_ref", "lwn_ref", "nwn_ref", "iwn_ref",
			"rhn_ref", "lhn_ref", "nhn_ref", "ihn_ref",
			"rin_ref", "lin_ref", "nin_ref", "iin_ref":
			return true
		case "network:type":
			if t.Value == "node_network" {
				return true
			}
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
func extractNodesAndJunctions(pbfPath string, neededNodeIDs map[int64]struct{}, workers int, stats *RouteStats) (map[int64]orb.Point, []NodeJunctionInfo, error) {
	f, err := os.Open(pbfPath)
	if err != nil {
		return nil, nil, fmt.Errorf("datei %s konnte nicht geöffnet werden: %w", pbfPath, err)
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
			for i := range juncList {
				stats.JunctionNodesFound++
				stats.JunctionsByType[juncList[i].NetworkType]++
				junctions = append(junctions, juncList[i])
			}
		}
	}

	if err := scanner.Err(); err != nil {
		return nil, nil, fmt.Errorf("scannen der Nodes fehlgeschlagen: %w", err)
	}

	slices.SortFunc(junctions, func(a, b NodeJunctionInfo) int {
		if c := cmp.Compare(a.ID, b.ID); c != 0 {
			return c
		}
		return cmp.Compare(a.RouteType, b.RouteType)
	})

	stats.NodesResolved = len(coords)
	stats.NodesMissing = len(neededNodeIDs) - stats.NodesResolved

	return coords, junctions, nil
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
	case tags["ihn_ref"] != "":
		horseRef, horseNet, horseZoom = tags["ihn_ref"], "ihn", 8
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
	case tags["nin_ref"] != "":
		skateRef, skateNet, skateZoom = tags["nin_ref"], "nin", 9
	case tags["iin_ref"] != "":
		skateRef, skateNet, skateZoom = tags["iin_ref"], "iin", 8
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

	// 5. Generische Knotenpunkte (nur bei explizitem network:type=node_network)
	if genRef := strings.TrimSpace(tags["ref"]); len(list) == 0 && tags["network:type"] == "node_network" && genRef != "" {
		net := strings.ToLower(strings.TrimSpace(tags["network"]))
		if net == "" {
			switch {
			case tags["rwn"] == "yes" || tags["lwn"] == "yes" || tags["hiking"] == "yes":
				net = "rwn"
			case tags["rhn"] == "yes" || tags["lhn"] == "yes" || tags["horse"] == "yes":
				net = "rhn"
			case tags["rin"] == "yes" || tags["lin"] == "yes" || tags["inline_skates"] == "yes":
				net = "rin"
			default:
				net = "rcn"
			}
		}

		rType := "bicycle"
		switch {
		case net == "iwn" || net == "nwn" || net == "rwn" || net == "lwn" || tags["hiking"] == "yes":
			rType = "hiking"
		case net == "ihn" || net == "nhn" || net == "rhn" || net == "lhn" || tags["horse"] == "yes":
			rType = "horse"
		case net == "iin" || net == "nin" || net == "rin" || net == "lin" || tags["inline_skates"] == "yes":
			rType = "inline_skates"
		}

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
