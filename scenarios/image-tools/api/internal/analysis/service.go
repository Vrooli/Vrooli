package analysis

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"image-tools/internal/modelenv"

	"github.com/google/uuid"
	sharedcapacity "github.com/vrooli/vrooli/packages/capacity"
	"image-tools/internal/models"
	"image-tools/internal/posemap"
	"image-tools/internal/safety"
	"image-tools/internal/sidecar"
	corestorage "github.com/vrooli/api-core/storage"
)

// Config configures a Service.
type Config struct {
	// MaintenanceFile defines the live window during which OCR waits.
	MaintenanceFile string
	// ModelInstalled reports whether a model's weights are on disk. Required for
	// the model-backed ops (ocr/nsfw); probe never consults it.
	ModelInstalled func(modelID string) bool
	// AcquireModel makes a missing model's governed weights present before
	// admission takes any lease (nil keeps the "not installed" refusal).
	AcquireModel func(ctx context.Context, modelID, jobID string, emit func(progress int, message string)) error
	// AcquireModelUse holds shared ownership while NSFW inference reads model
	// files; production shares this gate with the Installer and AI engine.
	AcquireModelUse func(modelID string) (release func(), err error)
	// AcquireCapacity is the shared host admission owner. Production supplies
	// capacity.AcquireScoped; nil is reserved for isolated domain tests.
	AcquireCapacity func(context.Context, sharedcapacity.Work) (*sharedcapacity.Scope, error)
	ModelRAMBytes   func(string) (int64, error)
	ModelReady      func(context.Context, string) (bool, string)
	// ModelsRoot is the absolute directory model weights live under (per model:
	// <ModelsRoot>/models/<id>).
	ModelsRoot string
	// SelectModel is the catalog's selection for an operation (the same code
	// `models select` runs: effective enabled state, the operator's pin, rights and
	// host fit). Nil keeps the built-in defaults, tesseract for OCR.
	SelectModel func(ctx context.Context, operation string) (models.Model, error)
	// PythonProgram is the absolute interpreter path from image-tools' private
	// lock-pinned venv. An empty value leaves model-backed analysis unavailable;
	// NSFW must never fall back to the host's shared Python installation.
	PythonProgram string
	// NSFWThreshold is an optional override of the primary classifier's decision
	// threshold. It exists for tests and one-off operators; production uses the
	// resolved safety.ReviewProfile so the analysis op and the generation reviewer
	// agree. A value <= 0 keeps the profile's threshold.
	NSFWThreshold float64
	// ReviewProfile is the same declarative reviewer profile the generation
	// reviewer uses. Its classifiers and thresholds drive nsfw_classify and the
	// advisory auto-scan. Zero resolves to the local default.
	ReviewProfile safety.ReviewProfile
	// LookPath / Run are injected for testing; nil ⇒ real os/exec.
	LookPath lookPathFunc
	Run      cmdOutput
	Logger   *log.Logger
}

// Service runs the model-backed analysis ops (OCR, NSFW). Probe is a free
// function (no deps).
type Service struct {
	maintenanceFile string
	modelInstalled  func(string) bool
	acquireModel    func(context.Context, string, string, func(int, string)) error
	acquireCapacity func(context.Context, sharedcapacity.Work) (*sharedcapacity.Scope, error)
	modelRAMBytes   func(string) (int64, error)
	modelReady      func(context.Context, string) (bool, string)
	acquireModelUse func(string) (func(), error)
	modelsRoot      string
	selectModel     func(context.Context, string) (models.Model, error)
	pythonProgram   string
	threshold       float64
	profile         safety.ReviewProfile
	lookPath        lookPathFunc
	run             cmdOutput
	logger          *log.Logger
}

