// home-devices says which devices at home Portal lets in now. It reads the
// person's choice the way Portal does, and works while Portal is stopped.
package main

import (
	"fmt"
	"os"

	"portal/internal/homedevices"
)

func main() {
	devices, err := homedevices.Chosen()
	if err != nil {
		fmt.Fprintf(os.Stderr, "Portal lets nobody in from the home network: %v\n", err)
		os.Exit(1)
	}
	for _, device := range devices {
		fmt.Printf("%s at %s may open Portal.\n", device.ID, device.Address)
	}
	if len(devices) == 0 {
		fmt.Println("No device in the home network may open Portal.")
	} else {
		fmt.Println("Every other device in the home network is refused.")
	}
	fmt.Println("This computer and the tunnel always get in.")
}
