package modelinventory

import (
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/vrooli/api-core/retention"
	"github.com/vrooli/api-core/storage"

	"storage-manager/internal/providers"
)

const (
	shareEnv      = "STORAGE_MANAGER_MODEL_SHARE_ROOTS"
	maxShareRoots = 32
)

type rootRequest struct {
	repoRoot string
	home     string
	cache    string
	getenv   func(string) string
}

func (q rootRequest) declaredRoots(inventory storage.OwnerInventory, report *Report, runtimePolicies map[string]rootPolicy) {
	for _, owner := range inventory.Owners {
		for _, entry := range owner.StorageEntries {
			if !modelEntry(owner, entry) || entry.Sensitive {
				continue
			}
			policy := declaredPolicy(owner, entry, runtimePolicies)
			id := string(owner.Kind) + "/" + owner.ID + "/" + entry.Name
			paths, err := storage.ResolveOwnerStorageLocations(q.repoRoot, owner, entry, storage.HostPlatform(), storage.PlatformSeams{})
			if err != nil {
				supported := storage.EffectivePlatforms(owner, entry)
				for _, platform := range supported {
					if platform == storage.HostPlatform() {
						report.Roots = append(report.Roots, Root{ID: id, Owner: owner.ID, Entry: entry.Name, Kind: "declared", Status: "unknown", Policy: policy.policy, PolicyReason: policy.reason, Evidence: err.Error()})
						break
					}
				}
				continue
			}
			for pos, path := range paths {
				rowID := id
				if pos > 0 {
					rowID += "/lifecycle"
				}
				root := Root{ID: rowID, Owner: owner.ID, Entry: entry.Name, Kind: "declared", Path: path, Policy: policy.policy, PolicyReason: policy.reason}
				if entry.Budget != nil {
					setRootBudget(report, &root, entry.Budget.MaxAge, entry.Budget.MaxBytes)
				}
				report.Roots = append(report.Roots, root)
			}
		}
	}
}

func (q rootRequest) appendGovernedModelRoots(report *Report) {
	specs, err := providers.LoadRootSpecs(q.repoRoot)
	if err != nil {
		report.Coverage.Evidence = append(report.Coverage.Evidence, "Governed model roots: "+err.Error())
		return
	}
	for _, spec := range specs {
		if (spec.LeaseCheck != "model_pin" && spec.ID != "huggingface-cache") || !spec.Applicable() {
			continue
		}
		row := Root{
			ID: "control-plane/roots/" + spec.ID, Owner: "control-plane", Entry: spec.ID, Kind: "declared",
			Policy: Unknown, PolicyReason: "No current model-specific reclaim policy was verified for this declaration.",
		}
		inputs, resolveErr := storage.HostGovernedRootInputs(q.repoRoot)
		if resolveErr == nil {
			row.Path, resolveErr = storage.ResolveGovernedRootStrict(spec.Root, inputs)
		}
		if resolveErr != nil {
			row.Status, row.Evidence = "unknown", resolveErr.Error()
		}
		if specErr := providers.ValidateRootSpec(spec); specErr != nil {
			report.Coverage.Evidence = append(report.Coverage.Evidence, specErr.Error())
		} else if spec.LeaseCheck == "model_pin" {
			row.Policy = Protected
			row.PolicyReason = "The declared model-pin guard protects this cache from generic cleanup."
		}
		setRootBudget(report, &row, spec.MaxAge, spec.MaxBytes)
		report.Roots = append(report.Roots, row)
	}
}

func setRootBudget(report *Report, root *Root, maxAge, maxBytes string) {
	root.BudgetMaxAge = maxAge
	if maxBytes == "" {
		return
	}
	bytes, err := retention.ParseBytes(maxBytes)
	if err != nil {
		report.Coverage.Evidence = append(report.Coverage.Evidence, fmt.Sprintf("%s budget: %v", root.ID, err))
		return
	}
	root.BudgetBytes = &bytes
}

// Use explicit model-entry names rather than treating arbitrary runtime, blob,
// and data directories as model storage.
func modelEntry(owner storage.OwnerManifest, entry storage.StorageEntry) bool {
	name := strings.ReplaceAll(entry.Name, "-", "_")
	switch name {
	case "model", "models", "weights", "model_weights", "model_cache", "model_hub_cache", "model_staging":
		return true
	case "adapters":
		return owner.ID == "image-tools" && owner.Kind == storage.OwnerScenario
	default:
		return strings.HasSuffix(name, "_model_cache")
	}
}

