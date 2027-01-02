package retention

import (
	"unsafe"

	"golang.org/x/sys/windows"
)

// Drive letters are insufficient: a directory under a drive can be another
// volume entirely. Resolve its actual mount point before quoting cluster cost.
func identifyVolume(dir string) (string, uint64, error) {
	path, err := windows.UTF16PtrFromString(dir)
	if err != nil {
		return "", 0, err
	}
	root := make([]uint16, 32768)
	if err := windows.GetVolumePathName(path, &root[0], uint32(len(root))); err != nil {
		return "", 0, err
	}
	var name [64]uint16
	if err := windows.GetVolumeNameForVolumeMountPoint(&root[0], &name[0], uint32(len(name))); err != nil {
		return "", 0, err
	}
	var sectors, bytes, unused, all uint32
	free := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetDiskFreeSpaceW")
	ok, _, callErr := free.Call(uintptr(unsafe.Pointer(&root[0])), uintptr(unsafe.Pointer(&sectors)), uintptr(unsafe.Pointer(&bytes)), uintptr(unsafe.Pointer(&unused)), uintptr(unsafe.Pointer(&all)))
	if ok == 0 {
		return "", 0, callErr
	}
	return windows.UTF16ToString(name[:]), uint64(sectors) * uint64(bytes), nil
}
