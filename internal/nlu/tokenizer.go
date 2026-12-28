package nlu

import (
	"bufio"
	"fmt"
	"os"
	"strings"
)

// WordPieceTokenizer implements a basic BERT WordPiece tokenizer.
type WordPieceTokenizer struct {
	vocab    map[string]int
	invVocab map[int]string
	unkToken string
	clsToken string
	sepToken string
	padToken string
	maxLen   int
}

func NewWordPieceTokenizer(vocabPath string, maxLen int) (*WordPieceTokenizer, error) {
	f, err := os.Open(vocabPath)
	if err != nil {
		return nil, err
	}
	defer f.Close()

	t := &WordPieceTokenizer{
		vocab:    make(map[string]int),
		invVocab: make(map[int]string),
		unkToken: "[UNK]",
		clsToken: "[CLS]",
		sepToken: "[SEP]",
		padToken: "[PAD]",
		maxLen:   maxLen,
	}
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 1024*1024), 1024*1024)
	idx := 0
	for sc.Scan() {
		tok := sc.Text()
		t.vocab[tok] = idx
		t.invVocab[idx] = tok
		idx++
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return t, nil
}

func (t *WordPieceTokenizer) VocabSize() int { return len(t.vocab) }

func (t *WordPieceTokenizer) Encode(text string) (inputIDs, attentionMask, tokenTypeIDs []int64) {
	// Basic preprocessing: lowercase, split on whitespace and punctuation.
	text = strings.ToLower(strings.TrimSpace(text))
	words := strings.Fields(text)

	var tokens []string
	tokens = append(tokens, t.clsToken)
	for _, w := range words {
		// Simple wordpiece: try whole word, then subword with ## prefix.
		if _, ok := t.vocab[w]; ok {
			tokens = append(tokens, w)
			continue
		}
		// Greedy longest-match subword.
		runes := []rune(w)
		i := 0
		ok := true
		for i < len(runes) {
			var sub string
			j := len(runes)
			found := false
			for j > i {
				candidate := string(runes[i:j])
				if i > 0 {
					candidate = "##" + candidate
				}
				if _, ok := t.vocab[candidate]; ok {
					sub = candidate
					found = true
					break
				}
				j--
			}
			if !found {
				ok = false
				break
			}
			tokens = append(tokens, sub)
			i = j
		}
		if !ok {
			tokens = append(tokens, t.unkToken)
		}
	}
	tokens = append(tokens, t.sepToken)

	// Truncate.
	if len(tokens) > t.maxLen {
		tokens = tokens[:t.maxLen-1]
		tokens = append(tokens, t.sepToken)
	}

	n := len(tokens)
	inputIDs = make([]int64, t.maxLen)
	attentionMask = make([]int64, t.maxLen)
	tokenTypeIDs = make([]int64, t.maxLen)
	for i := 0; i < n; i++ {
		id, ok := t.vocab[tokens[i]]
		if !ok {
			id = t.vocab[t.unkToken]
		}
		inputIDs[i] = int64(id)
		attentionMask[i] = 1
	}
	// padding already zero.
	return
}

func (t *WordPieceTokenizer) Decode(ids []int64) string {
	var parts []string
	for _, id := range ids {
		tok, ok := t.invVocab[int(id)]
		if !ok {
			continue
		}
		if tok == t.clsToken || tok == t.sepToken || tok == t.padToken {
			continue
		}
		if strings.HasPrefix(tok, "##") {
			if len(parts) > 0 {
				parts[len(parts)-1] += tok[2:]
			} else {
				parts = append(parts, tok[2:])
			}
		} else {
			parts = append(parts, tok)
		}
	}
	return strings.Join(parts, " ")
}

var _ = fmt.Sprintf
