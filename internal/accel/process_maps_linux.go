package accel

import (
	"io"
	"os"
	"strconv"
)

func readProcessMaps(pid int) (string, error) {
	f, err := os.Open("/proc/" + strconv.Itoa(pid) + "/maps")
	if err != nil {
		return "", err
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 4<<20))
	return string(data), err
}
