package main

import (
	"math"
	"regexp"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

var distRegex = regexp.MustCompile(`^([\d\.,]+)\s*(km|m|miles|mi)?$`)

// validRoutes definiert alle unterstützten OSM route=*-Kategorien.
var validRoutes = map[string]bool{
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

// inactiveRouteStates listet Statuswerte inaktiver oder geplanter Routen für die Vererbung.
var inactiveRouteStates = map[string]bool{
	"proposed":     true,
	"disused":      true,
	"abandoned":    true,
	"construction": true,
	"removed":      true,
	"dismantled":   true,
	"razed":        true,
}

// validPisteTypes listet zulässige OSM piste:type-Werte.
var validPisteTypes = map[string]bool{
	"downhill":   true,
	"nordic":     true,
	"skitour":    true,
	"sled":       true,
	"hike":       true,
	"sleigh":     true,
	"ice_skate":  true,
	"snow_park":  true,
	"playground": true,
	"fatbike":    true,
	"connection": true,
}

// validPisteDifficulties listet zulässige OSM piste:difficulty-Werte.
var validPisteDifficulties = map[string]bool{
	"novice":       true,
	"easy":         true,
	"intermediate": true,
	"advanced":     true,
	"expert":       true,
	"freeride":     true,
	"extreme":      true,
}

// validPisteGroomings listet zulässige OSM piste:grooming-Werte.
var validPisteGroomings = map[string]bool{
	"classic":         true,
	"skating":         true,
	"classic+skating": true,
	"mogul":           true,
	"backcountry":     true,
	"scooter":         true,
	"no":              true,
}

// junctionKeywords listet alle bekannten Knotenpunkt-Bezeichnungen auf.
var junctionKeywords = []string{
	"fahrradknotenpunkt", "radknotenpunkt", "wanderknotenpunkt", "reitknotenpunkt", "skateknotenpunkt",
	"fahrradknoten", "radknoten", "wanderknoten", "reitknoten", "skateknoten",
	"knotenpunkt", "knotenpunkte", "knoten",
	"fietsknooppunt", "wandelknooppunt", "ruiterknooppunt", "skateknooppunt",
	"knooppunt", "knp.", "knp",
	"point-nœud", "point-noeud", "point nœud", "point noeud",
	"cycle node", "walking node", "junction", "node",
	"kp.", "kp", "pn.", "pn",
}

// parseRouteTypes zerlegt Semikolon-getrennte route=*-Werte in eindeutige, zulässige Modi.
// Synonyme derselben Relation (foot/walking/hiking sowie ski/piste) werden dedupliziert,
// während unterschiedliche Modi (z. B. hiking;bicycle) getrennt erhalten bleiben.
func parseRouteTypes(raw string) []string {
	if strings.TrimSpace(raw) == "" {
		return nil
	}

	parts := strings.Split(raw, ";")
	var result []string
	seen := make(map[string]bool, len(parts))
	hikingIdx := -1
	pisteIdx := -1

	for _, part := range parts {
		rt := strings.ToLower(strings.TrimSpace(part))
		if !validRoutes[rt] || seen[rt] {
			continue
		}
		seen[rt] = true

		switch rt {
		case "hiking", "foot", "walking":
			if hikingIdx >= 0 {
				if rt == "hiking" {
					result[hikingIdx] = "hiking"
				}
				continue
			}
			hikingIdx = len(result)
			result = append(result, rt)
		case "piste", "ski":
			if pisteIdx >= 0 {
				if rt == "piste" {
					result[pisteIdx] = "piste"
				}
				continue
			}
			pisteIdx = len(result)
			result = append(result, rt)
		default:
			result = append(result, rt)
		}
	}

	return result
}

// extractNetworkTokens zerlegt ein network-Tag an Standard-Trennzeichen in Kleinbuchstaben-Tokens.
func extractNetworkTokens(net string) []string {
	if strings.TrimSpace(net) == "" {
		return nil
	}
	return strings.FieldsFunc(strings.ToLower(net), func(r rune) bool {
		return unicode.IsSpace(r) || r == ';' || r == ',' || r == '/' || r == '|'
	})
}

// isLongDistanceNetwork prüft, ob ein network-Tag eine internationale oder nationale Ebene enthält.
func isLongDistanceNetwork(net string) bool {
	for _, tok := range extractNetworkTokens(net) {
		switch tok {
		case "iwn", "icn", "ihn", "iin", "nwn", "ncn", "nhn", "nin":
			return true
		}
	}
	return false
}

// isNodeEndpointRef prüft, ob ein String eine plausible Knotenpunkt-Kennung ist
// (1–4 alphanumerische ASCII-Zeichen mit 1–3 Ziffern, z. B. "01", "7", "12a", "KP01").
func isNodeEndpointRef(s string) bool {
	s = strings.TrimSpace(s)
	if len(s) == 0 || len(s) > 4 {
		return false
	}
	digits := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= '0' && c <= '9':
			digits++
		case (c >= 'a' && c <= 'z') || (c >= 'A' && c <= 'Z'):
			// Erlaubte Buchstaben (z. B. "12a", "K1", "KP01")
		default:
			return false
		}
	}
	return digits >= 1 && digits <= 3
}

