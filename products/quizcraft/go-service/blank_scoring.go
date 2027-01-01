package quizcraft

import (
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"unicode"
)

type blankResult struct {
	Index         int    `json:"index"`
	UserValue     string `json:"user_value"`
	Correct       bool   `json:"correct"`
	ExpectedValue string `json:"expected_value"`
}

const maxInferredBlankCount = 50

var (
	blankMarkerPattern = regexp.MustCompile(`[\[【]填空\s*(\d+)[\]】]`)

	blankPunctuationReplacer = strings.NewReplacer(
		"；", ";",
		"，", ",",
		"＝", "=",
		"（", "(",
		"）", ")",
		"：", ":",
		"［", "[",
		"］", "]",
		"｛", "{",
		"｝", "}",
		"＋", "+",
		"－", "-",
		"＜", "<",
		"＞", ">",
		"＠", "@",
		"“", "\"",
		"”", "\"",
		"‘", "'",
		"’", "'",
	)
)

func inferBlankCountFromRaw(content string, rawAnswer []byte) int {
	var expected any
	if len(rawAnswer) > 0 {
		_ = json.Unmarshal(rawAnswer, &expected)
	}
	return inferBlankCount(content, expected)
}

func inferBlankCount(content string, expected any) int {
	stemCount := stemBlankMarkerCount(content)
	candidates := rawBlankCandidates(expected)
	if len(candidates) == 0 {
		if stemCount >= 2 {
			return stemCount
		}
		return 1
	}

	maxMultiCount := 0
	firstMultiCount := 0
	matchesStem := false
	for _, candidate := range candidates {
		count := len(splitExpectedBlankSegments(candidate))
		if count >= 2 {
			if firstMultiCount == 0 {
				firstMultiCount = count
			}
			if count > maxMultiCount {
				maxMultiCount = count
			}
			if stemCount >= 2 && count == stemCount {
				matchesStem = true
			}
		}
	}

	if maxMultiCount >= 2 {
		// Protect single-blank code answers that legitimately contain ';'
		// (e.g. `for(i=0;i<n;i++)`) when the stem explicitly marks only [填空1]
		// without asking for semicolon-separated answers.
		if stemCount == 1 && !strings.Contains(content, "分号") {
			return 1
		}
		if matchesStem {
			return stemCount
		}
		if firstMultiCount >= 2 {
			return firstMultiCount
		}
		return maxMultiCount
	}
	return 1
}

func inferBlankInputMode(content string) string {
	if strings.Contains(content, "```") || strings.Contains(content, "`@") {
		return "code"
	}
	for _, keyword := range []string{"代码", "程序", "运行结果", "输出结果", "装饰器", "表达式", "函数", "变量"} {
		if strings.Contains(content, keyword) {
			return "code"
		}
	}
	return "text"
}

func stemBlankMarkerCount(content string) int {
	matches := blankMarkerPattern.FindAllStringSubmatch(content, -1)
	highest := 0
	for _, match := range matches {
		if len(match) < 2 {
			continue
		}
		n, err := strconv.Atoi(match[1])
		if err != nil || n < 1 || n > maxInferredBlankCount {
			continue
		}
		if n > highest {
			highest = n
		}
	}
	return highest
}

func rawBlankCandidates(expected any) []string {
	switch value := expected.(type) {
	case string:
		if strings.TrimSpace(value) == "" {
			return nil
		}
		return []string{value}
	case []string:
		result := make([]string, 0, len(value))
		for _, item := range value {
			if strings.TrimSpace(item) != "" {
				result = append(result, item)
			}
		}
		return result
	case []any:
		result := make([]string, 0, len(value))
		for _, item := range value {
			if text, ok := item.(string); ok && strings.TrimSpace(text) != "" {
				result = append(result, text)
			}
		}
		return result
	default:
		return nil
	}
}

func splitExpectedBlankSegments(raw string) []string {
	normalized := strings.ReplaceAll(raw, "；", ";")
	parts := strings.Split(normalized, ";")
	for i := range parts {
		parts[i] = strings.TrimSpace(parts[i])
	}
	for len(parts) > 1 && parts[len(parts)-1] == "" {
		parts = parts[:len(parts)-1]
	}
	return parts
}

func parseSubmittedBlanks(submitted any, blankCount int) ([]string, bool) {
	if blankCount < 1 {
		blankCount = 1
	}
	switch value := submitted.(type) {
	case string:
		return parseSubmittedBlankString(value, blankCount)
	case []string:
		return parseSubmittedBlankSlice(value, blankCount)
	case []any:
		parts := make([]string, 0, len(value))
		for _, item := range value {
			text, ok := item.(string)
			if !ok {
				return nil, false
			}
			parts = append(parts, text)
		}
		return parseSubmittedBlankSlice(parts, blankCount)
	default:
		return nil, false
	}
}

func parseSubmittedBlankSlice(values []string, blankCount int) ([]string, bool) {
	if len(values) == 0 {
		return nil, false
	}
	if len(values) == 1 && blankCount >= 2 && strings.ContainsAny(values[0], ";；\n\r") {
		return parseSubmittedBlankString(values[0], blankCount)
	}
	trimmed := make([]string, len(values))
	hasNonEmpty := false
	for i, item := range values {
		trimmed[i] = strings.TrimSpace(item)
		if trimmed[i] != "" {
			hasNonEmpty = true
		}
	}
	if !hasNonEmpty {
		return nil, false
	}
	return trimmed, true
}

