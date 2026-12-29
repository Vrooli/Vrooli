package jobcase

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"

	"github.com/vrooli/api-core/windowsevidence"
)

const lifecycleBundleMemberBytes = 64 << 10

// DecodeLifecycleBundle validates the exact two-member lifecycle proof bundle
// with the same strict JSON, digest binding and passed-phase contract the
// controller enforces. It never trusts paths, capture fields or partial data.
func DecodeLifecycleBundle(raw []byte) (LifecycleResult, LifecycleMachineAssertion, error) {
	if len(raw) == 0 || len(raw) > MaxLifecycleBytes {
		return LifecycleResult{}, LifecycleMachineAssertion{}, fmt.Errorf("bundle is empty or too large")
	}
	gz, err := gzip.NewReader(bytes.NewReader(raw))
	if err != nil {
		return LifecycleResult{}, LifecycleMachineAssertion{}, err
	}
	defer gz.Close()
	expanded, err := io.ReadAll(io.LimitReader(gz, MaxLifecycleBytes+1))
	if err != nil {
		return LifecycleResult{}, LifecycleMachineAssertion{}, err
	}
	if len(expanded) == 0 || len(expanded) > MaxLifecycleBytes {
		return LifecycleResult{}, LifecycleMachineAssertion{}, fmt.Errorf("expanded bundle is empty or too large")
	}
	reader := tar.NewReader(bytes.NewReader(expanded))
	members := map[string][]byte{}
	for {
		header, err := reader.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return LifecycleResult{}, LifecycleMachineAssertion{}, err
		}
		if header.Typeflag != tar.TypeReg ||
			(header.Name != "lifecycle-qualification-result.json" && header.Name != "machine-assertion.json") ||
			header.Size <= 0 || header.Size > lifecycleBundleMemberBytes {
			return LifecycleResult{}, LifecycleMachineAssertion{}, fmt.Errorf("unexpected bundle member")
		}
		if _, exists := members[header.Name]; exists {
			return LifecycleResult{}, LifecycleMachineAssertion{}, fmt.Errorf("duplicate bundle member")
		}
		data, err := io.ReadAll(io.LimitReader(reader, lifecycleBundleMemberBytes+1))
		if err != nil || int64(len(data)) != header.Size {
			return LifecycleResult{}, LifecycleMachineAssertion{}, fmt.Errorf("invalid bundle member size")
		}
		members[header.Name] = data
	}
	if len(members) != 2 {
		return LifecycleResult{}, LifecycleMachineAssertion{}, fmt.Errorf("bundle must contain exactly two members")
	}
	rawResult, rawAssertion := members["lifecycle-qualification-result.json"], members["machine-assertion.json"]
	if rawResult == nil || rawAssertion == nil {
		return LifecycleResult{}, LifecycleMachineAssertion{}, fmt.Errorf("bundle is missing a required member")
	}
	var result LifecycleResult
	if err := windowsevidence.DecodeStrictJSONLimit(rawResult, lifecycleBundleMemberBytes, &result); err != nil {
		return LifecycleResult{}, LifecycleMachineAssertion{}, fmt.Errorf("decode lifecycle result: %w", err)
	}
	var assertion LifecycleMachineAssertion
	if err := windowsevidence.DecodeStrictJSONLimit(rawAssertion, lifecycleBundleMemberBytes, &assertion); err != nil {
		return LifecycleResult{}, LifecycleMachineAssertion{}, fmt.Errorf("decode machine assertion: %w", err)
	}
	sum := sha256.Sum256(rawResult)
	if !assertion.ValidFor("sha256:" + hex.EncodeToString(sum[:])) {
		return LifecycleResult{}, LifecycleMachineAssertion{}, fmt.Errorf("machine assertion does not bind the result")
	}
	if !result.Valid() {
		return LifecycleResult{}, LifecycleMachineAssertion{}, fmt.Errorf("lifecycle result is not a complete passed qualification")
	}
	return result, assertion, nil
}
