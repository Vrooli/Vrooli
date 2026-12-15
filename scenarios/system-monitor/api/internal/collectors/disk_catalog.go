package collectors

// DiskSignal describes the meaning, unit, freshness, and native mechanism for
// disk capacity observations emitted by DiskCollector.
type DiskSignal struct {
	Key, Meaning, Kind, Unit, Freshness, Capability string
	Linux, Darwin, Windows, Unsupported             string
}

var diskSignalCatalog = []DiskSignal{
	{Key: "root_filesystem_capacity", Meaning: "Capacity of the filesystem containing the system root path, using bytes available to an unprivileged writer for utilization.", Kind: "gauge", Unit: "bytes and percent", Freshness: "current collection cycle; at most 2 disk collection intervals", Capability: "filesystem.capacity", Linux: "statfs(/)", Darwin: "statfs(/)", Windows: "GetDiskFreeSpaceExW(C:\\)", Unsupported: "no native statfs or volume-capacity backend"},
	{Key: "file_descriptors", Meaning: "Allocated system-wide file handles minus unused preallocated handles, divided by the system file-handle limit.", Kind: "gauge", Unit: "handles and percent", Freshness: "current collection cycle; at most 2 disk collection intervals", Capability: "linux.file_handle_capacity", Linux: "/proc/sys/fs/file-nr + /proc/sys/fs/file-max", Darwin: "unsupported: no system-wide kernel handle counter", Windows: "unsupported: no system-wide kernel handle counter", Unsupported: "unsupported: no native counter"},
	{Key: "inotify_watchers", Meaning: "Per-user inotify watch and instance utilization relative to kernel limits.", Kind: "gauge", Unit: "watches, instances, and percent", Freshness: "unavailable until unique kernel instances and owner UIDs can be identified", Capability: "linux.inotify_inventory", Linux: "unsupported: proc fdinfo cannot reliably attribute owner UID or deduplicate shared descriptors", Darwin: "unsupported: inotify is Linux-specific", Windows: "unsupported: inotify is Linux-specific", Unsupported: "unsupported: no inotify backend"},
}
