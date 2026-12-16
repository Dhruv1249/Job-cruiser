package utils

import (
	"crypto/sha256"
	"regexp"
	"strings"
)

var nonWordTokenRegex = regexp.MustCompile(`[^a-z0-9]+`)

var techSearchSynonyms = map[string][]string{
	"go":         {"golang"},
	"k8s":        {"kubernetes"},
	"kubernetes": {"k8s"},
	"pg":         {"postgres", "postgresql"},
	"postgres":   {"postgresql"},
	"postgresql": {"postgres"},
	"js":         {"javascript"},
	"javascript": {"js"},
	"ts":         {"typescript"},
	"typescript": {"ts"},
	"py":         {"python"},
	"python":     {"py"},
	"tf":         {"terraform"},
	"terraform":  {"tf"},
	"aws":        {"amazon"},
	"gcp":        {"google"},
	"react":      {"reactjs"},
	"reactjs":    {"react"},
	"node":       {"nodejs"},
	"nodejs":     {"node"},
	"next":       {"nextjs"},
	"nextjs":     {"next"},
	"cpp":        {"c"},
	"csharp":     {"c"},
	"dotnet":     {"net"},
	"llm":        {"genai", "ai"},
	"genai":      {"llm", "ai"},
	"ml":         {"machine", "learning"},
	"sre":        {"reliability", "devops"},
	"devops":     {"sre", "infrastructure"},
	"fresher":    {"junior", "grad", "entry"},
	"junior":     {"fresher", "grad", "entry"},
	"backend":    {"server", "api"},
	"frontend":   {"ui", "web"},
	"fullstack":  {"full"},
}

var specialTokenAliases = map[string][]string{
	"c++":  {"cpp", "c"},
	"c#":   {"csharp", "c"},
	".net": {"dotnet", "net"},
}

/*
ComputeURLHash returns a deterministic 32-byte SHA-256 digest for the trimmed job URL.
*/
func ComputeURLHash(rawURL string) []byte {
	trimmed := strings.TrimSpace(rawURL)
	digest := sha256.Sum256([]byte(trimmed))
	return digest[:]
}

/*
BuildSearchTSQuery transforms a free-text user search string into a safe PostgreSQL tsquery expression with synonym expansion.
*/
func BuildSearchTSQuery(rawQuery string) string {
	trimmed := strings.ToLower(strings.TrimSpace(rawQuery))
	if trimmed == "" {
		return ""
	}

	rawWords := strings.Fields(trimmed)
	var groupExpressions []string

	for _, word := range rawWords {
		if aliases, foundSpecial := specialTokenAliases[word]; foundSpecial {
			var specialVariants []string
			for _, alias := range aliases {
				safeAlias := nonWordTokenRegex.ReplaceAllString(strings.ToLower(alias), "")
				if safeAlias != "" {
					specialVariants = append(specialVariants, safeAlias)
				}
			}
			if len(specialVariants) == 1 {
				groupExpressions = append(groupExpressions, specialVariants[0])
			} else if len(specialVariants) > 1 {
				groupExpressions = append(groupExpressions, "("+strings.Join(specialVariants, " | ")+")")
			}
			continue
		}

		cleaned := nonWordTokenRegex.ReplaceAllString(word, " ")
		for _, token := range strings.Fields(cleaned) {
			if token == "" {
				continue
			}
			seen := map[string]bool{token: true}
			variants := []string{token}
			if syns, ok := techSearchSynonyms[token]; ok {
				for _, syn := range syns {
					safeSyn := nonWordTokenRegex.ReplaceAllString(strings.ToLower(syn), "")
					if safeSyn != "" && !seen[safeSyn] {
						seen[safeSyn] = true
						variants = append(variants, safeSyn)
					}
				}
			}
			if len(variants) == 1 {
				groupExpressions = append(groupExpressions, variants[0])
			} else {
				groupExpressions = append(groupExpressions, "("+strings.Join(variants, " | ")+")")
			}
		}
	}

	if len(groupExpressions) == 0 {
		return ""
	}
	return strings.Join(groupExpressions, " & ")
}
