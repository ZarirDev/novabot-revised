package wakeword

import (
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"sync"

	"novabot/internal/config"

	ort "github.com/yalue/onnxruntime_go"
)

const (
	melBands         = 32
	melWindowFrames  = 76
	embeddingDim     = 96
	melMaxBufferRows = 970
	melContextSample = 480 // 160 * 3 samples overlap for exact 8-frame hop in openWakeWord
)

var (
	ortInitOnce sync.Once
	ortInitErr  error
)

// FindOnnxRuntimeLib searches common locations for libonnxruntime.so, including
// the copy shipped inside the sherpa-onnx-go-linux module directory.
func FindOnnxRuntimeLib(explicit string) (string, error) {
	if explicit != "" {
		if _, err := os.Stat(explicit); err == nil {
			return explicit, nil
		}
		return "", fmt.Errorf("configured onnxruntime_lib_path not found: %s", explicit)
	}

	candidates := []string{
		"./lib/libonnxruntime.so",
		"/usr/local/lib/libonnxruntime.so",
		"/usr/lib/libonnxruntime.so",
		"/usr/lib/x86_64-linux-gnu/libonnxruntime.so",
	}

	if exe, err := os.Executable(); err == nil {
		exeDir := filepath.Dir(exe)
		candidates = append([]string{
			filepath.Join(exeDir, "libonnxruntime.so"),
			filepath.Join(exeDir, "lib", "libonnxruntime.so"),
		}, candidates...)
	}

	// Check Go module cache for sherpa-onnx-go-linux bundled libonnxruntime.so.
	var modRoots []string
	if gmc := os.Getenv("GOMODCACHE"); gmc != "" {
		modRoots = append(modRoots, gmc)
	}
	if home, err := os.UserHomeDir(); err == nil {
		modRoots = append(modRoots, filepath.Join(home, "go", "pkg", "mod"))
	}
	for _, root := range modRoots {
		matches, _ := filepath.Glob(filepath.Join(root, "github.com", "k2-fsa", "sherpa-onnx-go-linux@*", "lib", "x86_64-unknown-linux-gnu", "libonnxruntime.so*"))
		for _, m := range matches {
			candidates = append(candidates, m)
		}
	}

	for _, c := range candidates {
		if info, err := os.Stat(c); err == nil && !info.IsDir() {
			return c, nil
		}
	}
	return "", fmt.Errorf("could not locate libonnxruntime.so; set runtime.onnxruntime_lib_path in config.yaml or NOVABOT_ORT_LIB")
}

// InitRuntime initializes the global ONNX Runtime environment once.
func InitRuntime(libPath string) error {
	ortInitOnce.Do(func() {
		resolved, err := FindOnnxRuntimeLib(libPath)
		if err != nil {
			ortInitErr = err
			return
		}
		slog.Debug("initializing onnxruntime", "lib_path", resolved)
		ort.SetSharedLibraryPath(resolved)
		ortInitErr = ort.InitializeEnvironment()
	})
	return ortInitErr
}

// DestroyRuntime tears down the global ONNX Runtime environment.
func DestroyRuntime() {
	_ = ort.DestroyEnvironment()
}

// Detector executes the 3-stage openWakeWord ONNX pipeline:
//  1. melspectrogram.onnx: raw PCM -> log-mel spectrogram frames [T, 32]
//  2. embedding_model.onnx: [1, 76, 32, 1] -> [1, 1, 1, 96] embedding
//  3. hey_nova.onnx: [1, 16, 96] -> [1, 1] wake word score
type Detector struct {
	cfg    config.WakeWordConfig
	logger *slog.Logger

	melSession *ort.DynamicAdvancedSession
	embSession *ort.DynamicAdvancedSession
	clsSession *ort.DynamicAdvancedSession

	melInputName  string
	melOutputName string
	embInputName  string
	embOutputName string
	clsInputName  string
	clsOutputName string

	// Steady-state silence features computed once from melspectrogram/embedding models.
	silenceMelFrame []float32
	silenceEmb      []float32

	// Rolling buffers
	audioTail       []float32   // last melContextSample samples
	melBuffer       [][]float32 // rolling list of 32-dim normalized mel frames
	melPending      int         // mel frames added since last embedding step
	embeddingBuffer [][]float32 // rolling list of 96-dim embeddings
	consecutiveHits int
}

