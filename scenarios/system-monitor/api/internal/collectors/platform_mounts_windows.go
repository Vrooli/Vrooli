//go:build windows

package collectors

import (
	"fmt"

	"golang.org/x/sys/windows"
)

func readPlatformMounts() ([]procMount, error) {
	buffer := make([]uint16, 260)
	handle, err := windows.FindFirstVolume(&buffer[0], uint32(len(buffer)))
	if err != nil {
		return nil, fmt.Errorf("enumerate Windows volumes: %w", err)
	}
	defer windows.FindVolumeClose(handle)
	mounts := make([]procMount, 0, 8)
	for {
		volume := windows.UTF16ToString(buffer)
		filesystemType := windowsVolumeFilesystemType(volume)
		paths, err := windowsVolumeMountPaths(volume)
		if err != nil {
			mounts = append(mounts, procMount{
				device: volume, mountPoint: volume, filesystemType: filesystemType, status: "failed",
				reason: err.Error(), provenance: "Windows GetVolumePathNamesForVolumeNameW",
			})
		} else {
			if len(paths) == 0 {
				paths = []string{volume}
			}
			for _, mountPoint := range paths {
				mounts = append(mounts, procMount{device: volume, deviceID: volume, mountPoint: mountPoint, filesystemType: filesystemType})
			}
		}
		for i := range buffer {
			buffer[i] = 0
		}
		err = windows.FindNextVolume(handle, &buffer[0], uint32(len(buffer)))
		if err == windows.ERROR_NO_MORE_FILES {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("continue Windows volume enumeration: %w", err)
		}
	}
	return mounts, nil
}

func windowsVolumeFilesystemType(volume string) string {
	volumePtr, err := windows.UTF16PtrFromString(volume)
	if err != nil {
		return ""
	}
	filesystemName := make([]uint16, 64)
	err = windows.GetVolumeInformation(volumePtr, nil, 0, nil, nil, nil, &filesystemName[0], uint32(len(filesystemName)))
	if err != nil {
		return ""
	}
	return windows.UTF16ToString(filesystemName)
}

func windowsVolumeMountPaths(volume string) ([]string, error) {
	volumePtr, err := windows.UTF16PtrFromString(volume)
	if err != nil {
		return nil, err
	}
	buffer := make([]uint16, 256)
	var required uint32
	err = windows.GetVolumePathNamesForVolumeName(volumePtr, &buffer[0], uint32(len(buffer)), &required)
	if err == windows.ERROR_MORE_DATA {
		if required == 0 {
			return nil, fmt.Errorf("Windows returned an empty required path buffer")
		}
		buffer = make([]uint16, required)
		err = windows.GetVolumePathNamesForVolumeName(volumePtr, &buffer[0], uint32(len(buffer)), &required)
	}
	if err != nil {
		return nil, err
	}
	var paths []string
	start := 0
	for index, value := range buffer {
		if value != 0 {
			continue
		}
		if index > start {
			paths = append(paths, windows.UTF16ToString(buffer[start:index]))
		}
		start = index + 1
	}
	return paths, nil
}
