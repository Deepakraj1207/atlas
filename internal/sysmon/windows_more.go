//go:build windows

package sysmon

import (
	"fmt"
	"strings"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/deepakraj1207/atlas/internal/core"
)

// ---- memory details ----

// performanceInformation is PERFORMANCE_INFORMATION.
type performanceInformation struct {
	cb                                                 uint32
	CommitTotal, CommitLimit, CommitPeak               uintptr
	PhysicalTotal, PhysicalAvailable, SystemCache      uintptr
	KernelTotal, KernelPaged, KernelNonpaged, PageSize uintptr
	HandleCount, ProcessCount, ThreadCount             uint32
}

var procGetPerformanceInfo = kernel32.NewProc("K32GetPerformanceInfo")

// addMemoryDetails fills in the cache, commit and kernel pools.
func addMemoryDetails(m *core.MemStats) {
	var p performanceInformation
	p.cb = uint32(unsafe.Sizeof(p))
	if procGetPerformanceInfo.Find() != nil {
		return
	}
	if ok, _, _ := procGetPerformanceInfo.Call(uintptr(unsafe.Pointer(&p)), uintptr(p.cb)); ok == 0 {
		return
	}
	pg := uint64(p.PageSize)
	m.Cached = uint64(p.SystemCache) * pg
	m.Committed = uint64(p.CommitTotal) * pg
	m.CommitLimit = uint64(p.CommitLimit) * pg
	m.Paged = uint64(p.KernelPaged) * pg
	m.NonPaged = uint64(p.KernelNonpaged) * pg
}

// ---- performance counters (disk activity, graphics usage) ----

var (
	pdh                      = windows.NewLazySystemDLL("pdh.dll")
	procPdhOpenQuery         = pdh.NewProc("PdhOpenQueryW")
	procPdhAddEnglishCounter = pdh.NewProc("PdhAddEnglishCounterW")
	procPdhCollectQueryData  = pdh.NewProc("PdhCollectQueryData")
	procPdhGetFormattedArray = pdh.NewProc("PdhGetFormattedCounterArrayW")
	errPdhUnavailable        = fmt.Errorf("performance counters are unavailable")
)

const (
	pdhFmtDouble  = 0x00000200
	pdhFmtNoCap   = 0x00008000
	pdhMoreData   = 0x800007D2
	pdhItemSize   = 24 // PDH_FMT_COUNTERVALUE_ITEM_W on 32- and 64-bit Windows
	pdhValueValid = 0
)

// counters is one PDH query with the counters ATLAS reads every second.
// The first collection has nothing to compare with, so rates start on the
// second.
type counters struct {
	once                     sync.Once
	ok                       bool
	query                    uintptr
	read, write, engine, mem uintptr
	perfH                    uintptr
	// perf is the processor's speed against its rated clock, in percent,
	// from the last collection (Task Manager's "Speed"); 0 if unknown.
	perf float64
}

func (c *counters) init() {
	if procPdhOpenQuery.Find() != nil {
		return
	}
	if r, _, _ := procPdhOpenQuery.Call(0, 0, uintptr(unsafe.Pointer(&c.query))); r != 0 {
		return
	}
	add := func(path string) uintptr {
		p, _ := windows.UTF16PtrFromString(path)
		var h uintptr
		if r, _, _ := procPdhAddEnglishCounter.Call(c.query, uintptr(unsafe.Pointer(p)), 0, uintptr(unsafe.Pointer(&h))); r != 0 {
			return 0
		}
		return h
	}
	c.read = add(`\PhysicalDisk(_Total)\Disk Read Bytes/sec`)
	c.write = add(`\PhysicalDisk(_Total)\Disk Write Bytes/sec`)
	c.engine = add(`\GPU Engine(*)\Utilization Percentage`)
	c.mem = add(`\GPU Adapter Memory(*)\Dedicated Usage`)
	c.perfH = add(`\Processor Information(_Total)\% Processor Performance`)
	c.ok = true
}

type pdhValue struct {
	name  string
	value float64
}

// values reads a counter's instances; nil when it has none yet.
func (c *counters) values(h uintptr) []pdhValue {
	if h == 0 {
		return nil
	}
	var size, count uint32
	r, _, _ := procPdhGetFormattedArray.Call(h, pdhFmtDouble|pdhFmtNoCap, uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&count)), 0)
	if uint32(r) != pdhMoreData || size == 0 {
		return nil
	}
	buf := make([]byte, size)
	r, _, _ = procPdhGetFormattedArray.Call(h, pdhFmtDouble|pdhFmtNoCap, uintptr(unsafe.Pointer(&size)), uintptr(unsafe.Pointer(&count)), uintptr(unsafe.Pointer(&buf[0])))
	if r != 0 {
		return nil
	}
	out := make([]pdhValue, 0, count)
	for i := 0; i < int(count) && (i+1)*pdhItemSize <= len(buf); i++ {
		item := buf[i*pdhItemSize:]
		if *(*uint32)(unsafe.Pointer(&item[8])) != pdhValueValid {
			continue
		}
		name := windows.UTF16PtrToString(*(**uint16)(unsafe.Pointer(&item[0])))
		out = append(out, pdhValue{name: name, value: *(*float64)(unsafe.Pointer(&item[16]))})
	}
	return out
}