// isNodeToNodeRef prüft, ob ein String eine Knoten-zu-Knoten-Verbindung darstellt (z. B. "01-02", "12 – 34").
func isNodeToNodeRef(s string) bool {
	s = strings.TrimSpace(s)
	sepIdx := -1
	sepLen := 0
	for i, r := range s {
		if r == '-' || r == '–' || r == '—' {
			if sepIdx != -1 {
				return false
			}
			sepIdx = i
			sepLen = utf8.RuneLen(r)
		}
	}
	if sepIdx <= 0 || sepIdx+sepLen >= len(s) {
		return false
	}
	return isNodeEndpointRef(s[:sepIdx]) && isNodeEndpointRef(s[sepIdx+sepLen:])
}

// isInactiveRouteState prüft, ob ein state-Tag einen geplanten oder inaktiven Zustand enthält.
func isInactiveRouteState(state string) bool {
	if strings.TrimSpace(state) == "" {
		return false
	}
	for _, tok := range extractNetworkTokens(state) {
		if inactiveRouteStates[tok] {
			return true
		}
	}
	return false
}

// normalizePisteType liefert den ersten gültigen piste:type-Wert (inkl. Semikolon-Unterstützung).
func normalizePisteType(raw string) string {
	for _, part := range strings.Split(raw, ";") {
		clean := strings.ToLower(strings.TrimSpace(part))
		if validPisteTypes[clean] {
			return clean
		}
	}
	return ""
}

// normalizePisteDifficulty liefert den ersten gültigen piste:difficulty-Wert.
func normalizePisteDifficulty(raw string) string {
	for _, part := range strings.Split(raw, ";") {
		clean := strings.ToLower(strings.TrimSpace(part))
		if validPisteDifficulties[clean] {
			return clean
		}
	}
	return ""
}

// normalizePisteGrooming normalisiert piste:grooming-Werte (inkl. classic;skating -> classic+skating).
func normalizePisteGrooming(raw string) string {
	clean := strings.ToLower(strings.TrimSpace(raw))
	if clean == "" {
		return ""
	}
	if validPisteGroomings[clean] {
		return clean
	}

	var hasClassic, hasSkating bool
	var firstValid string
	for _, part := range strings.FieldsFunc(clean, func(r rune) bool {
		return r == ';' || r == '+' || r == ',' || unicode.IsSpace(r)
	}) {
		switch part {
		case "classic":
			hasClassic = true
		case "skating":
			hasSkating = true
		}
		if firstValid == "" && validPisteGroomings[part] {
			firstValid = part
		}
	}

	if hasClassic && hasSkating {
		return "classic+skating"
	}
	return firstValid
}

