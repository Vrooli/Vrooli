package emergencywatchdog

import "os"

func currentExecutableInfo() (os.FileInfo, error) {
	return os.Stat("/proc/self/exe")
}
