package workspaces

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"connectrpc.com/connect"
	"github.com/vrooli/cli-core/cliapp"
	commonv1 "github.com/vrooli/vrooli/packages/proto/gen/go/common/v1"
	workspacev1 "github.com/vrooli/vrooli/packages/proto/gen/go/react-component-library/v1/workspace"
	"google.golang.org/protobuf/proto"
)

// lpbsProjection builds the bounded RCL projection used by interchange import.
func lpbsProjection(region *commonv1.DesignRegion) (map[string]any, error) {
	if region == nil || len(region.GetNodes()) == 0 {
		return nil, errors.New("LPBS region has no supported semantic nodes")
	}
	children := make([]any, 0, len(region.GetNodes()))
	for i, node := range region.GetNodes() {
		v, _ := lowerInterchangeNode(node, fmt.Sprintf("regions[%s].nodes[%d]", region.GetId(), i))
		children = append(children, v)
	}
	return map[string]any{"id": "page", "type": "page", "props": map[string]any{}, "children": children}, nil
}

func decodeSpec(raw string) (map[string]any, error) {
	var v map[string]any
	d := json.NewDecoder(strings.NewReader(raw))
	d.UseNumber()
	err := d.Decode(&v)
	return v, err
}

// mergeLPBSValue applies source changes where the receiver still equals base.
// It rejects every same-path divergence. Child collections merge by stable id.
func mergeLPBSValue(base, recv, proposed any, path string, conflicts *[]string) any {
	bm, bok := base.(map[string]any)
	rm, rok := recv.(map[string]any)
	pm, pok := proposed.(map[string]any)
	if bok && rok && pok {
		out := map[string]any{}
		keys := map[string]bool{}
		for k := range bm {
			keys[k] = true
		}
		for k := range rm {
			keys[k] = true
		}
		for k := range pm {
			keys[k] = true
		}
		for k := range keys {
			b, be := bm[k]
			r, re := rm[k]
			p, pe := pm[k]
			child := path + "/" + k
			if !be {
				if re {
					out[k] = r
				} else if pe {
					out[k] = p
				}
				continue
			}
			if !pe {
				if re && !jsonEqual(b, r) {
					*conflicts = append(*conflicts, child)
				}
				if re {
					out[k] = r
				}
				continue
			}
			if !re {
				if !jsonEqual(b, p) {
					*conflicts = append(*conflicts, child)
				}
				continue
			}
			out[k] = mergeLPBSValue(b, r, p, child, conflicts)
		}
		return out
	}
	ba, bok := base.([]any)
	ra, rok := recv.([]any)
	pa, pok := proposed.([]any)
	if bok && rok && pok && strings.HasSuffix(path, "/children") {
		return mergeLPBSChildren(ba, ra, pa, path, conflicts)
	}
	if jsonEqual(recv, base) {
		return proposed
	}
	if jsonEqual(proposed, base) || jsonEqual(recv, proposed) {
		return recv
	}
	*conflicts = append(*conflicts, path)
	return recv
}
func mergeLPBSChildren(base, recv, proposed []any, path string, conflicts *[]string) []any {
	by := func(xs []any) map[string]any {
		m := map[string]any{}
		for _, x := range xs {
			v, ok := x.(map[string]any)
			if ok {
				id, _ := v["id"].(string)
				if id != "" {
					m[id] = v
				}
			}
		}
		return m
	}
	b, r, p := by(base), by(recv), by(proposed)
	order := []string{}
	seen := map[string]bool{}
	for _, xs := range [][]any{base, recv, proposed} {
		local := map[string]string{}
		for _, x := range xs {
			v, _ := x.(map[string]any)
			id, _ := v["id"].(string)
			if id == "" {
				*conflicts = append(*conflicts, path+"/(missing-id)")
				continue
			}
			fingerprint, _ := json.Marshal(v)
			if _, exists := local[id]; exists {
				*conflicts = append(*conflicts, path+"/"+id+"(duplicate-id)")
			}
			local[id] = string(fingerprint)
			if id != "" && !seen[id] {
				order = append(order, id)
				seen[id] = true
			}
		}
	}
	out := []any{}
	for _, id := range order {
		bv, be := b[id]
		rv, re := r[id]
		pv, pe := p[id]
		switch {
		case !be:
			if pe && re && !jsonEqual(rv, pv) {
				*conflicts = append(*conflicts, path+"/"+id)
				out = append(out, rv)
			} else if pe {
				out = append(out, pv)
			} else if re {
				out = append(out, rv)
			}
		case !pe:
			if re && !jsonEqual(rv, bv) {
				*conflicts = append(*conflicts, path+"/"+id)
			}
		case !re:
			if !jsonEqual(pv, bv) {
				*conflicts = append(*conflicts, path+"/"+id)
			}
		case true:
			out = append(out, mergeLPBSValue(bv, rv, pv, path+"/"+id, conflicts))
		}
	}
	return out
}
func jsonEqual(a, b any) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

