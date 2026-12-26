package substrate

import (
	"os"
	"os/exec"

	"golang.org/x/sys/unix"
)

func installed(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

func appendPlatform(observations []Observation) []Observation {
	info, err := os.Stat("/dev/kvm")
	kvm := err == nil && info.Mode()&os.ModeCharDevice != 0 && unix.Access("/dev/kvm", unix.R_OK|unix.W_OK) == nil
	return append(observations,
		Observation{string(LinuxKVM), "Linux KVM Android guest", kvm},
		Observation{string(AndroidContainer), "Linux-native Android container", installed("waydroid")},
		Observation{string(WindowsGuest), "Wine/Proton Windows runtime", installed("wine") || installed("wine64")},
	)
}
