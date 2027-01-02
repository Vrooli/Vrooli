package validation

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"

	"connectrpc.com/connect"
	experimentv1 "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/experiment"
	experimentconnect "github.com/vrooli/vrooli/packages/proto/gen/go/audio-tools/v1/experiment/experiment_v1connect"
	"google.golang.org/protobuf/encoding/protojson"
)

// Archives use the same protobuf as the list RPC. They can exercise the
// evaluator without granting the file any authority to publish a result.
func readReceiptArchive(path string) (*experimentv1.ListQualificationEvidenceResponse, error) {
	const maxBytes = 8 << 20
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	payload, err := io.ReadAll(io.LimitReader(f, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if len(payload) > maxBytes {
		return nil, errors.New("receipt archive exceeds 8 MiB")
	}
	var data experimentv1.ListQualificationEvidenceResponse
	if protojson.Unmarshal(payload, &data) != nil || len(data.Evidence) == 0 {
		return nil, errors.New("expected a nonempty qualification evidence list")
	}
	return &data, nil
}

func writeReceiptArchive(path string, items ...*experimentv1.QualificationEvidence) error {
	payload, err := protojson.Marshal(&experimentv1.ListQualificationEvidenceResponse{Evidence: items})
	if err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0600)
	if err != nil {
		return fmt.Errorf("create new evidence archive: %w", err)
	}
	_, err = f.Write(append(payload, '\n'))
	return errors.Join(err, f.Close())
}

// Local runs buffer their related observations until the primary receipt is
// available. A run has exactly one destination and never falls back to the lab.
type qualificationOutput struct {
	path  string
	lab   experimentconnect.ExperimentServiceClient
	items []*experimentv1.QualificationEvidence
}

func prepareQualificationOutput(path, command string, lab experimentconnect.ExperimentServiceClient) (*qualificationOutput, error) {
	if path != "" {
		if _, err := os.Lstat(path); err == nil {
			return nil, fmt.Errorf("new evidence archive required: %w", os.ErrExist)
		} else if !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
		return &qualificationOutput{path: path}, nil
	}
	if err := requireLabQualificationEvidenceAPI(context.Background(), lab, command); err != nil {
		return nil, fmt.Errorf("%w (use --evidence-path with a new file for a local diagnostic)", err)
	}
	return &qualificationOutput{lab: lab}, nil
}

func (out *qualificationOutput) record(item *experimentv1.QualificationEvidence) (*experimentv1.QualificationEvidence, error) {
	if out.path != "" {
		out.items = append(out.items, item)
		return item, nil
	}
	resp, err := out.lab.RecordQualificationEvidence(context.Background(), connect.NewRequest(&experimentv1.RecordQualificationEvidenceRequest{Evidence: item}))
	if err != nil {
		return nil, err
	}
	if resp == nil || resp.Msg == nil || resp.Msg.GetEvidence() == nil {
		return nil, errors.New("lab returned no stored evidence")
	}
	return resp.Msg.GetEvidence(), nil
}

func (out *qualificationOutput) finish(item *experimentv1.QualificationEvidence) error {
	if _, err := out.record(item); err != nil {
		return fmt.Errorf("record qualification evidence: %w", err)
	}
	if out.path != "" {
		return writeReceiptArchive(out.path, out.items...)
	}
	return nil
}
