package sources

// NewProductionRegistry wires all capturers into a Registry using the
// real resource CLIs. The filesystem and sqlite capturers perform pure file
// I/O and ignore runner; the others shell out through runner.
//
// Call this once at process start and share the resulting *Registry.
func NewProductionRegistry(runner CommandRunner) *Registry {
	return NewRegistry(
		&checkpointCapturer{},
		newFilesystemCapturer(),
		newSQLiteCapturer(),
		newPostgresCapturer(runner),
		&postgresUsersCapturer{runner: runner},
		newRedisCapturer(runner),
		newQdrantCapturer(runner),
		newObjectStorageCapturer(runner),
	)
}
