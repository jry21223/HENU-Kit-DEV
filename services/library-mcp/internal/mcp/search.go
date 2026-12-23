package mcp

import (
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"

	"henukit.dev/library-mcp/internal/libraryclient"
)

// courseAliasReplacements maps common Chinese/English course abbreviations to
// canonical catalog phrases. Keys with boundaryOnly=true only expand when the
// entire token or subject equals the key so short ASCII terms like "os" do not
// match unrelated substrings such as "ios".
type courseAlias struct {
	alias        string
	expansions   []string
	boundaryOnly bool
}

var courseAliases = []courseAlias{
	{alias: "高数上", expansions: []string{"高等数学a(1)", "高等数学上"}},
	{alias: "高数下", expansions: []string{"高等数学a(2)", "高等数学b(2)", "高等数学下"}},
	{alias: "高数", expansions: []string{"高等数学"}},
	{alias: "线代", expansions: []string{"线性代数"}},
	{alias: "概统", expansions: []string{"概率论与数理统计"}},
	{alias: "概率论", expansions: []string{"概率论与数理统计"}},
	{alias: "概率", expansions: []string{"概率论与数理统计"}},
	{alias: "大物实验", expansions: []string{"大学物理实验"}},
	{alias: "大物", expansions: []string{"大学物理"}},
	{alias: "大英四级", expansions: []string{"大学英语四级"}},
	{alias: "大英六级", expansions: []string{"大学英语六级"}},
	{alias: "四级", expansions: []string{"大学英语四级"}},
	{alias: "六级", expansions: []string{"大学英语六级"}},
	{alias: "cet4", expansions: []string{"大学英语四级"}, boundaryOnly: true},
	{alias: "cet-4", expansions: []string{"大学英语四级"}, boundaryOnly: true},
	{alias: "cet6", expansions: []string{"大学英语六级"}, boundaryOnly: true},
	{alias: "cet-6", expansions: []string{"大学英语六级"}, boundaryOnly: true},
	{alias: "计网", expansions: []string{"计算机网络"}},
	{alias: "计组", expansions: []string{"计算机组成原理"}},
	{alias: "组成原理", expansions: []string{"计算机组成原理"}},
	{alias: "计导", expansions: []string{"计算机科学导论"}},
	{alias: "操作系统", expansions: []string{"计算机操作系统"}},
	{alias: "os", expansions: []string{"计算机操作系统"}, boundaryOnly: true},
	{alias: "数据库", expansions: []string{"数据库系统原理"}},
	{alias: "离散", expansions: []string{"离散数学"}},
	{alias: "数电", expansions: []string{"数字逻辑"}},
	{alias: "模电", expansions: []string{"电工电子技术基础"}},
	{alias: "电工电子", expansions: []string{"电工电子技术基础"}},
	{alias: "电工", expansions: []string{"电工电子技术基础"}},
	{alias: "软工", expansions: []string{"软件工程"}},
	{alias: "软测", expansions: []string{"软件质量与测试"}},
	{alias: "软件测试", expansions: []string{"软件质量与测试"}},
	{alias: "软管", expansions: []string{"软件项目管理"}},
	{alias: "项目管理", expansions: []string{"软件项目管理"}},
	{alias: "体系结构", expansions: []string{"软件体系结构"}},
	{alias: "sdn", expansions: []string{"软件定义网络"}, boundaryOnly: true},
	{alias: "机器学习", expansions: []string{"机器学习与智能数据处理"}},
	{alias: "ml", expansions: []string{"机器学习与智能数据处理"}, boundaryOnly: true},
	{alias: "思修", expansions: []string{"思想道德与法治"}},
	{alias: "习概", expansions: []string{"习近平新时代中国特色社会主义思想概论"}},
	{alias: "毛概", expansions: []string{"习近平新时代中国特色社会主义思想概论"}},
	{alias: "新思想", expansions: []string{"习近平新时代中国特色社会主义思想概论"}},
	{alias: "共同体", expansions: []string{"中华民族共同体概论"}},
	{alias: "军理", expansions: []string{"军事理论"}},
	{alias: "心理", expansions: []string{"大学生心理健康教育"}},
	{alias: "心健", expansions: []string{"大学生心理健康教育"}},
	{alias: "工经", expansions: []string{"工程经济学"}},
	{alias: "移动开发", expansions: []string{"移动应用开发技术"}},
	{alias: "c语言", expansions: []string{"c语言程序设计"}},
	{alias: "cpp", expansions: []string{"c++程序设计", "c++"}, boundaryOnly: true},
	{alias: "c++", expansions: []string{"c++程序设计"}},
	{alias: "java", expansions: []string{"java程序设计"}, boundaryOnly: true},
	{alias: "python", expansions: []string{"python程序设计"}, boundaryOnly: true},
	{alias: "spring", expansions: []string{"spring与后端"}, boundaryOnly: true},
	{alias: "web", expansions: []string{"web编程基础"}, boundaryOnly: true},
	{alias: "汇编", expansions: []string{"汇编语言"}},
}