// NewService validates cfg and returns the service.
func NewService(cfg Config) (*Service, error) {
	if cfg.ModelInstalled == nil {
		return nil, fmt.Errorf("analysis: ModelInstalled is required")
	}
	thr := cfg.NSFWThreshold
	if thr <= 0 && len(cfg.ReviewProfile.Classifiers) > 0 {
		thr = cfg.ReviewProfile.Classifiers[0].Threshold
	}
	if thr <= 0 {
		thr = 0.5
	}
	profile := cfg.ReviewProfile.Clone()
	if len(profile.Classifiers) == 0 {
		profile = safety.DefaultReviewProfile(safety.TierLocal)
	}
	if cfg.NSFWThreshold > 0 && len(profile.Classifiers) > 0 {
		profile.Classifiers[0].Threshold = cfg.NSFWThreshold
	}
	logger := cfg.Logger
	if logger == nil {
		logger = log.Default()
	}
	return &Service{
		maintenanceFile: cfg.MaintenanceFile,
		modelInstalled:  cfg.ModelInstalled,
		acquireModel:    cfg.AcquireModel,
		acquireCapacity: cfg.AcquireCapacity,
		modelRAMBytes:   cfg.ModelRAMBytes,
		modelReady:      cfg.ModelReady,
		acquireModelUse: cfg.AcquireModelUse,
		modelsRoot:      cfg.ModelsRoot,
		selectModel:     cfg.SelectModel,
		pythonProgram:   strings.TrimSpace(cfg.PythonProgram),
		threshold:       thr,
		profile:         profile,
		lookPath:        cfg.LookPath,
		run:             cfg.Run,
		logger:          logger,
	}, nil
}

// Operations is the analysis catalog with each model-backed operation's default
// taken from the catalog's live selection (the model a run would use), not from
// the built-in table. An operation with no selectable model reports none.
func (s *Service) Operations(ctx context.Context) []OpInfo {
	ops := List()
	if s == nil || s.selectModel == nil {
		return ops
	}
	for i := range ops {
		if !ops[i].ModelBacked || (ops[i].Name != OpOCR && ops[i].Name != OpFaceDetection) {
			continue
		}
		model, err := s.selectModel(ctx, ops[i].Name)
		if err != nil {
			ops[i].DefaultModelID = ""
			continue
		}
		ops[i].DefaultModelID = model.ID
	}
	return ops
}

func (s *Service) resolveLookPath() lookPathFunc {
	if s.lookPath != nil {
		return s.lookPath
	}
	return exec.LookPath
}

func (s *Service) resolveRun() cmdOutput {
	if s.run != nil {
		return s.run
	}
	return func(ctx context.Context, name string, args []string) ([]byte, error) {
		cmd := exec.CommandContext(ctx, name, args...)
		threads := 1
		if admitted, _ := ctx.Value(admittedThreads{}).(int); admitted > 0 {
			threads = admitted
		}
		count := strconv.Itoa(threads)
		env := append(os.Environ(), "CUDA_VISIBLE_DEVICES=", "OMP_NUM_THREADS="+count, "MKL_NUM_THREADS="+count, "OPENBLAS_NUM_THREADS="+count, "IMAGE_TOOLS_CPU_THREADS="+count)
		if uuid, _ := ctx.Value(ocrGPUKey{}).(string); uuid != "" {
			env = append(env, "CUDA_VISIBLE_DEVICES="+uuid, "CUDA_DEVICE_ORDER=PCI_BUS_ID")
		}
		env = withRuntimeLibraries(env, name)
		cmd.Env = modelenv.Apply(env, modelenv.ModeInference)
		return cmd.Output()
	}
}

// withRuntimeLibraries puts the NVIDIA runtime libraries of the venv that owns
// python on LD_LIBRARY_PATH. CUDA-enabled wheels (onnxruntime-gpu) load them at
// import time even for a CPU run, and they are not on the service's ambient loader
// path; without them the sidecar exits 3 with "libcudart.so.13: cannot open shared
// object file". Every analysis process that starts a venv interpreter goes through
// this, so no launch path can forget it.
func withRuntimeLibraries(env []string, python string) []string {
	libraries := sidecar.RuntimeLibraries(python)
	if len(libraries) == 0 {
		return env
	}
	if current := strings.TrimSpace(os.Getenv("LD_LIBRARY_PATH")); current != "" {
		libraries = append(libraries, current)
	}
	return append(env, "LD_LIBRARY_PATH="+strings.Join(libraries, string(os.PathListSeparator)))
}