func parseSubmittedBlankString(raw string, blankCount int) ([]string, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, false
	}
	if blankCount == 1 {
		return []string{trimmed}, true
	}
	normalizedNewlines := strings.ReplaceAll(strings.ReplaceAll(trimmed, "\r\n", "\n"), "\r", "\n")
	if strings.ContainsAny(normalizedNewlines, ";；") {
		parts := strings.Split(strings.ReplaceAll(normalizedNewlines, "；", ";"), ";")
		for i := range parts {
			parts[i] = strings.TrimSpace(parts[i])
		}
		if len(parts) == blankCount+1 && parts[len(parts)-1] == "" {
			parts = parts[:blankCount]
		}
		return parts, true
	}
	if strings.Contains(normalizedNewlines, "\n") {
		lines := strings.Split(normalizedNewlines, "\n")
		nonEmpty := make([]string, 0, len(lines))
		for i := range lines {
			lines[i] = strings.TrimSpace(lines[i])
			if lines[i] != "" {
				nonEmpty = append(nonEmpty, lines[i])
			}
		}
		if len(nonEmpty) == blankCount {
			return nonEmpty, true
		}
		start, end := 0, len(lines)
		for start < end && lines[start] == "" {
			start++
		}
		for end > start && lines[end-1] == "" {
			end--
		}
		return lines[start:end], true
	}
	return []string{trimmed}, true
}

func isBlankOperator(r rune) bool {
	return strings.ContainsRune("=,:;()[]{}/*+-<>", r)
}

func isBlankCJK(r rune) bool {
	return unicode.Is(unicode.Han, r)
}

func normalizeBlankSegment(raw string) string {
	replaced := blankPunctuationReplacer.Replace(raw)
	collapsed := strings.ToLower(strings.Join(strings.FieldsFunc(replaced, unicode.IsSpace), " "))
	if collapsed == "" {
		return ""
	}
	runes := []rune(collapsed)
	var builder strings.Builder
	builder.Grow(len(collapsed))
	for i, r := range runes {
		if r == ' ' && i > 0 && i+1 < len(runes) {
			prev := runes[i-1]
			next := runes[i+1]
			if isBlankOperator(prev) || isBlankOperator(next) {
				continue
			}
			if isBlankCJK(prev) != isBlankCJK(next) {
				continue
			}
		}
		builder.WriteRune(r)
	}
	return builder.String()
}

func scoreBlankAnswer(content string, submitted, expected any) (bool, []blankResult) {
	blankCount := inferBlankCount(content, expected)
	rawCandidates := rawBlankCandidates(expected)
	if len(rawCandidates) == 0 {
		return false, nil
	}

	candidateSets := make([][]string, 0, len(rawCandidates))
	for _, raw := range rawCandidates {
		if blankCount == 1 {
			candidateSets = append(candidateSets, []string{strings.TrimSpace(raw)})
			continue
		}
		segs := splitExpectedBlankSegments(raw)
		if len(segs) == blankCount {
			candidateSets = append(candidateSets, segs)
		}
	}
	if len(candidateSets) == 0 {
		// Defensive fallback if candidate segment counts were inconsistent.
		fallback := splitExpectedBlankSegments(rawCandidates[0])
		blankCount = len(fallback)
		if blankCount < 1 {
			return false, nil
		}
		candidateSets = append(candidateSets, fallback)
	}

	rawParts, submittedOK := parseSubmittedBlanks(submitted, blankCount)
	alignedUser := make([]string, blankCount)
	for i := 0; i < blankCount; i++ {
		if i < len(rawParts) {
			if i == blankCount-1 && len(rawParts) > blankCount {
				alignedUser[i] = strings.Join(rawParts[i:], ";")
			} else {
				alignedUser[i] = rawParts[i]
			}
		}
	}
	userNorms := make([]string, blankCount)
	for i, val := range alignedUser {
		userNorms[i] = normalizeBlankSegment(val)
	}

	bestIndex := 0
	bestMatches := -1
	var bestSlots []bool

	for candIdx, cand := range candidateSets {
		slots := make([]bool, blankCount)
		matches := 0
		for i := 0; i < blankCount; i++ {
			if userNorms[i] != "" && userNorms[i] == normalizeBlankSegment(cand[i]) {
				slots[i] = true
				matches++
			}
		}
		if matches > bestMatches {
			bestIndex = candIdx
			bestMatches = matches
			bestSlots = slots
			if matches == blankCount {
				break
			}
		}
	}

	bestCand := candidateSets[bestIndex]
	results := make([]blankResult, blankCount)
	for i := 0; i < blankCount; i++ {
		results[i] = blankResult{
			Index:         i + 1,
			UserValue:     alignedUser[i],
			Correct:       bestSlots[i],
			ExpectedValue: bestCand[i],
		}
	}

	allCorrect := submittedOK && len(rawParts) == blankCount && bestMatches == blankCount
	return allCorrect, results
}
