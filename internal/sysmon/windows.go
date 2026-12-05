//go:build windows

package sysmon

import (
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/deepakraj1207/atlas/internal/core"
)

type winReader struct {
	cpuName  string
	mhz      int
	adapters []adapter
	pdh      counters
}

func newReader() reader {
	r := &winReader{adapters: readAdapters()}
	if k, err := registry.OpenKey(registry.LOCAL_MACHINE, `HARDWARE\DESCRIPTION\System\CentralProcessor\0`, registry.QUERY_VALUE); err == nil {
		name, _, _ := k.GetStringValue("ProcessorNameString")
		r.cpuName = cleanCPUName(name)
		if mhz, _, err := k.GetIntegerValue("~MHz"); err == nil {
			r.mhz = int(mhz)
		}
		k.Close()
	}
	return r
}

func endedSummary(name string) string { return "Ended " + name + "." }

func (w *winReader) end(pid int) error {
	h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, uint32(pid))
	if err != nil {
		return err
	}
	defer windows.CloseHandle(h)
	return windows.TerminateProcess(h, 1)
}

func (w *winReader) read() raw {
	r := raw{at: time.Now(), cpuName: w.cpuName, mhz: w.mhz, procUnits: 1e7, uptime: windows.DurationSinceBoot()}
	r.cpu, r.cores = readCores()
	r.mem = readMemory()
	r.disks = readDrives()
	r.rx, r.tx, r.ifaces = readNetwork()
	r.battery = readPower()
	r.procs, r.procsErr = readProcesses()
	addMemoryDetails(&r.mem)
	var busy map[string]float64
	var mem map[string]uint64
	r.diskRates, busy, mem = w.pdh.collect()
	if p := w.pdh.perf; p > 0 && w.mhz > 0 {
		r.mhz = int(float64(w.mhz)*p/100 + .5) // the clock now, as Task Manager shows it
	}
	r.gpus = gpuStats(w.adapters, busy, mem)
	return r
}

// processorPerformance is SYSTEM_PROCESSOR_PERFORMANCE_INFORMATION.
type processorPerformance struct {
	Idle, Kernel, User, Dpc, Interrupt int64
	Count                              uint32
	_                                  uint32
}

func readCores() (cpuTimes, []cpuTimes) {
	n := windows.GetActiveProcessorCount(windows.ALL_PROCESSOR_GROUPS)
	if n == 0 {
		return cpuTimes{}, nil
	}
	buf := make([]processorPerformance, n)
	var got uint32
	size := uint32(len(buf)) * uint32(unsafe.Sizeof(buf[0]))
	if windows.NtQuerySystemInformation(windows.SystemProcessorPerformanceInformation, unsafe.Pointer(&buf[0]), size, &got) != nil {
		return cpuTimes{}, nil
	}
	buf = buf[:got/uint32(unsafe.Sizeof(buf[0]))]
	var all cpuTimes
	cores := make([]cpuTimes, len(buf))
	for i, p := range buf {
		total := uint64(p.Kernel + p.User) // kernel time includes idle time
		busy := total - uint64(p.Idle)
		cores[i] = cpuTimes{busy: busy, total: total}
		all.busy += busy
		all.total += total
	}
	return all, cores
}

type memoryStatusEx struct {
	Length               uint32
	MemoryLoad           uint32
	TotalPhys            uint64
	AvailPhys            uint64
	TotalPageFile        uint64
	AvailPageFile        uint64
	TotalVirtual         uint64
	AvailVirtual         uint64
	AvailExtendedVirtual uint64
}

var (
	kernel32                 = windows.NewLazySystemDLL("kernel32.dll")
	procGlobalMemoryStatusEx = kernel32.NewProc("GlobalMemoryStatusEx")
	procGetSystemPowerStatus = kernel32.NewProc("GetSystemPowerStatus")
	procGetProcessMemoryInfo = kernel32.NewProc("K32GetProcessMemoryInfo")
)

func readMemory() core.MemStats {
	var m memoryStatusEx
	m.Length = uint32(unsafe.Sizeof(m))
	if procGlobalMemoryStatusEx.Find() != nil {
		return core.MemStats{}
	}
	if ok, _, _ := procGlobalMemoryStatusEx.Call(uintptr(unsafe.Pointer(&m))); ok == 0 {
		return core.MemStats{}
	}
	out := core.MemStats{Total: m.TotalPhys, Used: m.TotalPhys - m.AvailPhys}
	// The "page file" figures are the commit limit: memory plus page files.
	if m.TotalPageFile > m.TotalPhys {
		out.SwapTotal = m.TotalPageFile - m.TotalPhys
		committed := m.TotalPageFile - m.AvailPageFile
		if committed > out.Used {
			out.SwapUsed = min(committed-out.Used, out.SwapTotal)
		}
	}
	return out
}