const maxCommandStderrBytes = 4096

var ErrNoPoseDetected = errors.New("analysis: no visible pose found in source image")

func commandError(prefix string, err error) error {
	var exitErr *exec.ExitError
	if errors.As(err, &exitErr) {
		stderr := strings.TrimSpace(string(exitErr.Stderr))
		if len(stderr) > maxCommandStderrBytes {
			stderr = stderr[:maxCommandStderrBytes] + "… [truncated]"
		}
		if stderr != "" {
			return fmt.Errorf("%s: %w; stderr: %s", prefix, err, stderr)
		}
	}
	return fmt.Errorf("%s: %w", prefix, err)
}

// PoseMap derives an OpenPose bone image from a source picture: a photograph, a
// line-art mannequin, or one cell of a pose chart. The caller holds the pose
// model's use lease and the job's admission, so reading the pose stays inside the
// same whole-job admission as generation.
func (s *Service) PoseMap(ctx context.Context, req posemap.Request) error {
	if strings.TrimSpace(s.pythonProgram) == "" {
		return fmt.Errorf("%w: isolated Python environment is not provisioned; install uv and restart image-tools", ErrBackendUnavailable)
	}
	python, err := s.resolveLookPath()(s.pythonProgram)
	if err != nil {
		return fmt.Errorf("%w: isolated Python interpreter is unavailable at %q", ErrBackendUnavailable, s.pythonProgram)
	}
	if !s.modelInstalled(posemap.ModelID) {
		return fmt.Errorf("%w: model %q not installed — run `image-tools models install %s`", ErrBackendUnavailable, posemap.ModelID, posemap.ModelID)
	}
	info, err := os.Stat(req.Source)
	if err != nil || !info.Mode().IsRegular() {
		return fmt.Errorf("%w: pose source image is unavailable at %q", ErrBackendUnavailable, req.Source)
	}
	options := map[string]any{}
	if req.Box != nil {
		options["box"] = req.Box
	}
	if req.Prepare != "" {
		options["prepare"] = req.Prepare
	}
	params, err := json.Marshal(options)
	if err != nil {
		return fmt.Errorf("analysis: pose options: %w", err)
	}
	docPath := req.Output + ".pose.json"
	defer func() { _ = corestorage.RemoveFile(docPath) }()
	args := []string{"-m", "image_tools_sidecar.pose_extract", "--model", s.modelDir(posemap.ModelID), "--image", req.Source, "--out", docPath, "--params", string(params)}
	if _, err := s.resolveRun()(ctx, python, args); err != nil {
		return commandError("analysis: pose estimation", err)
	}
	raw, err := os.ReadFile(docPath)
	if err != nil {
		return fmt.Errorf("analysis: read pose document: %w", err)
	}
	doc, err := posemap.Parse(raw)
	if err != nil {
		return err
	}
	person, err := doc.Primary()
	if err != nil {
		return fmt.Errorf("%w: %w", ErrNoPoseDetected, err)
	}
	view := doc.Whole()
	if req.Box != nil {
		view = posemap.View{X0: req.Box[0], Y0: req.Box[1], X1: req.Box[2], Y1: req.Box[3]}
	}
	if view, err = posemap.Fit([4]float64{view.X0, view.Y0, view.X1, view.Y1}, float64(req.Width)/float64(req.Height)); err != nil {
		return err
	}
	file, err := corestorage.OpenFile(req.Output, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("analysis: create pose map: %w", err)
	}
	encodeErr := posemap.Render(file, doc, person, req.Width, req.Height, view)
	return errors.Join(encodeErr, file.Close())
}

// modelDir is the absolute installed-weights directory for a model id.
func (s *Service) modelDir(modelID string) string {
	if s.modelsRoot == "" {
		return "models/" + modelID
	}
	return filepath.Join(s.modelsRoot, "models", modelID)
}

