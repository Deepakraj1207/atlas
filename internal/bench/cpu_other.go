//go:build !windows && !linux

package bench

const directFlag = 0

func fullSpeed()                {}
func pin(int)                   {}
func topology() []cpuCore       { return flatTopology() }
func memAvailable() (int, bool) { return 0, false }
