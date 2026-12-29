package sourcecontract

// This file is the single inventory of owners whose stored contract is source
// code rather than compiled records. Keeping the pattern list next to the frozen
// digest, in one place, is deliberate: a digest is only meaningful beside the
// exact source it covers, and two copies of a pattern list drift.
//
// Re-pinning after a reviewed change:
//
//	go test ./internal/sourcecontract -run TestFrozenContractsMatchSource
//
// fails and prints the current digest. Copy it into the contract, then decide
// whether the store's write version also has to move.

var frozen = []Contract{
	{
		// Where every resource keeps config, data, cache, logs and state, and
		// the native publication and sealed roots derived from it. A changed
		// layout sends a restored prior image to different paths under the same
		// names.
		Owner: "resource-storage",
		Patterns: []string{
			"internal/resources/runtime/storage",
			// Who is refused these places, not where they are.
			"!internal/resources/runtime/storage/persons_storage.go",
			"internal/resources/storage_paths.go*",
			"internal/resources/openrgb_native_storage*",
			"internal/resources/openrgb_native_sealed_root*",
			"internal/resources/openrgb_native_ipc_root.go*",
		},
		Digest: "ce5b101f8f7402d99fcaccbc649eb47da39b994b808900d1d947ed7ee5782182",
	},
	{
		// The acquisition vocabulary and the artifact identity digests the prior
		// image recomputes to verify what it launches. binaryfetch validates
		// manifest values with inline literals.
		Owner:    "acquisition",
		Patterns: []string{"packages/binaryfetch"},
		Digest:   "96abd2e5cea8e8ca8b0c83f919b14dd337ebeaa24c4938ab2db8b1082d20ccae",
	},
	{
		// Native operation and owned-service identities. The stored shapes are
		// compiled types, but an older image recomputes them rather than merely
		// decoding them, so the recomputation participates too.
		Owner: "native-operation-identities",
		Patterns: []string{
			"packages/platform-go/operation*", "packages/platform-go/owned_service*", "packages/platform-go/containment*",
			"packages/platform-go/darwin_owned*", "packages/platform-go/windows_owned*", "packages/platform-go/native_owned*",
			"packages/platform-go/native_system_broker*", "packages/platform-go/native_system_supervisor*", "packages/platform-go/service_system_broker*", "packages/platform-go/native_resource_storage*",
			"packages/platform-go/darwin_image_exec*", "packages/platform-go/darwin_nochildren*", "packages/platform-go/process_image*", "packages/platform-go/process_facts_darwin*", "packages/platform-go/process_security_darwin*", "packages/platform-go/native_process_security_proof*", "packages/platform-go/service_manager_query_darwin*",
			"packages/platform-go/owned_image_child*", "packages/platform-go/owned_launcher_image*", "packages/platform-go/native_image_handoff*", "packages/platform-go/native_immutable_publish*", "packages/platform-go/native_serving_image*", "packages/platform-go/process_alive_observed*",
			"packages/platform-go/task_scheduler_windows.go*", "packages/platform-go/windows_task_contract*", "packages/platform-go/task_boot_*", "packages/platform-go/render_windowstask.go*",
			"internal/resources/openrgb_native_capsule*",
			"internal/runtimesupervisor/service_install*", "internal/app/runtime/runtime_native*", "internal/app/runtime/lighting_native*", "internal/app/runtime/lighting_commands.go*",
			"cmd/vrooli/native_system_broker*", "cmd/vrooli/openrgb_native_capsule.go*",
		},
		Digest: "9dc442405897cc289d81e9a42756d5dca706c8b84fe113cdfc8a6a85371e35ca",
	},
	{
		// Wireless codecs recompute content-addressed publication and recovery
		// identity, and the native journal interprets retained bytes and owns
		// rollback after interruption. Read-only preflight, reporting, CLI
		// output, host discovery and the unsigned build implementation are
		// deliberately outside the inventory.
		Owner: "host-wireless",
		Patterns: []string{
			"internal/hostwireless/activation.g*",
			"internal/hostwireless/artifact*",
			"internal/hostwireless/asus_bluetooth_artifact*",
			"internal/hostwireless/signed_bundle*",
			"internal/hostwireless/signed_copy*",
			"internal/hostwireless/recovery_proof*",
			"internal/hostwireless/durable_wireless*",
			"internal/hostwireless/live_root*",
			"internal/hostwireless/radio_transaction*",
			"internal/hostwireless/radio_observe*",
			"internal/hostwireless/operations_linux*",
			"internal/hostwireless/journal_operations*",
			"internal/tools/mt7927-source",
		},
		Digest: "7b05c2617e5952bd5511e1d0bf4ad186fc6d158ef6331c379e8b566cc98afad0",
	},
}

// Frozen returns the reviewed source contract for an owner.
func Frozen(owner string) (Contract, bool) {
	for _, contract := range frozen {
		if contract.Owner == owner {
			return contract, true
		}
	}
	return Contract{}, false
}

// FrozenContracts returns every reviewed contract. It is a copy: an owner may
// hold one, never edit the shared inventory.
func FrozenContracts() []Contract {
	return append([]Contract(nil), frozen...)
}