func (h *handlers) updateLPBSSourceCall(ctx cliapp.RunContext) error {
	id := strings.TrimSpace(ctx.Positional("id"))
	path := strings.TrimSpace(ctx.Positional("path"))
	actor := strings.TrimSpace(ctx.Flag("actor"))
	apply := ctx.Flag("apply") == "true"
	if id == "" || path == "" {
		return errors.New("workspace id and LPBS package directory are required")
	}
	if actor == "" && apply {
		return errors.New("--actor is required to save the updated workspace")
	}
	pkg, err := readInterchangePackageDirectory(path)
	if err != nil {
		return err
	}
	if pkg.device != nil || pkg.packet.GetSource().GetOwner() != "landing-page-business-suite" {
		return errors.New("a verified LPBS package is required")
	}
	resp, err := h.client.GetWorkspace(context.Background(), connect.NewRequest(&workspacev1.GetWorkspaceRequest{Id: id}))
	if err != nil {
		return cliapp.WrapAPIError("read LPBS-imported workspace", err, nil)
	}
	if resp == nil || resp.Msg == nil || resp.Msg.GetWorkspace() == nil {
		return errors.New("server returned no workspace")
	}
	ws := resp.Msg.GetWorkspace()
	var options map[string]json.RawMessage
	if err = json.Unmarshal([]byte(ws.GetOptionsJson()), &options); err != nil {
		return err
	}
	var meta interchangeImportMetadata
	if err = json.Unmarshal(options["rclInterchange"], &meta); err != nil {
		return err
	}
	if meta.Region == nil || meta.Packet == nil || meta.Source == nil || meta.NativePayload == nil || meta.PacketID == "" || meta.PacketSHA256 == "" {
		return errors.New("workspace has incomplete LPBS update baseline")
	}
	retainedPacketHash, err := canonicalInterchangePacketSHA256(meta.Packet)
	if err != nil {
		return fmt.Errorf("encode retained LPBS packet: %w", err)
	}
	packetDigestMatches := meta.PacketCanonicalSHA256 != "" && isSHA256(meta.PacketCanonicalSHA256) && retainedPacketHash == meta.PacketCanonicalSHA256
	if meta.PacketCanonicalSHA256 == "" {
		packetDigestMatches = retainedPacketHash == meta.PacketSHA256
	}
	if !packetDigestMatches || meta.Packet.GetPacketId() != meta.PacketID || !proto.Equal(meta.Packet.GetSource(), meta.Source) || !proto.Equal(meta.Packet.GetNativePayload(), meta.NativePayload) || meta.Source.GetOwner() != "landing-page-business-suite" || meta.Source.GetContentSha256() == "" || meta.Source.GetContentSha256() != meta.NativePayload.GetContentSha256() {
		return errors.New("retained LPBS packet/hash/native-payload identity is invalid")
	}
	retainedRegionMatches := false
	for _, retainedRegion := range meta.Packet.GetRegions() {
		if retainedRegion.GetId() == meta.Region.GetId() && proto.Equal(retainedRegion, meta.Region) {
			retainedRegionMatches = true
			break
		}
	}
	if !retainedRegionMatches {
		return errors.New("retained LPBS region does not match its hashed source packet")
	}
	if meta.Source == nil || meta.Source.GetOwner() != "landing-page-business-suite" || meta.Source.GetOwner() != pkg.packet.GetSource().GetOwner() || meta.Source.GetDocumentId() != pkg.packet.GetSource().GetDocumentId() {
		return errors.New("LPBS source owner/document identity does not match the imported workspace")
	}
	var selected *commonv1.DesignRegion
	for _, r := range pkg.packet.GetRegions() {
		if r.GetId() == meta.Region.GetId() {
			selected = r
			break
		}
	}
	if selected == nil {
		return errors.New("new LPBS package does not contain the exact imported stable region")
	}
	if selected.GetSelectorFormat() != meta.Region.GetSelectorFormat() || selected.GetSelector() != meta.Region.GetSelector() {
		return errors.New("LPBS stable region selector identity changed; refusing update")
	}
	if pkg.packet.GetSource().GetContentSha256() != pkg.packet.GetNativePayload().GetContentSha256() || pkg.packet.GetNativePayload().GetContentSha256() == "" || pkg.packet.GetNativePayload().GetPath() == "" {
		return errors.New("new LPBS packet/native-payload identity is incomplete or inconsistent")
	}
	if pkg.packet.GetPacketId() == meta.PacketID {
		if pkg.packetHash == meta.PacketSHA256 {
			return ctx.RenderMutation(cliapp.MutationReport{Result: []string{fmt.Sprintf("LPBS packet is already applied to workspace %s at revision %d.", id, ws.GetRevision())}})
		}
		return errors.New("same LPBS packet identity has different content; refusing replay")
	}
	if pkg.manifest.SourceGeneration > 0 && meta.SourceGeneration > 0 && pkg.manifest.SourceGeneration <= meta.SourceGeneration {
		return fmt.Errorf("stale LPBS source generation %d; workspace baseline is %d", pkg.manifest.SourceGeneration, meta.SourceGeneration)
	}
	if meta.Packet.GetSource().GetOwner() != meta.Source.GetOwner() || meta.Packet.GetSource().GetDocumentId() != meta.Source.GetDocumentId() {
		return errors.New("workspace has mismatched LPBS update baseline")
	}
	if len(ws.GetPages()) != 1 {
		return errors.New("LPBS source update supports exactly one imported page")
	}
	page := ws.Pages[0]
	var state *workspacev1.WorkspaceState
	for _, d := range page.GetDisplays() {
		for _, s := range d.GetStates() {
			if state != nil {
				return errors.New("LPBS imported workspace has ambiguous receiver state")
			}
			state = s
		}
	}
	if state == nil {
		return errors.New("LPBS imported workspace has no receiver state")
	}
	var args map[string]json.RawMessage
	if err = json.Unmarshal([]byte(state.GetArgsJson()), &args); err != nil {
		return err
	}
	raw, ok := args["spec"]
	if !ok {
		return errors.New("LPBS receiver state has no spec")
	}
	baseSpec, e := lpbsProjection(meta.Region)
	if e != nil {
		return e
	}
	newSpec, e := lpbsProjection(selected)
	if e != nil {
		return e
	}
	receiver, e := decodeSpec(string(raw))
	if e != nil {
		return e
	}
	var conflicts []string
	merged := mergeLPBSValue(baseSpec, receiver, newSpec, "", &conflicts)
	if !apply {
		status := "clean"
		if len(conflicts) > 0 {
			status = "conflict"
		}
		verb := "preview only; pass --apply to save"
		return ctx.RenderMutation(cliapp.MutationReport{Result: []string{fmt.Sprintf("LPBS source update %s for workspace %s: %s.", verb, id, status)}, Changes: append([]string{"no workspace changes were saved", fmt.Sprintf("proposed packet %s region %s", pkg.packet.GetPacketId(), selected.GetId())}, conflicts...)})
	}
	if len(conflicts) > 0 {
		return fmt.Errorf("LPBS source update conflicts at %s; workspace unchanged", strings.Join(conflicts, ", "))
	}
	encoded, e := json.Marshal(merged)
	if e != nil {
		return e
	}
	page.SpecJson = string(encoded)
	args["spec"] = encoded
	state.ArgsJson, e = jsonString(args)
	if e != nil {
		return e
	}
	meta.PacketID = pkg.packet.GetPacketId()
	meta.PacketSHA256 = pkg.packetHash
	meta.PacketCanonicalSHA256, e = canonicalInterchangePacketSHA256(pkg.packet)
	if e != nil {
		return fmt.Errorf("hash updated LPBS packet: %w", e)
	}
	meta.Source = pkg.packet.GetSource()
	meta.Packet = pkg.packet
	meta.Region = selected
	meta.NativePayload = pkg.packet.GetNativePayload()
	meta.Materials = pkg.packet.GetMaterials()
	meta.Variants = pkg.packet.GetVariants()
	meta.TokenSet = pkg.packet.GetTokenSet()
	meta.Observation = pkg.packet.GetObservation()
	meta.Artifacts = pkg.packet.GetArtifacts()
	meta.Lineage = pkg.packet.GetLineage()
	meta.SourceReceipt = pkg.packet.GetReceipt()
	meta.SourceManifestSHA256 = pkg.manifest.PackageSHA256
	meta.SourceGeneration = pkg.manifest.SourceGeneration
	meta.SourceVariant = pkg.manifest.SourceVariant
	options["rclInterchange"], e = json.Marshal(meta)
	if e != nil {
		return e
	}
	optionsBytes, e := json.Marshal(options)
	if e != nil {
		return e
	}
	ws.OptionsJson = string(optionsBytes)
	saved, e := h.client.SaveWorkspace(context.Background(), connect.NewRequest(&workspacev1.SaveWorkspaceRequest{Workspace: ws, BaseRevision: ws.GetRevision(), Actor: actor}))
	if e != nil {
		return cliapp.WrapAPIError("save LPBS source update", e, nil)
	}
	if saved == nil || saved.Msg == nil || saved.Msg.GetWorkspace() == nil {
		return errors.New("server returned no saved workspace")
	}
	return ctx.RenderMutation(cliapp.MutationReport{Result: []string{fmt.Sprintf("Applied LPBS packet %s to workspace %s at revision %d.", meta.PacketID, id, saved.Msg.GetWorkspace().GetRevision())}, Changes: []string{"merged nonconflicting mapped semantic fields and retained source packet/region lineage"}})
}
func jsonString(v any) (string, error) { b, e := json.Marshal(v); return string(b), e }
