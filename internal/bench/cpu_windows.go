package bench

import (
	"encoding/binary"
	"unsafe"

	"golang.org/x/sys/windows"
)

var (
	k32                     = windows.NewLazySystemDLL("kernel32.dll")
	procSetThreadInfo       = k32.NewProc("SetThreadInformation")
	procSetThreadAffinity   = k32.NewProc("SetThreadAffinityMask")
	procGetLogicalProcEx    = k32.NewProc("GetLogicalProcessorInformationEx")
	procGlobalMemoryStatusE = k32.NewProc("GlobalMemoryStatusEx")
)

// fullSpeed opts the calling thread out of EcoQoS: Windows slows down
// threads of programs it thinks are in the background (efficiency cores,
// low clocks), which would make results depend on the window.
func fullSpeed() {
	if procSetThreadInfo.Find() != nil {
		return
	}
	st := struct{ Version, ControlMask, StateMask uint32 }{1, 1, 0}
	h, _ := windows.GetCurrentThread()
	procSetThreadInfo.Call(uintptr(h), 3, uintptr(unsafe.Pointer(&st)), unsafe.Sizeof(st)) // ThreadPowerThrottling
}

// pin keeps the calling thread on one logical processor (the first 64).
func pin(lp int) {
	fullSpeed()
	if lp < 0 || lp >= 64 || procSetThreadAffinity.Find() != nil {
		return
	}
	h, _ := windows.GetCurrentThread()
	procSetThreadAffinity.Call(uintptr(h), uintptr(1)<<lp)
}

// topology lists the physical cores with their efficiency class (higher is
// faster on hybrid processors) and logical processors.
func topology() []cpuCore {
	if procGetLogicalProcEx.Find() != nil {
		return flatTopology()
	}
	var size uint32
	procGetLogicalProcEx.Call(0, 0, uintptr(unsafe.Pointer(&size)))
	if size == 0 {
		return flatTopology()
	}
	buf := make([]byte, size)
	if r, _, _ := procGetLogicalProcEx.Call(0, uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&size))); r == 0 {
		return flatTopology()
	}
	var cores []cpuCore
	le := binary.LittleEndian
	for off := 0; off+8 <= int(size); {
		rel := le.Uint32(buf[off:])
		sz := int(le.Uint32(buf[off+4:]))
		if sz <= 0 || off+sz > int(size) {
			break
		}
		if rel == 0 && sz >= 48 { // RelationProcessorCore
			c := cpuCore{eff: int(buf[off+9])}
			groups := int(le.Uint16(buf[off+30:]))
			for g := range groups {
				base := off + 32 + g*16
				if base+10 > off+sz {
					break
				}
				mask := le.Uint64(buf[base:])
				group := int(le.Uint16(buf[base+8:]))
				for b := range 64 {
					if mask>>b&1 == 1 {
						c.lps = append(c.lps, group*64+b)
					}
				}
			}
			if len(c.lps) > 0 {
				cores = append(cores, c)
			}
		}
		off += sz
	}
	if len(cores) == 0 {
		return flatTopology()
	}
	return cores
}

func memAvailable() (int, bool) {
	if procGlobalMemoryStatusE.Find() != nil {
		return 0, false
	}
	var m struct {
		Length, MemoryLoad                        uint32
		TotalPhys, AvailPhys, TotalPageFile       uint64
		AvailPageFile, TotalVirtual, AvailVirtual uint64
		AvailExtendedVirtual                      uint64
	}
	m.Length = uint32(unsafe.Sizeof(m))
	if r, _, _ := procGlobalMemoryStatusE.Call(uintptr(unsafe.Pointer(&m))); r == 0 {
		return 0, false
	}
	return int(m.AvailPhys), true
}
