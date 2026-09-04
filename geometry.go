package main

import (
	"math"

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
					chain = append(append([]int64(nil), cand[:len(cand)-1]...), chain...)
					segs[candidateIdx].used = true
					extended = true
					break
				} else if head == cHead {
					var rev []int64
					for k := len(cand) - 1; k >= 1; k-- {
						rev = append(rev, cand[k])
					}
					chain = append(rev, chain...)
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
