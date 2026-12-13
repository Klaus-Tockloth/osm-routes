package main

import (
	"cmp"
	"math"
	"slices"

	"github.com/paulmach/orb"
)

// roundCoord7 rundet Koordinaten auf 7 Nachkommastellen (native OSM-Präzision).
func roundCoord7(val float64) float64 {
	return math.Round(val*1e7) / 1e7
}

/*
assembleRouteGeometry führt Way-Chaining durch:
Sammelt zusammenhängende Segmente, verkettet sie an gemeinsamen Endpunkten
und gibt wahlweise einen LineString oder MultiLineString zurück.
*/
func assembleRouteGeometry(wayIDs []int64, wayNodeMap map[int64][]int64, nodeCoords map[int64]orb.Point) (orb.Geometry, int, int, int) {
	var rawSegments [][]int64
	origSegmentsCount := 0

	for _, wid := range wayIDs {
		nids, exists := wayNodeMap[wid]
		if !exists || len(nids) < 2 {
			continue
		}

		var currentSubSeg []int64
		for _, nid := range nids {
			if _, ok := nodeCoords[nid]; ok {
				currentSubSeg = append(currentSubSeg, nid)
			} else {
				if len(currentSubSeg) >= 2 {
					rawSegments = append(rawSegments, currentSubSeg)
					origSegmentsCount++
				}
				currentSubSeg = nil
			}
		}
		if len(currentSubSeg) >= 2 {
			rawSegments = append(rawSegments, currentSubSeg)
			origSegmentsCount++
		}
	}

	if len(rawSegments) == 0 {
		return nil, 0, 0, 0
	}

	stitchedChains := stitchNodeSegments(rawSegments)

	var multiLine orb.MultiLineString
	totalPoints := 0

	for _, chain := range stitchedChains {
		if len(chain) < 2 {
			continue
		}
		line := make(orb.LineString, len(chain))
		for i, nid := range chain {
			line[i] = nodeCoords[nid]
		}
		multiLine = append(multiLine, line)
		totalPoints += len(line)
	}

	if len(multiLine) == 0 {
		return nil, 0, 0, 0
	}

	if len(multiLine) == 1 {
		return multiLine[0], origSegmentsCount, 1, totalPoints
	}

	return multiLine, origSegmentsCount, len(multiLine), totalPoints
}

/*
stitchNodeSegments verkettet Teilstücke über eine O(N)-Endpunkt-Indizierung.
Berücksichtigt Vorwärts-, Rückwärts- und Ringverbindungen.
*/
func stitchNodeSegments(segments [][]int64) [][]int64 {
	if len(segments) <= 1 {
		return segments
	}

	segs := make([]segment, len(segments))
	nodeToSegs := make(map[int64][]int, len(segments)*2)

	for i, s := range segments {
		segs[i] = segment{nodes: s, used: false}
		head := s[0]
		tail := s[len(s)-1]
		nodeToSegs[head] = append(nodeToSegs[head], i)
		if tail != head {
			nodeToSegs[tail] = append(nodeToSegs[tail], i)
		}
	}

	var result [][]int64

	for i := 0; i < len(segs); i++ {
		if segs[i].used {
			continue
		}
		segs[i].used = true
		chain := append([]int64(nil), segs[i].nodes...)

		for {
			extended := false

			// 1. Am Ende erweitern
			tail := chain[len(chain)-1]
			for _, candidateIdx := range nodeToSegs[tail] {
				if segs[candidateIdx].used {
					continue
				}
				cand := segs[candidateIdx].nodes
				cHead := cand[0]
				cTail := cand[len(cand)-1]

				if tail == cHead {
					chain = append(chain, cand[1:]...)
					segs[candidateIdx].used = true
					extended = true
					break
				} else if tail == cTail {
					for k := len(cand) - 2; k >= 0; k-- {
						chain = append(chain, cand[k])
					}
					segs[candidateIdx].used = true
					extended = true
					break
				}
			}
			if extended {
				continue
			}

			// 2. Am Anfang erweitern
			head := chain[0]
			for _, candidateIdx := range nodeToSegs[head] {
				if segs[candidateIdx].used {
					continue
				}
				cand := segs[candidateIdx].nodes
				cHead := cand[0]
				cTail := cand[len(cand)-1]

				if head == cTail {
					merged := make([]int64, 0, len(cand)-1+len(chain))
					merged = append(merged, cand[:len(cand)-1]...)
					chain = append(merged, chain...)
					segs[candidateIdx].used = true
					extended = true
					break
				} else if head == cHead {
					merged := make([]int64, 0, len(cand)-1+len(chain))
					for k := len(cand) - 1; k >= 1; k-- {
						merged = append(merged, cand[k])
					}
					chain = append(merged, chain...)
					segs[candidateIdx].used = true
					extended = true
					break
				}
			}

			if !extended {
				break
			}
		}
		result = append(result, chain)
	}

	return result
}