// sanitizeJunctionName bereinigt Name von redundanten Präfixen und Suffixen.
func sanitizeJunctionName(name, ref string) string {
	rawName := strings.TrimSpace(name)
	if rawName == "" {
		return ""
	}

	cleanRef := strings.TrimSpace(ref)

	if cleanRef != "" && strings.EqualFold(rawName, cleanRef) {
		return ""
	}
	if isPureJunctionKeyword(rawName) || isPureReference(rawName, cleanRef) {
		return ""
	}

	// 1. Führende Präfixe entfernen
	cleaned := stripJunctionPrefixAndRef(rawName, cleanRef)

	// 2. Nachgestellte Klammern/Suffixe entfernen (z. B. "Marktplatz (52)" -> "Marktplatz")
	cleaned = stripJunctionSuffix(cleaned, cleanRef)

	if cleaned == "" ||
		(cleanRef != "" && strings.EqualFold(cleaned, cleanRef)) ||
		isPureJunctionKeyword(cleaned) ||
		isPureReference(cleaned, cleanRef) {
		return ""
	}

	return cleaned
}

// isPureJunctionKeyword prüft, ob der String ausschließlich aus einem bekannten Schlüsselwort besteht.
func isPureJunctionKeyword(s string) bool {
	lower := strings.ToLower(strings.TrimSpace(s))
	for _, kw := range junctionKeywords {
		if lower == kw {
			return true
		}
	}
	return false
}

func isPureReference(s, ref string) bool {
	t := strings.TrimSpace(s)
	t = strings.Trim(t, "()[]{}")
	lower := strings.ToLower(t)

	prefixes := []string{"nr.", "nr", "no.", "no", "knp.", "knp", "kp.", "kp", "pn.", "pn", "#"}
	for _, p := range prefixes {
		if strings.HasPrefix(lower, p) {
			rest := lower[len(p):]
			if len(rest) == 0 || isSeparatorRune([]rune(rest)[0]) || unicode.IsDigit([]rune(rest)[0]) {
				lower = strings.TrimSpace(trimLeadingSeparators(rest))
				break
			}
		}
	}

	if lower == "" {
		return true
	}

	if ref != "" && lower == strings.ToLower(ref) {
		return true
	}

	hasDigit := false
	alphaCount := 0
	for _, r := range lower {
		switch {
		case unicode.IsDigit(r):
			hasDigit = true
		case unicode.IsLetter(r):
			alphaCount++
		case r == '/' || r == '-' || r == ' ' || r == '.':
			// Erlaubte Trennzeichen
		default:
			return false
		}
	}

	return hasDigit && alphaCount <= 2
}

