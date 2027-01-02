package collectors

// GPUSignal describes a GPU summary observation and its native source.
// Optional device fields inherit the source and observation time of the same
// inventory query; absent optional fields are unavailable, never measured zero.
type GPUSignal struct {
	Key, Meaning, Kind, Unit, Freshness, Capability string
	Linux, Darwin, Windows, Unsupported             string
}

var gpuSignalCatalog = []GPUSignal{
	{Key: "total_usage_percent", Meaning: "Arithmetic mean GPU utilization across telemetry-capable devices; it is not summed capacity or whole-machine utilization.", Kind: "gauge", Unit: "percent", Freshness: "nvidia-smi inventory observation time; API marks older than 2 configured GPU collection intervals (30 seconds by default) stale; inventory refresh failure marks stale immediately", Capability: "gpu.vendor_utilization", Linux: "nvidia-smi utilization.gpu", Darwin: "IOAccelerator PerformanceStatistics Device Utilization %", Windows: "nvidia-smi utilization.gpu", Unsupported: "no supported GPU telemetry backend or no telemetry-capable device"},
	{Key: "average_temperature_c", Meaning: "Arithmetic mean temperature across devices that report a GPU temperature; zero is a valid measured temperature.", Kind: "gauge", Unit: "celsius", Freshness: "same nvidia-smi inventory observation time as GPU utilization", Capability: "gpu.device_temperature", Linux: "nvidia-smi temperature.gpu", Darwin: "unsupported: IOAccelerator exposes no GPU temperature", Windows: "nvidia-smi temperature.gpu", Unsupported: "no device temperature field is exposed"},
	{Key: "total_memory_mb", Meaning: "Sum of dedicated VRAM capacity across enumerated telemetry devices; unavailable unless every device reports capacity.", Kind: "gauge", Unit: "megabytes", Freshness: "same nvidia-smi inventory observation time as GPU utilization", Capability: "gpu.dedicated_memory_capacity", Linux: "nvidia-smi memory.total", Darwin: "IOAccelerator VRAM,totalMB and in-use memory when exposed", Windows: "nvidia-smi memory.total", Unsupported: "a device lacks dedicated memory telemetry"},
	{Key: "used_memory_mb", Meaning: "Sum of dedicated VRAM in use across enumerated telemetry devices; unavailable unless every device reports usage.", Kind: "gauge", Unit: "megabytes", Freshness: "same nvidia-smi inventory observation time as GPU utilization", Capability: "gpu.dedicated_memory_usage", Linux: "nvidia-smi memory.used", Darwin: "IOAccelerator VRAM,totalMB and in-use memory when exposed", Windows: "nvidia-smi memory.used", Unsupported: "a device lacks dedicated memory telemetry"},
}