// collect reads the counters now: disk rates, and each graphics adapter's
// usage and memory by its LUID.
func (c *counters) collect() (disk *[2]float64, busy map[string]float64, mem map[string]uint64) {
	c.once.Do(c.init)
	if !c.ok {
		return nil, nil, nil
	}
	if r, _, _ := procPdhCollectQueryData.Call(c.query); r != 0 {
		return nil, nil, nil
	}
	c.perf = 0
	if pv := c.values(c.perfH); len(pv) > 0 && pv[0].value > 0 {
		c.perf = pv[0].value
	}
	rd, wr := c.values(c.read), c.values(c.write)
	if len(rd) > 0 && len(wr) > 0 {
		disk = &[2]float64{rd[0].value, wr[0].value}
	}
	// Task Manager's figure: each engine type's total, the busiest type.
	byType := map[string]map[string]float64{}
	for _, v := range c.values(c.engine) {
		luid, typ := gpuInstance(v.name)
		if luid == "" {
			continue
		}
		if byType[luid] == nil {
			byType[luid] = map[string]float64{}
		}
		byType[luid][typ] += v.value
	}
	busy = map[string]float64{}
	for luid, types := range byType {
		for _, v := range types {
			busy[luid] = max(busy[luid], min(v, 100))
		}
	}
	mem = map[string]uint64{}
	for _, v := range c.values(c.mem) {
		if luid, _ := gpuInstance(v.name); luid != "" {
			mem[luid] += uint64(v.value)
		}
	}
	return disk, busy, mem
}

// gpuInstance reads "pid_12_luid_0x00000000_0x0000D1A5_phys_0_eng_0_engtype_3D"
// or "luid_0x00000000_0x0000D1A5_phys_0": the adapter's LUID ("high_low")
// and the engine type.
func gpuInstance(name string) (luid, typ string) {
	l := strings.ToLower(name)
	i := strings.Index(l, "luid_")
	if i < 0 {
		return "", ""
	}
	parts := strings.SplitN(l[i+5:], "_", 3)
	if len(parts) < 2 {
		return "", ""
	}
	luid = parts[0] + "_" + parts[1]
	if j := strings.Index(l, "engtype_"); j >= 0 {
		typ = l[j+8:]
	}
	return luid, typ
}

// ---- graphics adapters, through DXGI ----

type luid struct {
	Low  uint32
	High int32
}

func (l luid) key() string { return fmt.Sprintf("0x%08x_0x%08x", uint32(l.High), l.Low) }

// adapterDesc1 is DXGI_ADAPTER_DESC1.
type adapterDesc1 struct {
	Description                                                     [128]uint16
	VendorID, DeviceID, SubSysID, Revision                          uint32
	DedicatedVideoMemory, DedicatedSystemMemory, SharedSystemMemory uintptr
	AdapterLuid                                                     luid
	Flags                                                           uint32
}

type adapter struct {
	name       string
	luid       string
	vram       uint64
	integrated bool
}

var (
	dxgi                   = windows.NewLazySystemDLL("dxgi.dll")
	procCreateDXGIFactory1 = dxgi.NewProc("CreateDXGIFactory1")
	iidIDXGIFactory1       = windows.GUID{Data1: 0x770aae78, Data2: 0xf26f, Data3: 0x4dba, Data4: [8]byte{0xa8, 0x29, 0x25, 0x3c, 0x83, 0xd1, 0xb3, 0x87}}
)

func comCall(obj unsafe.Pointer, method int, args ...uintptr) uintptr {
	vtbl := *(*unsafe.Pointer)(obj)
	fn := *(*uintptr)(unsafe.Add(vtbl, method*int(unsafe.Sizeof(uintptr(0)))))
	r, _, _ := syscall.SyscallN(fn, append([]uintptr{uintptr(obj)}, args...)...)
	return r
}

// readAdapters lists the real graphics adapters (not Microsoft's software
// one), once: they don't change while ATLAS runs.
func readAdapters() []adapter {
	if procCreateDXGIFactory1.Find() != nil {
		return nil
	}
	var factory unsafe.Pointer
	if r, _, _ := procCreateDXGIFactory1.Call(uintptr(unsafe.Pointer(&iidIDXGIFactory1)), uintptr(unsafe.Pointer(&factory))); r != 0 || factory == nil {
		return nil
	}
	defer comCall(factory, 2) // Release
	var out []adapter
	seen := map[string]bool{}
	for i := uintptr(0); i < 16; i++ {
		var a unsafe.Pointer
		if r := comCall(factory, 12, i, uintptr(unsafe.Pointer(&a))); r != 0 || a == nil { // EnumAdapters1
			break
		}
		var d adapterDesc1
		r := comCall(a, 10, uintptr(unsafe.Pointer(&d))) // GetDesc1
		comCall(a, 2)
		if r != 0 || d.Flags&2 != 0 || d.VendorID == 0x1414 { // software or Microsoft Basic Render
			continue
		}
		key := d.AdapterLuid.key()
		if seen[key] {
			continue
		}
		seen[key] = true
		out = append(out, adapter{name: strings.TrimSpace(windows.UTF16ToString(d.Description[:])), luid: key,
			vram: uint64(d.DedicatedVideoMemory), integrated: uint64(d.DedicatedVideoMemory) < 1<<30})
	}
	return out
}

// gpuStats joins the adapters with their counters.
func gpuStats(as []adapter, busy map[string]float64, mem map[string]uint64) []core.GPUStats {
	out := make([]core.GPUStats, 0, len(as))
	for _, a := range as {
		g := core.GPUStats{Name: a.name, Integrated: a.integrated, VRAMTotal: a.vram}
		if b, ok := busy[a.luid]; ok {
			g.Busy, g.BusyKnown = b, true
		} else if busy != nil {
			g.BusyKnown = true // counters work; nothing used this adapter
		}
		g.VRAMUsed = mem[a.luid]
		out = append(out, g)
	}
	return out
}