var compoundSuffixes = []string{
	"往年真题", "复习讲义", "笔记总结", "题库练习", "答案解析", "电子版教材",
	"回忆版", "真题", "讲义", "课件", "笔记", "题库", "练习", "答案", "解析", "教材", "重点", "总结", "题型",
}

var materialTypePriority = map[string]int{
	"handout":  60,
	"exam":     60,
	"answer":   50,
	"exercise": 45,
	"note":     40,
	"slides":   20,
	"textbook": 10,
}

var parenNumeralReplacer = strings.NewReplacer(
	"(一)", "(1)",
	"(二)", "(2)",
	"(三)", "(3)",
	"(四)", "(4)",
	"(五)", "(5)",
)

var punctReplacer = strings.NewReplacer(
	"（", "(",
	"）", ")",
	"【", "[",
	"】", "]",
	"：", ":",
	"，", ",",
	"、", " ",
	"—", "-",
	"–", "-",
	"－", "-",
	"＋", "+",
)

func normalizeSearchText(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(trimmed))
	for _, r := range trimmed {
		switch {
		case r == '\u3000':
			b.WriteByte(' ')
		case r >= '\uFF01' && r <= '\uFF5E':
			b.WriteRune(unicode.ToLower(r - 0xFEE0))
		default:
			b.WriteRune(unicode.ToLower(r))
		}
	}
	norm := punctReplacer.Replace(b.String())
	norm = parenNumeralReplacer.Replace(norm)
	return strings.Join(strings.Fields(norm), " ")
}