// stripJunctionPrefixAndRef angepasst für Zifferngrenzen ohne Separator.
func stripJunctionPrefixAndRef(s, ref string) string {
	remainder := strings.TrimSpace(s)

	if strings.HasPrefix(remainder, "(") || strings.HasPrefix(remainder, "[") {
		closeIdx := strings.IndexAny(remainder, ")]")
		if closeIdx != -1 {
			inside := strings.TrimSpace(remainder[1:closeIdx])
			if isPureReference(inside, ref) || isPureJunctionKeyword(inside) || stripJunctionPrefixAndRef(inside, ref) == "" {
				remainder = strings.TrimSpace(remainder[closeIdx+1:])
			}
		}
	}

	lower := strings.ToLower(remainder)
	matchedKeyword := ""
	for _, kw := range junctionKeywords {
		if strings.HasPrefix(lower, kw) {
			rest := lower[len(kw):]
			if len(rest) == 0 {
				matchedKeyword = kw
				break
			}
			r, _ := utf8.DecodeRuneInString(rest)
			// Ziffern direkt hinter Schlüsselwörtern ebenfalls als Wortgrenze anerkennen (z. B. Fahrradknotenpunkt02)
			if isSeparatorRune(r) || unicode.IsDigit(r) {
				matchedKeyword = kw
				break
			}
		}
	}

	if matchedKeyword != "" {
		remainder = remainder[len(matchedKeyword):]
	}
	remainder = trimLeadingSeparators(remainder)

	tokens := strings.Fields(remainder)
	if len(tokens) > 0 {
		firstToken := strings.Trim(tokens[0], "()[]{},:-/#–—")
		firstTokenLower := strings.ToLower(firstToken)

		isRefMatch := ref != "" && strings.EqualFold(firstToken, ref)
		isPrefixWord := firstTokenLower == "nr" || firstTokenLower == "nr." ||
			firstTokenLower == "no" || firstTokenLower == "no." ||
			firstTokenLower == "kp" || firstTokenLower == "kp." ||
			firstTokenLower == "knp" || firstTokenLower == "knp." ||
			firstTokenLower == "pn" || firstTokenLower == "pn." ||
			firstTokenLower == "#"

		isRefToken := (matchedKeyword != "" || isPrefixWord) && isPureReference(firstToken, ref)

		if isRefMatch || isRefToken || isPrefixWord {
			remainder = strings.TrimPrefix(remainder, tokens[0])
			remainder = trimLeadingSeparators(remainder)

			if isPrefixWord {
				subTokens := strings.Fields(remainder)
				if len(subTokens) > 0 && isPureReference(strings.Trim(subTokens[0], "()[]{},:-/#–—"), ref) {
					remainder = strings.TrimPrefix(remainder, subTokens[0])
					remainder = trimLeadingSeparators(remainder)
				}
			}
		}
	}

	return strings.TrimSpace(remainder)
}

// stripJunctionSuffix entfernt redundante Anhänge wie "(52)", "(Kp 52)" oder "- Knoten 52".
func stripJunctionSuffix(s, ref string) string {
	t := strings.TrimSpace(s)
	seps := []string{", ", " - ", " – ", " — ", " / ", ": "}

	for {
		changed := false

		// 1. Klammerausdrücke am Ende prüfen
		if idx := strings.LastIndex(t, "("); idx != -1 && strings.HasSuffix(t, ")") {
			inside := strings.TrimSuffix(t[idx+1:], ")")
			if isPureReference(inside, ref) || isPureJunctionKeyword(inside) || stripJunctionPrefixAndRef(inside, ref) == "" {
				t = strings.TrimSpace(t[:idx])
				changed = true
			}
		}

		// 2. Trennzeichen am Ende prüfen
		for _, sep := range seps {
			if idx := strings.LastIndex(t, sep); idx != -1 {
				tail := strings.TrimSpace(t[idx+len(sep):])
				if isPureReference(tail, ref) || isPureJunctionKeyword(tail) || stripJunctionPrefixAndRef(tail, ref) == "" {
					t = strings.TrimSpace(t[:idx])
					changed = true
					break
				}
			}
		}

		if !changed {
			break
		}
	}

	// Falls nach Entfernung des Präfixes nur noch Klammern übrig blieben
	t = strings.Trim(t, "()[]{}")

	return strings.TrimSpace(t)
}

func isSeparatorRune(r rune) bool {
	return unicode.IsSpace(r) || strings.ContainsRune(":-/#.,–—", r)
}

func trimLeadingSeparators(s string) string {
	return strings.TrimLeftFunc(s, isSeparatorRune)
}