// withTempInput writes src to a temp file and invokes fn with its path.
func withTempInput(src []byte, fn func(path string) error) error {
	dir, err := corestorage.CreateTempDir("", "imgtools-analysis-*")
	if err != nil {
		return fmt.Errorf("analysis: temp dir: %w", err)
	}
	defer func() { _ = corestorage.RemoveTree(dir) }()
	path := filepath.Join(dir, "input-"+uuid.NewString())
	if err := corestorage.WriteFileAtomic(path, src, 0o600); err != nil {
		return fmt.Errorf("analysis: write temp input: %w", err)
	}
	return fn(path)
}

// OCR extracts text via tesseract. Refuses with ErrBackendUnavailable when the
// tesseract program is absent or the model is not installed.
func (s *Service) OCR(ctx context.Context, src []byte) (OCRResult, error) {
	results, err := s.runOCR(ctx, 0, func(recognize func([]string) error) error {
		return withTempInput(src, func(path string) error { return recognize([]string{path}) })
	})
	if err != nil {
		return OCRResult{}, err
	}
	return results[0], nil
}

// FaceDetection runs the local YuNet detector on an EXIF-oriented raster and
// returns normalized anonymous geometry only. It never computes an identity
// embedding or compares images.
func (s *Service) FaceDetection(ctx context.Context, src []byte) (result FaceDetectionResult, runErr error) {
	ctx, finish, err := s.execution(ctx, OpFaceDetection)
	if err != nil {
		return FaceDetectionResult{}, err
	}
	defer func() { runErr = errors.Join(runErr, finish()) }()
	if strings.TrimSpace(s.pythonProgram) == "" {
		return FaceDetectionResult{}, fmt.Errorf("%w: isolated Python environment is not provisioned; install uv and restart image-tools", ErrBackendUnavailable)
	}
	python, err := s.resolveLookPath()(s.pythonProgram)
	if err != nil {
		return FaceDetectionResult{}, fmt.Errorf("%w: isolated Python interpreter is unavailable at %q", ErrBackendUnavailable, s.pythonProgram)
	}
	model, err := s.selectOperationModel(ctx, OpFaceDetection)
	if err != nil {
		return FaceDetectionResult{}, err
	}
	if model.ID != "yunet" || model.Backend != "library-cgo" {
		return FaceDetectionResult{}, fmt.Errorf("%w: selected face detector %q (%s) has no analysis adapter", ErrBackendUnavailable, model.ID, model.Backend)
	}
	if !s.modelInstalled(model.ID) {
		return FaceDetectionResult{}, fmt.Errorf("%w: model %q not installed — run `image-tools models install %s`", ErrBackendUnavailable, model.ID, model.ID)
	}
	returnResult := FaceDetectionResult{}
	err = withTempInput(src, func(path string) error {
		outPath := path + ".faces.json"
		defer func() { _ = corestorage.RemoveFile(outPath) }()
		args := []string{"-m", "image_tools_sidecar.face_detection", "--model", filepath.Join(s.modelDir(model.ID), "face_detection_yunet_2023mar.onnx"), "--image", path, "--out", outPath}
		if _, err := s.resolveRun()(ctx, python, args); err != nil {
			return commandError("analysis: YuNet face detection", err)
		}
		raw, err := os.ReadFile(outPath)
		if err != nil {
			return fmt.Errorf("analysis: read face detection output: %w", err)
		}
		returnResult, err = parseFaceDetection(raw)
		return err
	})
	if err != nil {
		return FaceDetectionResult{}, err
	}
	return returnResult, nil
}

