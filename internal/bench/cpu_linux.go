package bench

import (
	"bufio"
	"os"
	"sort"
	"strconv"
	"strings"

	"golang.org/x/sys/unix"
)

const directFlag = unix.O_DIRECT

func fullSpeed() {}

// pin keeps the calling thread on one logical processor.
func pin(lp int) {
	if lp < 0 {
		return
	}
	var set unix.CPUSet
	set.Set(lp)
	unix.SchedSetaffinity(0, &set)
}

// topology reads the physical cores from sysfs. On hybrid Intel processors
// the performance cores get the higher efficiency class.
func topology() []cpuCore {
	var set unix.CPUSet
	if unix.SchedGetaffinity(0, &set) != nil {
		return flatTopology()
	}
	big := cpuList("/sys/devices/cpu_core/cpus")
	byKey := map[string]*cpuCore{}
	var keys []string
	for lp := range 1024 {
		if !set.IsSet(lp) {
			continue
		}
		b, err := os.ReadFile("/sys/devices/system/cpu/cpu" + strconv.Itoa(lp) + "/topology/core_cpus_list")
		if err != nil {
			b, err = os.ReadFile("/sys/devices/system/cpu/cpu" + strconv.Itoa(lp) + "/topology/thread_siblings_list")
		}
		key := strings.TrimSpace(string(b))
		if err != nil || key == "" {
			key = "lp" + strconv.Itoa(lp)
		}
		pkg, _ := os.ReadFile("/sys/devices/system/cpu/cpu" + strconv.Itoa(lp) + "/topology/physical_package_id")
		key = strings.TrimSpace(string(pkg)) + "/" + key
		c, ok := byKey[key]
		if !ok {
			c = &cpuCore{}
			if big[lp] {
				c.eff = 1
			}
			byKey[key] = c
			keys = append(keys, key)
		}
		c.lps = append(c.lps, lp)
	}
	if len(keys) == 0 {
		return flatTopology()
	}
	out := make([]cpuCore, 0, len(keys))
	for _, k := range keys {
		out = append(out, *byKey[k])
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].lps[0] < out[j].lps[0] })
	return out
}

// cpuList reads a list like "0-7,16" into a set.
func cpuList(path string) map[int]bool {
	b, err := os.ReadFile(path)
	out := map[int]bool{}
	if err != nil {
		return out
	}
	for _, part := range strings.Split(strings.TrimSpace(string(b)), ",") {
		lo, hi, found := strings.Cut(part, "-")
		a, err := strconv.Atoi(lo)
		if err != nil {
			continue
		}
		z := a
		if found {
			if z, err = strconv.Atoi(hi); err != nil {
				continue
			}
		}
		for i := a; i <= z; i++ {
			out[i] = true
		}
	}
	return out
}

func memAvailable() (int, bool) {
	f, err := os.Open("/proc/meminfo")
	if err != nil {
		return 0, false
	}
	defer f.Close()
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		if v, ok := strings.CutPrefix(sc.Text(), "MemAvailable:"); ok {
			kb, err := strconv.Atoi(strings.TrimSuffix(strings.TrimSpace(v), " kB"))
			return kb * 1024, err == nil
		}
	}
	return 0, false
}