// normalizeOSMCSymbol normalisiert OSM-Wegmarkierungen unter Tolerierung von Trailing-Colons.
func normalizeOSMCSymbol(s string) (string, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return "", false
	}

	if strings.Contains(s, ";") {
		for _, sub := range strings.Split(s, ";") {
			if norm, ok := normalizeOSMCSymbol(sub); ok {
				return norm, true
			}
		}
		return "", false
	}

	// Trailing-Colons trimmen, sofern dadurch ein valides Format entsteht
	s = strings.TrimRight(s, ":")

	parts := strings.Split(s, ":")
	if len(parts) < 2 || len(parts) > 6 {
		return "", false
	}

	trimmed := make([]string, len(parts))
	for i, p := range parts {
		trimmed[i] = strings.TrimSpace(p)
	}

	// 1. waycolor (Pflichtangabe)
	if len(trimmed[0]) == 0 || !isAlphanumericOrHyphen(trimmed[0]) {
		return "", false
	}

	// 2. background (optional)
	if trimmed[1] != "" && !isAlphanumericOrHyphen(trimmed[1]) {
		return "", false
	}

	// 3. foreground (optional)
	if len(trimmed) >= 3 && trimmed[2] != "" && !isForegroundSymbolValid(trimmed[2]) {
		return "", false
	}

	switch len(trimmed) {
	case 4:
		if len(trimmed[3]) > 24 {
			return "", false
		}
	case 5:
		if len(trimmed[3]) > 24 || len(trimmed[4]) > 24 {
			return "", false
		}
		if trimmed[4] != "" && !isAlphanumericOrHyphen(trimmed[4]) {
			return "", false
		}
	case 6:
		if trimmed[3] != "" && !isAlphanumericOrHyphen(trimmed[3]) {
			return "", false
		}
		if len(trimmed[4]) > 24 || len(trimmed[5]) > 24 {
			return "", false
		}
		if trimmed[5] != "" && !isAlphanumericOrHyphen(trimmed[5]) {
			return "", false
		}
	}

	return strings.Join(trimmed, ":"), true
}

func isForegroundSymbolValid(s string) bool {
	// Erlaubt Alphanumerik, Hyphen, Unterstriche sowie gängige grafische UTF-8 Symbole
	for _, r := range s {
		if unicode.IsLetter(r) || unicode.IsDigit(r) || r == '_' || r == '-' || r == '.' ||
			r == '○' || r == '▲' || r == '△' || r == '■' || r == '□' || r == '◆' || r == '◇' ||
			r == '⌂' || r == '⚒' || r == '⚡' || r == '⛵' || r == '♛' || r == '⚜' || r == '✕' ||
			r == '⊥' || r == '▼' || r == '▽' || r == '❚' || r == '=' || r == '+' || r == '/' || r == '\\' {
			continue
		}
		return false
	}
	return true
}

func isAlphanumericOrHyphen(s string) bool {
	for _, r := range s {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '_' && r != '-' {
			return false
		}
	}
	return true
}

// parseOSMDistance wandelt Entfernungs-Strings in Kilometer um.
func parseOSMDistance(raw string) float64 {
	raw = strings.TrimSpace(strings.ToLower(raw))
	if raw == "" {
		return 0
	}
	matches := distRegex.FindStringSubmatch(raw)
	if len(matches) < 2 {
		return 0
	}
	numStr := strings.ReplaceAll(matches[1], ",", ".")
	val, err := strconv.ParseFloat(numStr, 64)
	if err != nil {
		return 0
	}
	unit := ""
	if len(matches) >= 3 {
		unit = matches[2]
	}
	switch unit {
	case "m":
		return math.Round((val/1000.0)*100) / 100
	case "miles", "mi":
		return math.Round((val*1.60934)*100) / 100
	default:
		return math.Round(val*100) / 100
	}
}

// joinUnique vereint Strings unter Ausschluss von Duplikaten und Leereinträgen.
func joinUnique(items []string, sep string) string {
	seen := make(map[string]bool, len(items))
	var unique []string
	for _, item := range items {
		item = strings.TrimSpace(item)
		if item != "" && !seen[item] {
			seen[item] = true
			unique = append(unique, item)
		}
	}
	return strings.Join(unique, sep)
}