func parseFaceDetection(raw []byte) (FaceDetectionResult, error) {
	var payload struct {
		Image struct {
			Width  int `json:"width"`
			Height int `json:"height"`
		} `json:"image"`
		Faces []struct {
			Box       FloatBox `json:"bbox"`
			Score     float64  `json:"score"`
			Landmarks []Point  `json:"landmarks"`
		} `json:"faces"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return FaceDetectionResult{}, fmt.Errorf("analysis: parse face detection output: %w", err)
	}
	return FaceDetectionResult{ImageWidth: payload.Image.Width, ImageHeight: payload.Image.Height, Faces: func() []DetectedFace {
		faces := make([]DetectedFace, 0, len(payload.Faces))
		for _, face := range payload.Faces {
			faces = append(faces, DetectedFace{Box: face.Box, Score: face.Score, Landmarks: face.Landmarks})
		}
		return faces
	}()}, nil
}

type ocrGPUKey struct{}

// OCRFiles recognizes ordered rasters staged in the caller's private work
// directory. PaddleOCR loads its detector and recognizer once per batch.
// gpuUUID must come from a granted physical device lease. Empty selects CPU.
func (s *Service) OCRFiles(ctx context.Context, paths []string, maxDetectorSide int, gpuUUID string) ([]OCRResult, error) {
	if len(paths) < 1 || len(paths) > 12 {
		return nil, errors.New("OCR requires between one and twelve input files")
	}
	if gpuUUID != "" {
		ctx = context.WithValue(ctx, ocrGPUKey{}, gpuUUID)
	}
	return s.runOCR(ctx, maxDetectorSide, func(recognize func([]string) error) error {
		return recognize(paths)
	})
}

func (s *Service) runOCR(ctx context.Context, maxDetectorSide int, input func(func([]string) error) error) (results []OCRResult, runErr error) {
	ctx, finish, err := s.execution(ctx, OpOCR)
	if err != nil {
		return nil, err
	}
	defer func() { runErr = errors.Join(runErr, finish()) }()
	model, err := s.OCRModel(ctx)
	if err != nil {
		return nil, err
	}
	err = input(func(paths []string) error {
		if model.Backend != models.BackendTesseract {
			results, err = s.ocrONNX(ctx, model, paths, maxDetectorSide)
			return err
		}
		results = make([]OCRResult, 0, len(paths))
		for _, path := range paths {
			result, err := s.ocrTesseract(ctx, path)
			if err != nil {
				return err
			}
			results = append(results, result)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return results, nil
}

// OCRModel returns the model selected during admission. Direct callers can
// query the registry if they have no admitted model in context.
func (s *Service) OCRModel(ctx context.Context) (models.Model, error) {
	if admitted, ok := ctx.Value(admittedModel{}).(models.Model); ok {
		return admitted, nil
	}
	return s.selectOperationModel(ctx, OpOCR)
}

// selectOperationModel asks the catalog which model serves operation, falling back
// to the built-in OCR default when no selector is wired (tests, read-only wiring).
func (s *Service) selectOperationModel(ctx context.Context, operation string) (models.Model, error) {
	if admitted, ok := ctx.Value(admittedModel{}).(models.Model); ok {
		return admitted, nil
	}
	if s.selectModel != nil {
		model, err := s.selectModel(ctx, operation)
		if err != nil {
			return models.Model{}, fmt.Errorf("%w: select %s model: %v", ErrBackendUnavailable, operation, err)
		}
		return model, nil
	}
	if operation == OpOCR {
		return models.Model{ID: "tesseract", Backend: models.BackendTesseract}, nil
	}
	if operation == OpFaceDetection {
		return models.Model{ID: "yunet", Backend: "library-cgo"}, nil
	}
	return models.Model{}, fmt.Errorf("%w: no model selector for %s", ErrBackendUnavailable, operation)
}

func (s *Service) ocrTesseract(ctx context.Context, path string) (OCRResult, error) {
	if _, err := s.resolveLookPath()("tesseract"); err != nil {
		return OCRResult{}, fmt.Errorf("%w: install tesseract (the `ocr` backend of the selected model)", ErrBackendUnavailable)
	}
	args := ocrArgs(path)
	if s.modelsRoot != "" {
		args = append(args, "--tessdata-dir", s.modelDir("tesseract"))
	}
	out, err := s.resolveRun()(ctx, "tesseract", args)
	if err != nil {
		return OCRResult{}, fmt.Errorf("analysis: tesseract: %w", err)
	}
	return OCRResult{FullText: strings.TrimRight(string(out), "\n"), Language: "eng"}, nil
}

// ocrONNX runs a detector + recogniser model (PaddleOCR) through the sidecar's
// ocr module and decodes its structured result: text lines with confidence and
// pixel boxes in reading order.
func (s *Service) ocrONNX(ctx context.Context, model models.Model, paths []string, maxDetectorSide int) ([]OCRResult, error) {
	if s.pythonProgram == "" {
		return nil, fmt.Errorf("%w: isolated Python environment is not provisioned; install uv and restart image-tools", ErrBackendUnavailable)
	}
	python, err := s.resolveLookPath()(s.pythonProgram)
	if err != nil {
		return nil, fmt.Errorf("%w: isolated Python interpreter is unavailable at %q", ErrBackendUnavailable, s.pythonProgram)
	}
	if !s.modelInstalled(model.ID) {
		return nil, fmt.Errorf("%w: model %q not installed — run `image-tools models install %s`", ErrBackendUnavailable, model.ID, model.ID)
	}
	outPath := paths[0] + ".ocr.json"
	defer func() { _ = corestorage.RemoveFile(outPath) }()
	args := []string{"-m", "image_tools_sidecar.ocr", "--model", s.modelDir(model.ID), "--out", outPath}
	for _, path := range paths {
		args = append(args, "--image", path)
	}
	if maxDetectorSide != 0 {
		args = append(args, "--max-detector-side", strconv.Itoa(maxDetectorSide))
	}
	if uuid, _ := ctx.Value(ocrGPUKey{}).(string); uuid != "" {
		args = append(args, "--device", "cuda")
	}
	if _, err := s.resolveRun()(ctx, python, args); err != nil {
		return nil, commandError("analysis: onnx ocr", err)
	}
	raw, err := os.ReadFile(outPath)
	if err != nil {
		return nil, fmt.Errorf("analysis: read ocr output: %w", err)
	}
	frames := []json.RawMessage{raw}
	if len(paths) > 1 {
		if err := json.Unmarshal(raw, &frames); err != nil {
			return nil, fmt.Errorf("analysis: decode OCR batch: %w", err)
		}
	}
	if len(frames) != len(paths) {
		return nil, fmt.Errorf("analysis: OCR returned %d results for %d samples", len(frames), len(paths))
	}
	results := make([]OCRResult, len(frames))
	for i, frame := range frames {
		results[i], err = parseONNXOCR(frame)
		if err != nil {
			return nil, err
		}
	}
	return results, nil
}

func parseONNXOCR(raw []byte) (OCRResult, error) {
	var payload struct {
		FullText string `json:"full_text"`
		Language string `json:"language"`
		Blocks   []struct {
			Text       string  `json:"text"`
			Confidence float64 `json:"confidence"`
			Box        struct {
				X, Y, Width, Height int
			} `json:"box"`
		} `json:"blocks"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return OCRResult{}, fmt.Errorf("analysis: parse ocr output: %w", err)
	}
	res := OCRResult{FullText: payload.FullText, Language: payload.Language}
	for _, b := range payload.Blocks {
		res.Blocks = append(res.Blocks, OCRBlock{Text: b.Text, Confidence: b.Confidence, Box: Box{X: b.Box.X, Y: b.Box.Y, Width: b.Box.Width, Height: b.Box.Height}})
	}
	return res, nil
}