// NewDetector loads all three openWakeWord ONNX models.
func NewDetector(cfg config.WakeWordConfig, ortLibPath string, logger *slog.Logger) (*Detector, error) {
	if err := InitRuntime(ortLibPath); err != nil {
		return nil, fmt.Errorf("init onnxruntime: %w", err)
	}

	opts, err := ort.NewSessionOptions()
	if err != nil {
		return nil, fmt.Errorf("create ort session options: %w", err)
	}
	defer opts.Destroy()

	_ = opts.SetIntraOpNumThreads(cfg.NumThreads)
	_ = opts.SetInterOpNumThreads(1)

	melIn, melOut, err := firstIO(cfg.MelspectrogramModelPath)
	if err != nil {
		return nil, fmt.Errorf("inspect melspectrogram model: %w", err)
	}
	embIn, embOut, err := firstIO(cfg.EmbeddingModelPath)
	if err != nil {
		return nil, fmt.Errorf("inspect embedding model: %w", err)
	}
	clsIn, clsOut, err := firstIO(cfg.ModelPath)
	if err != nil {
		return nil, fmt.Errorf("inspect wake word model: %w", err)
	}
	if cfg.InputName != "" {
		clsIn = cfg.InputName
	}
	if cfg.OutputName != "" {
		clsOut = cfg.OutputName
	}

	melSession, err := ort.NewDynamicAdvancedSession(cfg.MelspectrogramModelPath, []string{melIn}, []string{melOut}, opts)
	if err != nil {
		return nil, fmt.Errorf("load melspectrogram model: %w", err)
	}
	embSession, err := ort.NewDynamicAdvancedSession(cfg.EmbeddingModelPath, []string{embIn}, []string{embOut}, opts)
	if err != nil {
		_ = melSession.Destroy()
		return nil, fmt.Errorf("load embedding model: %w", err)
	}
	clsSession, err := ort.NewDynamicAdvancedSession(cfg.ModelPath, []string{clsIn}, []string{clsOut}, opts)
	if err != nil {
		_ = melSession.Destroy()
		_ = embSession.Destroy()
		return nil, fmt.Errorf("load wake word classifier %q: %w", cfg.ModelPath, err)
	}

	d := &Detector{
		cfg:           cfg,
		logger:        logger,
		melSession:    melSession,
		embSession:    embSession,
		clsSession:    clsSession,
		melInputName:  melIn,
		melOutputName: melOut,
		embInputName:  embIn,
		embOutputName: embOut,
		clsInputName:  clsIn,
		clsOutputName: clsOut,
	}
	d.initSilenceBaseline()
	d.Reset()

	logger.Info("wake word pipeline ready",
		"name", cfg.Name,
		"model", cfg.ModelPath,
		"threshold", cfg.Threshold,
		"cls_input", clsIn,
		"cls_output", clsOut,
	)
	return d, nil
}

// initSilenceBaseline computes steady-state silence mel/embedding vectors once
// so Reset() never introduces an artificial step edge that can false-trigger.
func (d *Detector) initSilenceBaseline() {
	silenceIn := make([]float32, melContextSample+d.cfg.FrameSamples)
	mels, err := d.runMel(silenceIn)
	if err == nil && len(mels) > 0 {
		d.silenceMelFrame = append([]float32(nil), mels[len(mels)-1]...)
	} else {
		d.silenceMelFrame = make([]float32, melBands)
	}

	silWindow := make([][]float32, melWindowFrames)
	for i := range silWindow {
		silWindow[i] = d.silenceMelFrame
	}
	emb, err := d.runEmbedding(silWindow)
	if err == nil && len(emb) == embeddingDim {
		d.silenceEmb = emb
	} else {
		d.silenceEmb = make([]float32, embeddingDim)
	}
}

