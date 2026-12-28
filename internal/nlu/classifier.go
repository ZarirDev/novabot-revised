package nlu

import "math"

// IntentExample is a labeled training example for an intent.
type IntentExample struct {
	Intent string
	Text   string
}

// IntentResult is the classification output.
type IntentResult struct {
	Intent     string
	Confidence float32
}

// IntentClassifier classifies text into intents using cosine similarity
// against pre-embedded example utterances (nearest-centroid style).
type IntentClassifier struct {
	embedder *MiniLMEmbedder
	// intents: intent -> list of example embeddings
	examples map[string][][]float32
	// flattened list of (intent, embedding) for nearest-neighbor
	flat []struct {
		intent string
		vec    []float32
	}
	threshold float32
}

func NewIntentClassifier(embedder *MiniLMEmbedder, examples []IntentExample, threshold float32) (*IntentClassifier, error) {
	c := &IntentClassifier{
		embedder:  embedder,
		examples:  make(map[string][][]float32),
		threshold: threshold,
	}
	for _, ex := range examples {
		v, err := embedder.Embed(ex.Text)
		if err != nil {
			return nil, err
		}
		c.examples[ex.Intent] = append(c.examples[ex.Intent], v)
		c.flat = append(c.flat, struct {
			intent string
			vec    []float32
		}{intent: ex.Intent, vec: v})
	}
	return c, nil
}

// Classify returns the best-matching intent and its cosine similarity.
func (c *IntentClassifier) Classify(text string) (IntentResult, error) {
	v, err := c.embedder.Embed(text)
	if err != nil {
		return IntentResult{}, err
	}
	bestIntent := ""
	bestSim := float32(-1)
	for _, e := range c.flat {
		sim := cosine(v, e.vec)
		if sim > bestSim {
			bestSim = sim
			bestIntent = e.intent
		}
	}
	if bestSim < c.threshold {
		return IntentResult{Intent: "unknown", Confidence: bestSim}, nil
	}
	return IntentResult{Intent: bestIntent, Confidence: bestSim}, nil
}

func cosine(a, b []float32) float32 {
	if len(a) != len(b) {
		return 0
	}
	var dot, na, nb float64
	for i := range a {
		dot += float64(a[i]) * float64(b[i])
		na += float64(a[i]) * float64(a[i])
		nb += float64(b[i]) * float64(b[i])
	}
	if na == 0 || nb == 0 {
		return 0
	}
	return float32(dot / (math.Sqrt(na) * math.Sqrt(nb)))
}

func (c *IntentClassifier) Close() {
	if c.embedder != nil {
		c.embedder.Close()
	}
}