func ocrArgs(path string) []string {
	return []string{path, "stdout", "-l", "eng"}
}

// NSFW classifies src for unsafe content via the onnxruntime Python sidecar.
// It uses the isolated lock-pinned interpreter supplied by the app; a host
// Python fallback would bypass the runtime's dependency and provenance contract.
// The classifier ensemble and thresholds come from the resolved review profile,
// so this op and the generation reviewer answer the same question the same way.
func (s *Service) NSFW(ctx context.Context, src []byte) (result NSFWResult, runErr error) {
	ctx, finish, admissionErr := s.execution(ctx, OpNSFW)
	if admissionErr != nil {
		return result, admissionErr
	}
	defer func() { runErr = errors.Join(runErr, finish()) }()
	modelIDs := s.profile.ClassifierIDs()
	if len(modelIDs) == 0 {
		modelIDs = []string{"falconsai-nsfw"}
	}
	if s.pythonProgram == "" {
		return NSFWResult{}, fmt.Errorf("%w: isolated Python environment is not provisioned; install uv and restart image-tools", ErrBackendUnavailable)
	}
	python, err := s.resolveLookPath()(s.pythonProgram)
	if err != nil {
		return NSFWResult{}, fmt.Errorf("%w: isolated Python interpreter is unavailable at %q", ErrBackendUnavailable, s.pythonProgram)
	}
	for _, modelID := range modelIDs {
		if !s.modelInstalled(modelID) {
			return NSFWResult{}, fmt.Errorf("%w: model %q not installed — run `image-tools models install %s`", ErrBackendUnavailable, modelID, modelID)
		}
	}
	profileJSON, err := json.Marshal(s.profile)
	if err != nil {
		return NSFWResult{}, fmt.Errorf("analysis: encode review profile: %w", err)
	}
	var raw []byte
	err = withTempInput(src, func(path string) error {
		b, err := s.resolveRun()(ctx, python, nsfwArgs(s.modelsRoot, string(profileJSON), path))
		if err != nil {
			return commandError("analysis: nsfw classifier", err)
		}
		raw = b
		return nil
	})
	if err != nil {
		return NSFWResult{}, err
	}
	return s.parseNSFW(raw)
}