func compactSearchText(norm string) string {
	if norm == "" {
		return ""
	}
	var b strings.Builder
	b.Grow(len(norm))
	for _, r := range norm {
		switch r {
		case ' ', '(', ')', '[', ']', '-', '_', '·', ':', ',':
			continue
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

func expandNormalizedVariants(norm string) []string {
	if norm == "" {
		return nil
	}
	variants := []string{norm}
	seen := map[string]bool{norm: true}
	addVariant := func(v string) {
		if v != "" && !seen[v] {
			seen[v] = true
			variants = append(variants, v)
		}
	}

	for _, entry := range courseAliases {
		if entry.boundaryOnly {
			if norm == entry.alias {
				for _, exp := range entry.expansions {
					addVariant(exp)
				}
			}
			continue
		}
		if norm == entry.alias {
			for _, exp := range entry.expansions {
				addVariant(exp)
			}
			continue
		}
		if strings.Contains(norm, entry.alias) {
			for _, exp := range entry.expansions {
				if !strings.Contains(norm, exp) {
					addVariant(strings.ReplaceAll(norm, entry.alias, exp))
				}
			}
		}
	}
	return variants
}

func matchesSubjectFilter(subject string, filterVariants []string) bool {
	if len(filterVariants) == 0 {
		return true
	}
	subjNorm := normalizeSearchText(subject)
	subjCompact := compactSearchText(subjNorm)
	for _, fv := range filterVariants {
		if strings.Contains(subjNorm, fv) {
			return true
		}
		fvCompact := compactSearchText(fv)
		if fvCompact != "" && strings.Contains(subjCompact, fvCompact) {
			return true
		}
	}
	return false
}

func tokenizeQuery(raw string) []string {
	norm := normalizeSearchText(raw)
	if norm == "" {
		return nil
	}
	fields := strings.Fields(norm)
	out := make([]string, 0, len(fields))
	for _, tok := range fields {
		if prefix, suffix, ok := splitCompoundToken(tok); ok {
			out = append(out, prefix, suffix)
		} else {
			out = append(out, tok)
		}
	}
	return out
}

func splitCompoundToken(tok string) (string, string, bool) {
	// Never split if the token itself is a known standalone alias.
	for _, entry := range courseAliases {
		if tok == entry.alias {
			return "", "", false
		}
	}
	for _, suffix := range compoundSuffixes {
		if strings.HasSuffix(tok, suffix) && len(tok) > len(suffix) {
			prefix := strings.TrimSpace(strings.TrimSuffix(tok, suffix))
			if utf8.RuneCountInString(prefix) >= 2 {
				return prefix, suffix, true
			}
		}
	}
	return "", "", false
}

func matchScore(m libraryclient.PublicMaterial, tokens []string) (int, bool) {
	if len(tokens) == 0 {
		return 0, true
	}
	titleNorm := normalizeSearchText(m.Title)
	titleCompact := compactSearchText(titleNorm)
	subjectNorm := normalizeSearchText(m.Subject)
	subjectCompact := compactSearchText(subjectNorm)
	fileNameNorm := normalizeSearchText(m.FileName)
	roleNorm := normalizeSearchText(strings.TrimSpace(m.Role + " " + formatMaterialTypeLabel(m.Type)))
	introNorm := normalizeSearchText(m.Intro)
	introCompact := compactSearchText(introNorm)

	type normalizedTag struct {
		norm    string
		compact string
	}
	tagsNorm := make([]normalizedTag, 0, len(m.Tags))
	for _, rawTag := range m.Tags {
		tn := normalizeSearchText(rawTag)
		if tn != "" {
			tagsNorm = append(tagsNorm, normalizedTag{norm: tn, compact: compactSearchText(tn)})
		}
	}

	var attrParts []string
	if m.Attribution != nil {
		attrParts = append(attrParts, m.Attribution.Authors...)
		attrParts = append(attrParts, m.Attribution.Collectors...)
	}
	attrNorm := normalizeSearchText(strings.Join(attrParts, " "))

	score := 0
	for _, tok := range tokens {
		best := 0
		for _, variant := range expandNormalizedVariants(tok) {
			vCompact := compactSearchText(variant)
			ts := 0
			if titleNorm == variant {
				ts += 100
			} else if strings.HasPrefix(titleNorm, variant) {
				ts += 60
			} else if strings.Contains(titleNorm, variant) || (vCompact != "" && strings.Contains(titleCompact, vCompact)) {
				ts += 40
			}
			tagScore := 0
			for _, tg := range tagsNorm {
				if tg.norm == variant || (vCompact != "" && tg.compact == vCompact) {
					if tagScore < 35 {
						tagScore = 35
					}
				} else if strings.Contains(tg.norm, variant) || (vCompact != "" && strings.Contains(tg.compact, vCompact)) {
					if tagScore < 25 {
						tagScore = 25
					}
				}
			}
			ts += tagScore
			if strings.Contains(subjectNorm, variant) || (vCompact != "" && strings.Contains(subjectCompact, vCompact)) {
				ts += 25
			}
			if introNorm != "" && (strings.Contains(introNorm, variant) || (vCompact != "" && strings.Contains(introCompact, vCompact))) {
				ts += 18
			}
			if strings.Contains(fileNameNorm, variant) {
				ts += 15
			}
			if roleNorm != "" && strings.Contains(roleNorm, variant) {
				ts += 12
			}
			if attrNorm != "" && strings.Contains(attrNorm, variant) {
				ts += 10
			}
			if ts > best {
				best = ts
			}
		}
		if best == 0 {
			return 0, false
		}
		score += best
	}
	return score, true
}

func studyPriority(m libraryclient.PublicMaterial) int {
	weight := materialTypePriority[strings.ToLower(strings.TrimSpace(m.Type))]
	titleNorm := normalizeSearchText(m.Title)

	for _, kw := range []string{"考试题型", "题型", "含标准答案", "含答案", "标准答案", "考前"} {
		if strings.Contains(titleNorm, kw) {
			weight += 15
			break
		}
	}
	for _, kw := range []string{"重点", "复习总结", "知识点", "2026", "2025"} {
		if strings.Contains(titleNorm, kw) {
			weight += 5
			break
		}
	}
	if strings.Contains(titleNorm, "外部索引") {
		weight -= 5
	}
	return weight
}

func extractFileFormat(fileName string) string {
	ext := strings.TrimPrefix(strings.ToLower(strings.TrimSpace(filepath.Ext(strings.TrimSpace(fileName)))), ".")
	return ext
}
