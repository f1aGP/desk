package memory

import (
	"regexp"
	"strings"
	"unicode"
)

// Only use confirmed cues for matching. Local lexical recall is conservative:
// one isolated Han bigram in a long sentence isn't enough. A student can always
// choose a specific card when the vocabulary of two chapters differs.
var words = regexp.MustCompile(`[\p{Han}]+|[\p{Latin}][\p{Latin}0-9+#]*`)

// Shared question boilerplate is not evidence that two concepts are related.
var filler = regexp.MustCompile(`为什么|是什么|怎么|如何|请问|讲解|解释|举例|本页|本节|这段|知识点|\b(the|to|of|in|is|are|why|what|does|how|for|it|an|and|or|can|you|this|that)\b`)

func tokens(text string) []string {
	return words.FindAllString(filler.ReplaceAllString(strings.ToLower(text), " "), -1)
}

func Terms(text string) map[string]bool {
	terms := make(map[string]bool)
	for _, word := range tokens(text) {
		r := []rune(word)
		if len(r) < 2 {
			continue
		}
		if !unicode.Is(unicode.Han, r[0]) {
			terms[word] = true
			continue
		}
		for i := 1; i < len(r); i++ {
			terms[string(r[i-1:i+1])] = true
		}
	}
	return terms
}

func Relevance(query map[string]bool, cue string) int {
	score := 0
	for word := range Terms(cue) {
		if query[word] {
			score++
		}
	}
	// A short topic or technical name can be sufficient on its own.
	for _, word := range tokens(cue) {
		if query[word] {
			score += 2
		}
	}
	if score < 2 {
		return 0
	}
	return score
}
