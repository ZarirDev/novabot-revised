package nlu

import (
	"fmt"

	ort "github.com/yalue/onnxruntime_go"
)

// MiniLMEmbedder wraps an ONNX MiniLM sentence-embedding model.
type MiniLMEmbedder struct {
	session   *ort.DynamicAdvancedSession
	tokenizer *WordPieceTokenizer
	maxLen    int
}

func NewMiniLMEmbedder(modelPath, vocabPath string, maxLen int) (*MiniLMEmbedder, error) {
	tok, err := NewWordPieceTokenizer(vocabPath, maxLen)
	if err != nil {
		return nil, fmt.Errorf("tokenizer: %w", err)
	}
	sess, err := ort.NewDynamicAdvancedSession(modelPath,
		[]string{"input_ids", "attention_mask", "token_type_ids"},
		[]string{"last_hidden_state"}, nil)
	if err != nil {
		return nil, fmt.Errorf("onnx session: %w", err)
	}
	return &MiniLMEmbedder{session: sess, tokenizer: tok, maxLen: maxLen}, nil
}

// Embed returns a mean-pooled, L2-normalized sentence embedding.
func (e *MiniLMEmbedder) Embed(text string) ([]float32, error) {
	ids, mask, types := e.tokenizer.Encode(text)
	n := e.maxLen

	idTensor, err := ort.NewTensor(ort.NewShape(1, int64(n)), ids)
	if err != nil {
		return nil, err
	}
	maskTensor, err := ort.NewTensor(ort.NewShape(1, int64(n)), mask)
	if err != nil {
		return nil, err
	}
	typeTensor, err := ort.NewTensor(ort.NewShape(1, int64(n)), types)
	if err != nil {
		return nil, err
	}

	inputs := []ort.Value{idTensor, maskTensor, typeTensor}
	outputs := make([]ort.Value, 1)
	if err := e.session.Run(inputs, outputs); err != nil {
		return nil, fmt.Errorf("run: %w", err)
	}
	defer func() {
		for _, v := range outputs {
			if v != nil {
				v.Destroy()
			}
		}
	}()

	t, ok := outputs[0].(*ort.Tensor[float32])
	if !ok {
		return nil, fmt.Errorf("unexpected output type")
	}
	data := t.GetData()
	shape := t.GetShape()
	if len(shape) != 3 {
		return nil, fmt.Errorf("unexpected output shape %v", shape)
	}
	seqLen := int(shape[1])
	hidden := int(shape[2])

	vec := make([]float32, hidden)
	var count float32
	for i := 0; i < seqLen; i++ {
		if mask[i] == 0 {
			continue
		}
		count++
		for h := 0; h < hidden; h++ {
			vec[h] += data[i*hidden+h]
		}
	}
	if count > 0 {
		for h := 0; h < hidden; h++ {
			vec[h] /= count
		}
	}
	// L2 normalize.
	var sq float64
	for _, v := range vec {
		sq += float64(v) * float64(v)
	}
	if sq > 0 {
		inv := float32(1.0 / sqrt64(sq))
		for h := range vec {
			vec[h] *= inv
		}
	}
	return vec, nil
}

func (e *MiniLMEmbedder) Close() {
	if e.session != nil {
		e.session.Destroy()
	}
}

func sqrt64(x float64) float64 {
	if x <= 0 {
		return 0
	}
	r := x
	for i := 0; i < 20; i++ {
		r = (r + x/r) / 2
	}
	return r
}