type rootPolicy struct {
	policy Policy
	reason string
}

func declaredPolicy(owner storage.OwnerManifest, entry storage.StorageEntry, runtimePolicies map[string]rootPolicy) rootPolicy {
	if owner.Kind == storage.OwnerResource && entry.Name == "models" {
		if policy, found := runtimePolicies[owner.ID]; found {
			return policy
		}
	}
	if owner.Kind == storage.OwnerScenario && owner.ID == "image-tools" {
		switch entry.Name {
		case "models", "model_staging":
			if policy, found := runtimePolicies["image-tools"]; found {
				return policy
			}
		case "adapters":
			return protectedAdapters()
		}
	}
	if entry.Budget != nil && (entry.Budget.MaxBytes != "" || entry.Budget.MaxAge != "") {
		return rootPolicy{AlarmOnly, "The storage declaration supplies a budget. This inventory has no observed per-model removal verdict for this root."}
	}
	if !entry.Regenerable {
		return rootPolicy{Protected, "The owner declares this model storage durable."}
	}
	return rootPolicy{Unknown, "This declaration supplies no observed per-model retention verdict."}
}

func (q rootRequest) appendKnownRoots(report *Report) {
	add := func(entry, path string) {
		if path == "" {
			return
		}
		row := Root{
			ID: "known/" + entry, Owner: "unassigned", Entry: entry, Kind: "known_path", Path: filepath.Clean(path),
			Policy: Uncovered, PolicyReason: "No supported owner retention policy was observed for this location.",
		}
		if row.Path == filepath.Clean(q.home) || row.Path == filepath.Clean(q.cache) || row.Path == filepath.Clean(q.repoRoot) {
			row.Status = "unknown"
			row.Evidence = "This path names a general home, cache, or repository rather than a model root."
		}
		report.Roots = append(report.Roots, row)
	}
	addHuggingFace := func(id, dataHome string) {
		if dataHome == "" {
			return
		}
		// The declared hub can be protected independently of the other cache
		// locations. Limit discovery to Hugging Face's known cache subtrees.
		for _, subdir := range []string{"hub", "assets", "datasets", "xet", "modules"} {
			add(id+"-"+subdir, filepath.Join(dataHome, subdir))
		}
	}
	if q.home != "" {
		add("ollama-user", filepath.Join(q.home, ".ollama", "models"))
		add("easyocr", filepath.Join(q.home, ".EasyOCR"))
		add("comfyui", filepath.Join(q.home, "ComfyUI", "models"))
	}
	if q.cache != "" {
		addHuggingFace("huggingface", filepath.Join(q.cache, "huggingface"))
		add("torch-hub", filepath.Join(q.cache, "torch", "hub"))
	}
	// Include both the defaults and explicit overrides. Redirecting a client
	// does not prove that its previous cache was emptied.
	addHuggingFace("hf_home", strings.TrimSpace(q.getenv("HF_HOME")))
	for _, key := range []string{
		"OLLAMA_MODELS", "OLLAYA_MODELS", "HF_HUB_CACHE", "HUGGINGFACE_HUB_CACHE", "HF_ASSETS_CACHE", "HF_DATASETS_CACHE",
		"HF_XET_CACHE", "HF_MODULES_CACHE", "TORCH_HOME", "EASYOCR_MODULE_PATH",
	} {
		add(strings.ToLower(key), strings.TrimSpace(q.getenv(key)))
	}
	shares := filepath.SplitList(q.getenv(shareEnv))
	if len(shares) > maxShareRoots {
		report.Coverage.Evidence = append(report.Coverage.Evidence, fmt.Sprintf("%s exceeds %d paths. Additional locations were omitted.", shareEnv, maxShareRoots))
		shares = shares[:maxShareRoots]
	}
	for i, path := range shares {
		add("model-share-"+strconv.Itoa(i+1), strings.TrimSpace(path))
	}
}

// A known path alias gets owner coverage only when its canonical path matches
// a declared/owner-attested location, never merely because it shares files.
func applyAliasPolicies(roots []Root) {
	policies := make(map[string]rootPolicy)
	for _, root := range roots {
		if root.Kind != "known_path" && root.CanonicalPath != "" && root.Policy != Uncovered {
			policies[root.CanonicalPath] = rootPolicy{root.Policy, root.PolicyReason}
		}
	}
	for i := range roots {
		root := &roots[i]
		if p, ok := policies[root.CanonicalPath]; root.Kind == "known_path" && ok {
			root.Policy, root.PolicyReason = p.policy, p.reason
		}
	}
}