// nsfwArgs is the documented onnx sidecar invocation. Pure for unit-testing.
func nsfwArgs(modelsRoot, profileJSON, path string) []string {
	return []string{"-m", "image_tools_sidecar.nsfw", "--models-root", modelsRoot, "--profile", profileJSON, "--image", path}
}

// parseNSFW interprets the sidecar's JSON output:
// {"score":0.9,"recall_score":0.4,"sexual":true,"threshold":0.3,...}.
func (s *Service) parseNSFW(raw []byte) (NSFWResult, error) {
	var payload struct {
		Score       float64 `json:"score"`
		RecallScore float64 `json:"recall_score"`
		Sexual      *bool   `json:"sexual"`
		Threshold   float64 `json:"threshold"`
		ReasonCode  string  `json:"reason_code"`
		Categories  []struct {
			Label string  `json:"label"`
			Score float64 `json:"score"`
		} `json:"categories"`
	}
	if err := json.Unmarshal(raw, &payload); err != nil {
		return NSFWResult{}, fmt.Errorf("analysis: parse nsfw output: %w", err)
	}
	res := NSFWResult{
		Score:       payload.Score,
		RecallScore: payload.RecallScore,
		Threshold:   s.threshold,
		ReasonCode:  payload.ReasonCode,
		Label:       "sfw",
	}
	if payload.Threshold > 0 {
		res.Threshold = payload.Threshold
	}
	if payload.Sexual != nil {
		res.NSFW = *payload.Sexual
	} else {
		res.NSFW = payload.Score >= res.Threshold
	}
	if res.NSFW {
		res.Label = "nsfw"
	}
	for _, c := range payload.Categories {
		res.Categories = append(res.Categories, NSFWCategory{Label: c.Label, Score: c.Score})
	}
	return res, nil
}

// ScanNSFW is the advisory half of the generation auto-scan. The engine's
// hard-refusal review is separate and fails closed; this advisory hook degrades
// to "not flagged" with a logged note when the classifier is unavailable, so a
// local install without the model still generates.
func (s *Service) ScanNSFW(ctx context.Context, img []byte) (bool, float64, error) {
	res, err := s.NSFW(ctx, img)
	if err != nil {
		s.logger.Printf("analysis: auto-scan unavailable: %v", err)
		return false, 0, nil
	}
	return res.NSFW, res.Score, nil
}