func firstIO(modelPath string) (string, string, error) {
	inputs, outputs, err := ort.GetInputOutputInfo(modelPath)
	if err != nil {
		return "", "", err
	}
	if len(inputs) == 0 || len(outputs) == 0 {
		return "", "", fmt.Errorf("model %s has missing input/output metadata", modelPath)
	}
	return inputs[0].Name, outputs[0].Name, nil
}

// Reset clears streaming audio, mel, and embedding buffers to steady-state silence.
func (d *Detector) Reset() {
	d.audioTail = make([]float32, melContextSample)
	d.melBuffer = make([][]float32, 0, melMaxBufferRows)
	for i := 0; i < melWindowFrames; i++ {
		frame := make([]float32, melBands)
		if len(d.silenceMelFrame) == melBands {
			copy(frame, d.silenceMelFrame)
		}
		d.melBuffer = append(d.melBuffer, frame)
	}
	d.melPending = 0
	d.embeddingBuffer = make([][]float32, 0, d.cfg.EmbeddingWindow)
	for i := 0; i < d.cfg.EmbeddingWindow; i++ {
		emb := make([]float32, embeddingDim)
		if len(d.silenceEmb) == embeddingDim {
			copy(emb, d.silenceEmb)
		}
		d.embeddingBuffer = append(d.embeddingBuffer, emb)
	}
	d.consecutiveHits = 0
}

// ProcessFrame feeds one mono 16kHz PCM chunk (typically 1280 samples / 80ms)
// through the openWakeWord pipeline. Returns (triggered, score, err).
func (d *Detector) ProcessFrame(samples []int16) (bool, float32, error) {
	chunk := make([]float32, len(samples))
	if d.cfg.NormalizeInputPCM {
		for i, s := range samples {
			chunk[i] = float32(s) / 32768.0
		}
	} else {
		// Standard openWakeWord melspectrogram.onnx consumes int16-scale floats.
		for i, s := range samples {
			chunk[i] = float32(s)
		}
	}

	var melInput []float32
	if len(d.audioTail) > 0 {
		melInput = make([]float32, len(d.audioTail)+len(chunk))
		copy(melInput, d.audioTail)
		copy(melInput[len(d.audioTail):], chunk)
	} else {
		melInput = chunk
	}

	// Retain last melContextSample samples for continuous STFT framing.
	if len(melInput) >= melContextSample {
		d.audioTail = append([]float32(nil), melInput[len(melInput)-melContextSample:]...)
	} else {
		d.audioTail = append([]float32(nil), melInput...)
	}

	// Stage 1: melspectrogram.onnx
	melFrames, err := d.runMel(melInput)
	if err != nil {
		return false, 0, fmt.Errorf("melspectrogram inference: %w", err)
	}
	if len(melFrames) == 0 {
		return false, 0, nil
	}

	for _, frame := range melFrames {
		d.melBuffer = append(d.melBuffer, frame)
		d.melPending++
	}
	if len(d.melBuffer) > melMaxBufferRows {
		d.melBuffer = d.melBuffer[len(d.melBuffer)-melMaxBufferRows:]
	}

	// Wait until we have accumulated a full step (default: 8 mel frames = 80ms).
	if len(d.melBuffer) < melWindowFrames || d.melPending < d.cfg.MelStepFrames {
		return false, 0, nil
	}

	// Run embedding + classifier for each completed step.
	var maxScore float32
	triggered := false
	for d.melPending >= d.cfg.MelStepFrames && len(d.melBuffer) >= melWindowFrames {
		end := len(d.melBuffer) - (d.melPending - d.cfg.MelStepFrames)
		if end < melWindowFrames {
			break
		}
		window := d.melBuffer[end-melWindowFrames : end]
		d.melPending -= d.cfg.MelStepFrames

		emb, err := d.runEmbedding(window)
		if err != nil {
			return false, 0, fmt.Errorf("embedding inference: %w", err)
		}
		d.embeddingBuffer = append(d.embeddingBuffer, emb)
		if len(d.embeddingBuffer) > d.cfg.EmbeddingWindow {
			d.embeddingBuffer = d.embeddingBuffer[len(d.embeddingBuffer)-d.cfg.EmbeddingWindow:]
		}

		score, err := d.runClassifier(d.embeddingBuffer)
		if err != nil {
			return false, 0, fmt.Errorf("classifier inference: %w", err)
		}
		if score > maxScore {
			maxScore = score
		}
		if score >= d.cfg.Threshold {
			d.consecutiveHits++
			if d.consecutiveHits >= d.cfg.ConsecutiveHits {
				triggered = true
				if d.cfg.ResetOnTrigger {
					d.Reset()
				} else {
					d.consecutiveHits = 0
				}
				break
			}
		} else {
			d.consecutiveHits = 0
		}
	}

	return triggered, maxScore, nil
}

