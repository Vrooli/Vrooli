package infrastructure

// StorageIOSignal describes the operator meaning and native collection
// boundary for the physical-device I/O observations exposed by the monitor.
type StorageIOSignal struct {
	Key, Meaning, Kind, Unit, Freshness, Capability string
	Linux, Darwin, Windows, Unsupported             string
}

var storageIOSignalCatalog = []StorageIOSignal{
	{Key: "disk_read_rate", Meaning: "Aggregate bytes read from enumerated physical devices over the measured counter interval; it is not mount or process attribution.", Kind: "rate", Unit: "MB/s (decimal)", Freshness: "requires two valid /proc/diskstats samples at least 1 second apart; reset or inventory change returns not_yet_sampled; consumers mark older than 2 collection intervals stale", Capability: "linux.physical_disk_io_counters", Linux: "/sys/block inventory + /proc/diskstats 512-byte sectors", Darwin: "IOKit IOBlockStorageDriver byte counters for physical media", Windows: "unsupported: no physical disk counter backend", Unsupported: "no supported physical disk counter backend"},
	{Key: "disk_write_rate", Meaning: "Aggregate bytes written to enumerated physical devices over the measured counter interval; it is not mount or process attribution.", Kind: "rate", Unit: "MB/s (decimal)", Freshness: "requires two valid /proc/diskstats samples at least 1 second apart; reset or inventory change returns not_yet_sampled; consumers mark older than 2 collection intervals stale", Capability: "linux.physical_disk_io_counters", Linux: "/sys/block inventory + /proc/diskstats 512-byte sectors", Darwin: "IOKit IOBlockStorageDriver byte counters for physical media", Windows: "unsupported: no physical disk counter backend", Unsupported: "no supported physical disk counter backend"},
	{Key: "disk_queue_depth", Meaning: "Current in-flight requests across enumerated physical devices; it is not a per-mount queue.", Kind: "gauge", Unit: "requests", Freshness: "source observation time; consumers mark older than 2 collection intervals stale", Capability: "linux.physical_disk_io_counters", Linux: "/sys/block inventory + /proc/diskstats in-flight requests", Darwin: "unsupported: no physical disk counter backend", Windows: "unsupported: no physical disk counter backend", Unsupported: "no supported physical disk counter backend"},
}

// StorageIOSignals returns the stable, ordered storage-I/O signal contract.
func StorageIOSignals() []StorageIOSignal {
	return append([]StorageIOSignal(nil), storageIOSignalCatalog...)
}
