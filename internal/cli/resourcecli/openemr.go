package resourcecli

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/vrooli/vrooli/internal/cli/commandtree"
)

type OpenEMRCommandID string

const (
	OpenEMRInstall        OpenEMRCommandID = "install"
	OpenEMRAcquire        OpenEMRCommandID = "acquire"
	OpenEMRStart          OpenEMRCommandID = "start"
	OpenEMRStop           OpenEMRCommandID = "stop"
	OpenEMRStatus         OpenEMRCommandID = "status"
	OpenEMRHealth         OpenEMRCommandID = "health"
	OpenEMRLogs           OpenEMRCommandID = "logs"
	OpenEMRSnapshot       OpenEMRCommandID = "snapshot"
	OpenEMRRestore        OpenEMRCommandID = "restore"
	OpenEMRVerifySnapshot OpenEMRCommandID = "verify-snapshot"
	OpenEMRUpgrade        OpenEMRCommandID = "upgrade"
	OpenEMRExport         OpenEMRCommandID = "export"
	OpenEMRBackup         OpenEMRCommandID = "backup"
	OpenEMRRemove         OpenEMRCommandID = "remove"
	OpenEMRCredentials    OpenEMRCommandID = "credentials"
)

type OpenEMRRequest struct {
	InstanceID    string
	Version       string
	Snapshot      string
	Destination   string
	DestinationID string
	Kind          string
	Tail          int
	JSON          bool
}

func OpenEMRCommandSpecs() []commandtree.Spec[OpenEMRCommandID] {
	instance := commandtree.ArgSchema{Options: []commandtree.OptionArg{{Name: "--instance-id", ValueName: "slug", Description: "Isolated synthetic instance identifier"}, {Name: "--version", ValueName: "version", Description: "Pinned OpenEMR version for start (8.4.1 or 8.5.0)"}, commandtree.JSONOption()}}
	upgrade := commandtree.ArgSchema{Options: []commandtree.OptionArg{{Name: "--instance-id", ValueName: "slug", Description: "Isolated synthetic instance identifier"}, {Name: "--to", ValueName: "version", Description: "Pinned OpenEMR target version (8.5.0)"}, commandtree.JSONOption()}}
	restore := commandtree.ArgSchema{Options: []commandtree.OptionArg{{Name: "--instance-id", ValueName: "slug", Description: "Isolated synthetic instance identifier"}, {Name: "--snapshot", ValueName: "path", Description: "Exact verified snapshot directory"}, commandtree.JSONOption()}}
	export := commandtree.ArgSchema{Options: []commandtree.OptionArg{{Name: "--instance-id", ValueName: "slug", Description: "Isolated synthetic instance identifier"}, {Name: "--destination", ValueName: "path", Description: "Admitted export directory"}, commandtree.JSONOption()}}
	logs := commandtree.ArgSchema{Options: []commandtree.OptionArg{{Name: "--instance-id", ValueName: "slug", Description: "Isolated synthetic instance identifier"}, {Name: "--kind", ValueName: "application|database", Description: "Owned container log source"}, {Name: "--tail", ValueName: "count", Description: "Maximum recent log lines (1–500)"}, commandtree.JSONOption()}}
	backup := commandtree.ArgSchema{Options: []commandtree.OptionArg{{Name: "--instance-id", ValueName: "slug", Description: "Isolated synthetic instance identifier"}, {Name: "--destination-id", ValueName: "id", Description: "Existing DBM destination for a manual backup"}, {Name: "--snapshot", ValueName: "path", Description: "Existing hash-verified resource snapshot to protect with Kopia"}, {Name: "--destination", ValueName: "path", Description: "Dedicated filesystem directory for the encrypted Kopia repository"}, commandtree.JSONOption()}}
	return []commandtree.Spec[OpenEMRCommandID]{
		{Name: string(OpenEMRInstall), Summary: "Install the fixed digest-pinned OpenEMR and MariaDB images", Args: commandtree.ArgSchema{Options: []commandtree.OptionArg{commandtree.JSONOption()}}, Handler: OpenEMRInstall},
		{Name: string(OpenEMRAcquire), Summary: "Acquire the fixed digest-pinned OpenEMR and MariaDB images", Args: commandtree.ArgSchema{Options: []commandtree.OptionArg{commandtree.JSONOption()}}, Handler: OpenEMRAcquire},
		{Name: string(OpenEMRStart), Summary: "Start one isolated synthetic OpenEMR instance", Args: instance, Handler: OpenEMRStart},
		{Name: string(OpenEMRStop), Summary: "Stop only the verified containers for one instance", Args: instance, Handler: OpenEMRStop},
		{Name: string(OpenEMRStatus), Summary: "Show database and OpenEMR readiness without credentials", Args: instance, Handler: OpenEMRStatus},
		{Name: string(OpenEMRHealth), Summary: "Check database and OpenEMR health without credentials", Args: instance, Handler: OpenEMRHealth},
		{Name: string(OpenEMRLogs), Summary: "Read bounded owner-verified logs", Args: logs, Handler: OpenEMRLogs},
		{Name: string(OpenEMRSnapshot), Summary: "Quiesce and hash-bind an instance recovery snapshot", Args: instance, Handler: OpenEMRSnapshot},
		{Name: string(OpenEMRBackup), Summary: "Create a DBM backup or protect a verified snapshot with Kopia", Args: backup, Handler: OpenEMRBackup},
		{Name: string(OpenEMRRestore), Summary: "Verify and restore one snapshot belonging to this instance", Args: restore, Handler: OpenEMRRestore},
		{Name: string(OpenEMRVerifySnapshot), Summary: "Verify a snapshot offline without contacting the instance", Args: restore, Handler: OpenEMRVerifySnapshot},
		{Name: string(OpenEMRUpgrade), Summary: "Upgrade the owned 8.4.1 instance to the pinned 8.5.0 image", Args: upgrade, Handler: OpenEMRUpgrade},
		{Name: string(OpenEMRExport), Summary: "Export one verified snapshot to a local admitted destination", Args: export, Handler: OpenEMRExport},
		{Name: string(OpenEMRRemove), Summary: "Remove one owned instance while retaining Kopia recovery access", Args: instance, Handler: OpenEMRRemove},
		{Name: string(OpenEMRCredentials), Summary: "Explicitly read this synthetic instance's local login credentials", Args: instance, Handler: OpenEMRCredentials},
	}
}