func (d *Detector) runMel(input []float32) ([][]float32, error) {
	inTensor, err := ort.NewTensor(ort.NewShape(1, int64(len(input))), input)
	if err != nil {
		return nil, err
	}
	defer inTensor.Destroy()

	outputs := []ort.Value{nil}
	if err := d.melSession.Run([]ort.Value{inTensor}, outputs); err != nil {
		return nil, err
	}
	defer outputs[0].Destroy()

	outTensor, ok := outputs[0].(*ort.Tensor[float32])
	if !ok {
		return nil, fmt.Errorf("unexpected mel output tensor type")
	}
	data := outTensor.GetData()
	numFrames := len(data) / melBands
	if numFrames <= 0 {
		return nil, nil
	}

	frames := make([][]float32, numFrames)
	div := d.cfg.MelNormDivisor
	off := d.cfg.MelNormOffset
	for r := 0; r < numFrames; r++ {
		row := make([]float32, melBands)
		base := r * melBands
		for c := 0; c < melBands; c++ {
			row[c] = (data[base+c] / div) + off
		}
		frames[r] = row
	}
	return frames, nil
}

func (d *Detector) runEmbedding(melWindow [][]float32) ([]float32, error) {
	flat := make([]float32, melWindowFrames*melBands)
	for r := 0; r < melWindowFrames; r++ {
		copy(flat[r*melBands:(r+1)*melBands], melWindow[r])
	}
	inTensor, err := ort.NewTensor(ort.NewShape(1, melWindowFrames, melBands, 1), flat)
	if err != nil {
		return nil, err
	}
	defer inTensor.Destroy()

	outputs := []ort.Value{nil}
	if err := d.embSession.Run([]ort.Value{inTensor}, outputs); err != nil {
		return nil, err
	}
	defer outputs[0].Destroy()

	outTensor, ok := outputs[0].(*ort.Tensor[float32])
	if !ok {
		return nil, fmt.Errorf("unexpected embedding output tensor type")
	}
	data := outTensor.GetData()
	if len(data) != embeddingDim {
		return nil, fmt.Errorf("expected %d-dim embedding, got %d", embeddingDim, len(data))
	}
	emb := make([]float32, embeddingDim)
	copy(emb, data)
	return emb, nil
}

func (d *Detector) runClassifier(embeddings [][]float32) (float32, error) {
	win := d.cfg.EmbeddingWindow
	flat := make([]float32, win*embeddingDim)
	for r := 0; r < win; r++ {
		copy(flat[r*embeddingDim:(r+1)*embeddingDim], embeddings[r])
	}
	inTensor, err := ort.NewTensor(ort.NewShape(1, int64(win), embeddingDim), flat)
	if err != nil {
		return 0, err
	}
	defer inTensor.Destroy()

	outputs := []ort.Value{nil}
	if err := d.clsSession.Run([]ort.Value{inTensor}, outputs); err != nil {
		return 0, err
	}
	defer outputs[0].Destroy()

	outTensor, ok := outputs[0].(*ort.Tensor[float32])
	if !ok {
		return 0, fmt.Errorf("unexpected classifier output tensor type")
	}
	data := outTensor.GetData()
	if len(data) == 0 {
		return 0, fmt.Errorf("classifier returned empty output")
	}
	return data[0], nil
}

// Close releases all three ONNX sessions.
func (d *Detector) Close() {
	if d == nil {
		return
	}
	if d.clsSession != nil {
		_ = d.clsSession.Destroy()
	}
	if d.embSession != nil {
		_ = d.embSession.Destroy()
	}
	if d.melSession != nil {
		_ = d.melSession.Destroy()
	}
}