func readDrives() []core.DiskStats {
	mask, err := windows.GetLogicalDrives()
	if err != nil {
		return nil
	}
	var out []core.DiskStats
	for i := 0; i < 26; i++ {
		if mask&(1<<i) == 0 {
			continue
		}
		letter := string(rune('A'+i)) + ":"
		root, _ := windows.UTF16PtrFromString(letter + `\`)
		switch windows.GetDriveType(root) {
		case windows.DRIVE_FIXED, windows.DRIVE_REMOVABLE:
		default:
			continue
		}
		var free, total, totalFree uint64
		if windows.GetDiskFreeSpaceEx(root, &free, &total, &totalFree) != nil || total == 0 {
			continue
		}
		d := core.DiskStats{Mount: letter, Total: total, Free: free}
		var label, fs [windows.MAX_PATH + 1]uint16
		if windows.GetVolumeInformation(root, &label[0], uint32(len(label)), nil, nil, nil, &fs[0], uint32(len(fs))) == nil {
			d.Label, d.FS = windows.UTF16ToString(label[:]), windows.UTF16ToString(fs[:])
		}
		out = append(out, d)
	}
	return out
}

func readNetwork() (rx, tx uint64, up []string) {
	size := uint32(16 << 10)
	var buf []byte
	for range 3 {
		buf = make([]byte, size)
		err := windows.GetAdaptersAddresses(windows.AF_UNSPEC, windows.GAA_FLAG_SKIP_ANYCAST|windows.GAA_FLAG_SKIP_MULTICAST|windows.GAA_FLAG_SKIP_DNS_SERVER,
			0, (*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0])), &size)
		if err == nil {
			break
		}
		if err != windows.ERROR_BUFFER_OVERFLOW {
			return 0, 0, nil
		}
	}
	for a := (*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0])); a != nil; a = a.Next {
		if a.IfType == windows.IF_TYPE_SOFTWARE_LOOPBACK || a.IfType == windows.IF_TYPE_TUNNEL || a.OperStatus != windows.IfOperStatusUp {
			continue
		}
		name := windows.UTF16PtrToString(a.FriendlyName)
		if strings.HasPrefix(name, "vEthernet") { // Hyper-V switches repeat the real adapter's traffic
			continue
		}
		idx := a.IfIndex
		if idx == 0 {
			idx = a.Ipv6IfIndex
		}
		row := windows.MibIfRow2{InterfaceIndex: idx}
		if windows.GetIfEntry2Ex(windows.MibIfEntryNormal, &row) != nil {
			continue
		}
		rx += row.InOctets
		tx += row.OutOctets
		up = append(up, name)
	}
	return rx, tx, up
}

type systemPowerStatus struct {
	ACLineStatus        byte
	BatteryFlag         byte
	BatteryLifePercent  byte
	SystemStatusFlag    byte
	BatteryLifeTime     uint32
	BatteryFullLifeTime uint32
}

func readPower() *core.BatteryStats {
	if procGetSystemPowerStatus.Find() != nil {
		return nil
	}
	var s systemPowerStatus
	if ok, _, _ := procGetSystemPowerStatus.Call(uintptr(unsafe.Pointer(&s))); ok == 0 {
		return nil
	}
	if s.BatteryFlag&128 != 0 || s.BatteryFlag == 255 || s.BatteryLifePercent > 100 {
		return nil // no battery, or unknown
	}
	b := &core.BatteryStats{Percent: int(s.BatteryLifePercent), Plugged: s.ACLineStatus == 1, Charging: s.BatteryFlag&8 != 0}
	if !b.Plugged && s.BatteryLifeTime != 0xFFFFFFFF {
		b.Remaining = (time.Duration(s.BatteryLifeTime) * time.Second).Round(time.Minute)
	}
	return b
}

type processMemoryCounters struct {
	Cb                         uint32
	PageFaultCount             uint32
	PeakWorkingSetSize         uintptr
	WorkingSetSize             uintptr
	QuotaPeakPagedPoolUsage    uintptr
	QuotaPagedPoolUsage        uintptr
	QuotaPeakNonPagedPoolUsage uintptr
	QuotaNonPagedPoolUsage     uintptr
	PagefileUsage              uintptr
	PeakPagefileUsage          uintptr
}

func readProcesses() ([]rawProc, string) {
	snap, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil, err.Error()
	}
	defer windows.CloseHandle(snap)
	var e windows.ProcessEntry32
	e.Size = uint32(unsafe.Sizeof(e))
	var out []rawProc
	for err = windows.Process32First(snap, &e); err == nil; err = windows.Process32Next(snap, &e) {
		if e.ProcessID == 0 {
			continue
		}
		p := rawProc{pid: int(e.ProcessID), name: strings.TrimSuffix(windows.UTF16ToString(e.ExeFile[:]), ".exe")}
		h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, e.ProcessID)
		if err != nil {
			continue // protected system processes
		}
		var created, exited, kernel, user windows.Filetime
		if windows.GetProcessTimes(h, &created, &exited, &kernel, &user) == nil {
			p.cpu = ft(kernel) + ft(user)
			p.start = ft(created)
		}
		if procGetProcessMemoryInfo.Find() == nil {
			var mc processMemoryCounters
			mc.Cb = uint32(unsafe.Sizeof(mc))
			if ok, _, _ := procGetProcessMemoryInfo.Call(uintptr(h), uintptr(unsafe.Pointer(&mc)), uintptr(mc.Cb)); ok != 0 {
				p.mem = uint64(mc.WorkingSetSize)
			}
		}
		windows.CloseHandle(h)
		out = append(out, p)
	}
	return out, ""
}

func ft(f windows.Filetime) uint64 { return uint64(f.HighDateTime)<<32 | uint64(f.LowDateTime) }

func readDrivesNow() []core.DiskStats { return readDrives() }
