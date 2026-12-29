package tokenkit

import (
	"unicode/utf8"

	"github.com/tiktoken-go/tokenizer"
)

// countTextSpan reuses counts for repeated fragments of a single long input.
// The cache is bounded and local: its substring keys must not outlive the call.
func countTextSpan(encoder tokenizer.Codec, text string) int {
	if len(text) < 4096 {
		n, _ := encoder.Count(text)
		return n
	}

	const maxFragments = 2048
	counts := make(map[string]int)
	total, start, hits := 0, 0, 0
	for i := 1; i < len(text); i++ {
		if !tokenBoundary(text, i) {
			continue
		}
		fragment := text[start:i]
		n, ok := counts[fragment]
		if ok {
			hits++
		} else {
			// Mostly unique text is cheaper to count in bulk. Check at the
			// first 128 misses and each time the bounded table fills up.
			if (len(counts) == 128 || len(counts) == maxFragments) && hits*4 < len(counts) {
				break
			}
			if len(counts) == maxFragments {
				clear(counts)
				hits = 0
			}
			var err error
			n, err = encoder.Count(fragment)
			if err != nil {
				// Never reuse a partial result. Preserve the original whole-span
				// behavior if the encoder cannot tokenize a fragment.
				n, _ = encoder.Count(text)
				return n
			}
			counts[fragment] = n
		}
		total += n
		start = i
	}
	n, err := encoder.Count(text[start:])
	if err != nil && start != 0 {
		n, _ = encoder.Count(text)
		return n
	}
	return total + n
}

// The pinned cl100k and o200k tokenizers merge only within a regex match.
// ASCII letters can continue into a contraction, numbers form separate runs,
// and punctuation can absorb a newline and following slashes. Leave whitespace
// runs and non-ASCII transitions intact so lookahead sees the original input.
func tokenBoundary(text string, i int) bool {
	prev, next := text[i-1], text[i]
	if prev >= utf8.RuneSelf || next >= utf8.RuneSelf {
		return false
	}
	switch runClassOf(rune(prev)) {
	case runLetter:
		return next != '\'' && runClassOf(rune(next)) != runLetter
	case runNumber:
		return runClassOf(rune(next)) != runNumber
	case runSpace:
		return prev == '\n' && next >= '!' && next != '/'
	default:
		return next >= '0' && next <= '9'
	}
}