func ParseOpenEMRRequest(action OpenEMRCommandID, args []string) (OpenEMRRequest, error) {
	var spec *commandtree.Spec[OpenEMRCommandID]
	for _, item := range OpenEMRCommandSpecs() {
		if item.Handler == action {
			x := item
			spec = &x
			break
		}
	}
	if spec == nil {
		return OpenEMRRequest{}, fmt.Errorf("unknown OpenEMR operation %q", action)
	}
	p, err := commandtree.ParseArgs("resource openemr "+string(action), "", spec.Args, args)
	if err != nil {
		return OpenEMRRequest{}, err
	}
	r := OpenEMRRequest{InstanceID: strings.TrimSpace(p.FlagValue("--instance-id")), Version: strings.TrimSpace(p.FlagValue("--to")), Snapshot: strings.TrimSpace(p.FlagValue("--snapshot")), Destination: strings.TrimSpace(p.FlagValue("--destination")), Kind: strings.TrimSpace(p.FlagValue("--kind")), JSON: p.HasFlag("--json")}
	r.DestinationID = strings.TrimSpace(p.FlagValue("--destination-id"))
	if action == OpenEMRBackup {
		if (r.DestinationID == "") == (r.Destination == "") {
			return OpenEMRRequest{}, fmt.Errorf("backup requires exactly one of --destination-id (DBM) or --destination (Kopia)")
		}
		if r.Destination != "" && r.Snapshot == "" {
			return OpenEMRRequest{}, fmt.Errorf("Kopia backup requires --snapshot")
		}
		if r.DestinationID != "" && (r.Destination != "" || r.Snapshot != "") {
			return OpenEMRRequest{}, fmt.Errorf("DBM backup accepts only --destination-id")
		}
	}
	if action == OpenEMRStart {
		r.Version = strings.TrimSpace(p.FlagValue("--version"))
		if r.Version == "" {
			r.Version = "8.5.0"
		}
		if r.Version != "8.4.1" && r.Version != "8.5.0" {
			return OpenEMRRequest{}, fmt.Errorf("--version must be 8.4.1 or 8.5.0")
		}
	}
	if action != OpenEMRInstall && action != OpenEMRAcquire && r.InstanceID == "" {
		return OpenEMRRequest{}, fmt.Errorf("--instance-id is required")
	}
	if action == OpenEMRUpgrade && r.Version != "8.5.0" {
		return OpenEMRRequest{}, fmt.Errorf("--to must be the pinned version 8.5.0")
	}
	if (action == OpenEMRRestore || action == OpenEMRVerifySnapshot) && r.Snapshot == "" {
		return OpenEMRRequest{}, fmt.Errorf("--snapshot is required")
	}
	if action == OpenEMRExport && r.Destination == "" {
		return OpenEMRRequest{}, fmt.Errorf("--destination is required")
	}
	if action == OpenEMRLogs {
		if r.Kind != "application" && r.Kind != "database" {
			return OpenEMRRequest{}, fmt.Errorf("--kind must be application or database")
		}
		n, e := strconv.Atoi(strings.TrimSpace(p.FlagValue("--tail")))
		if e != nil {
			n = 100
		}
		if n < 1 || n > 500 {
			return OpenEMRRequest{}, fmt.Errorf("--tail must be from 1 to 500")
		}
		r.Tail = n
	}
	return r, nil
}