/*
buildPisteWaysets gruppiert Standalone-Wintersport-Ways mit identischen Kernattributen
über gemeinsame Endpunkte in zusammenhängende Komponenten (Waysets analog zu Waymarked Trails).
Räumlich getrennte Pisten gleichen Namens (z. B. "Talabfahrt" in verschiedenen Skigebieten)
bleiben dabei eigenständige Features mit korrekter Einzeldistanz.
*/
func buildPisteWaysets(entries []pisteWayEntry, wayNodeMap map[int64][]int64) []RouteInfo {
	if len(entries) == 0 {
		return nil
	}

	groups := make(map[pisteWaysetKey][]pisteWayEntry)
	for i := range entries {
		e := entries[i]
		if len(wayNodeMap[e.wayID]) < 2 {
			continue
		}
		groups[e.key] = append(groups[e.key], e)
	}

	var waysets []RouteInfo

	for key, group := range groups {
		// Deterministische Vorab-Sortierung nach Way-ID
		slices.SortFunc(group, func(a, b pisteWayEntry) int {
			return cmp.Compare(a.wayID, b.wayID)
		})

		endpointToIdx := make(map[int64][]int, len(group)*2)
		for i := range group {
			nodes := wayNodeMap[group[i].wayID]
			head := nodes[0]
			tail := nodes[len(nodes)-1]
			endpointToIdx[head] = append(endpointToIdx[head], i)
			if tail != head {
				endpointToIdx[tail] = append(endpointToIdx[tail], i)
			}
		}

		visited := make([]bool, len(group))
		for start := range group {
			if visited[start] {
				continue
			}

			visited[start] = true
			queue := []int{start}
			var compIdx []int

			for len(queue) > 0 {
				curr := queue[0]
				queue = queue[1:]
				compIdx = append(compIdx, curr)

				nodes := wayNodeMap[group[curr].wayID]
				endpoints := []int64{nodes[0]}
				if tail := nodes[len(nodes)-1]; tail != nodes[0] {
					endpoints = append(endpoints, tail)
				}
				for _, ep := range endpoints {
					for _, next := range endpointToIdx[ep] {
						if !visited[next] {
							visited[next] = true
							queue = append(queue, next)
						}
					}
				}
			}

			slices.Sort(compIdx)

			wayIDs := make([]int64, 0, len(compIdx))
			seenWay := make(map[int64]bool, len(compIdx))
			var desc, offDist, website, wikidata, wikipedia string
			var offDistKm float64

			for _, idx := range compIdx {
				e := &group[idx]
				if !seenWay[e.wayID] {
					seenWay[e.wayID] = true
					wayIDs = append(wayIDs, e.wayID)
				}
				if desc == "" && e.description != "" {
					desc = e.description
				}
				if offDist == "" && e.officialDistance != "" {
					offDist = e.officialDistance
					offDistKm = e.officialDistanceKm
				}
				if website == "" && e.website != "" {
					website = e.website
				}
				if wikidata == "" && e.wikidata != "" {
					wikidata = e.wikidata
				}
				if wikipedia == "" && e.wikipedia != "" {
					wikipedia = e.wikipedia
				}
			}

			if len(wayIDs) == 0 {
				continue
			}

			waysets = append(waysets, RouteInfo{
				ID:                 wayIDs[0],
				OSMType:            "way",
				RouteType:          "piste",
				Ref:                key.ref,
				Name:               key.name,
				Symbol:             key.symbol,
				Colour:             key.colour,
				Operator:           key.operator,
				Description:        desc,
				OfficialDistance:   offDist,
				OfficialDistanceKm: offDistKm,
				Website:            website,
				Wikidata:           wikidata,
				Wikipedia:          wikipedia,
				State:              key.state,
				PisteType:          key.pisteType,
				PisteDifficulty:    key.pisteDifficulty,
				PisteGrooming:      key.pisteGrooming,
				WayIDs:             wayIDs,
			})
		}
	}

	slices.SortFunc(waysets, func(a, b RouteInfo) int {
		return cmp.Compare(a.ID, b.ID)
	})

	return waysets
}
