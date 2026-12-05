//go:build windows

package hwinfo

import (
	"context"
	"errors"
	"fmt"
	"net"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/winps"
)

// hardwareScript reads the disks, memory modules and battery wear. The
// battery classes can be refused without administrator rights; that part
// is then left out.
const hardwareScript = `$d=@{}
try { $d.disks=@(Get-PhysicalDisk -ErrorAction Stop | ForEach-Object { @{name="$($_.FriendlyName)";media="$($_.MediaType)";bus="$($_.BusType)";size=[uint64]$_.Size;health="$($_.HealthStatus)"} }) } catch { $d.disksErr="$_" }
try { $d.mem=@(Get-CimInstance Win32_PhysicalMemory -ErrorAction Stop | ForEach-Object { @{slot="$($_.DeviceLocator)";maker="$($_.Manufacturer)".Trim();part="$($_.PartNumber)".Trim();size=[uint64]$_.Capacity;mhz=[int]$_.ConfiguredClockSpeed} }) } catch { $d.memErr="$_" }
try { $d.slots=[int](Get-CimInstance Win32_PhysicalMemoryArray -ErrorAction Stop | Measure-Object -Property MemoryDevices -Sum).Sum } catch {}
try { $s=Get-CimInstance -Namespace root\wmi -ClassName BatteryStaticData -ErrorAction Stop | Select-Object -First 1
 $f=Get-CimInstance -Namespace root\wmi -ClassName BatteryFullChargedCapacity -ErrorAction Stop | Select-Object -First 1
 $c=Get-CimInstance -Namespace root\wmi -ClassName BatteryCycleCount -ErrorAction SilentlyContinue | Select-Object -First 1
 if ($s) { $d.battery=@{maker="$($s.ManufactureName)";model="$($s.DeviceName)";design=[uint64]$s.DesignedCapacity;full=[uint64]$f.FullChargedCapacity;cycles=[int]$c.CycleCount} } } catch {}
$d | ConvertTo-Json -Depth 4 -Compress`

type psHardware struct {
	Disks []struct {
		Name, Media, Bus, Health string
		Size                     uint64
	}
	DisksErr string
	Mem      []struct {
		Slot, Maker, Part string
		Size              uint64
		MHz               int
	}
	MemErr  string
	Slots   int
	Battery *struct {
		Maker, Model string
		Design, Full uint64
		Cycles       int
	}
}

func readHardware(ctx context.Context) (core.Hardware, error) {
	var h core.Hardware
	h.Adapters = adapters()
	ctx, cancel := context.WithTimeout(ctx, 60*time.Second)
	defer cancel()
	var p psHardware
	if err := winps.JSON(ctx, hardwareScript, &p); err != nil {
		h.Problems = append(h.Problems, "Disks, memory modules and battery: "+err.Error())
		return h, nil
	}
	for _, d := range p.Disks {
		media := map[string]string{"SSD": "SSD", "HDD": "HDD"}[d.Media]
		h.Disks = append(h.Disks, core.PhysicalDisk{Name: d.Name, Media: media, Bus: d.Bus, Size: d.Size,
			Health: d.Health, Removable: d.Bus == "USB" || d.Bus == "SD" || d.Bus == "MMC"})
	}
	if p.DisksErr != "" {
		h.Problems = append(h.Problems, "Disks: "+p.DisksErr)
	}
	for _, m := range p.Mem {
		h.Memory = append(h.Memory, core.MemoryModule{Slot: m.Slot, Maker: m.Maker, Part: m.Part, Size: m.Size, MHz: m.MHz})
	}
	if p.MemErr != "" {
		h.Problems = append(h.Problems, "Memory modules: "+p.MemErr)
	}
	h.MemorySlots = p.Slots
	if b := p.Battery; b != nil && b.Design > 0 {
		h.Battery = &core.BatteryDetails{Maker: b.Maker, Model: b.Model, Design: b.Design, Full: b.Full, Cycles: b.Cycles}
	}
	return h, nil
}

// adapters lists the network connections, with their addresses, router
// and DNS servers.
func adapters() []core.NetAdapter {
	size := uint32(32 << 10)
	var buf []byte
	for i := 0; i < 3; i++ {
		buf = make([]byte, size)
		err := windows.GetAdaptersAddresses(windows.AF_UNSPEC, windows.GAA_FLAG_INCLUDE_GATEWAYS, 0,
			(*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0])), &size)
		if err == nil {
			break
		}
		if !errors.Is(err, windows.ERROR_BUFFER_OVERFLOW) {
			return nil
		}
		buf = nil
	}
	if buf == nil {
		return nil
	}
	var out []core.NetAdapter
	for a := (*windows.IpAdapterAddresses)(unsafe.Pointer(&buf[0])); a != nil; a = a.Next {
		if a.IfType == windows.IF_TYPE_SOFTWARE_LOOPBACK || a.IfType == 131 { // tunnels
			continue
		}
		n := core.NetAdapter{Name: windows.UTF16PtrToString(a.FriendlyName), Up: a.OperStatus == windows.IfOperStatusUp, Kind: "Other"}
		switch a.IfType {
		case 71: // IF_TYPE_IEEE80211
			n.Kind = "Wi-Fi"
		case windows.IF_TYPE_ETHERNET_CSMACD:
			n.Kind = "Wired"
		}
		if a.PhysicalAddressLength > 0 {
			n.MAC = net.HardwareAddr(a.PhysicalAddress[:a.PhysicalAddressLength]).String()
		}
		for u := a.FirstUnicastAddress; u != nil; u = u.Next {
			if ip := u.Address.IP(); ip != nil && !ip.IsLinkLocalUnicast() {
				n.IPs = append(n.IPs, ip.String())
			}
		}
		for g := a.FirstGatewayAddress; g != nil; g = g.Next {
			if ip := g.Address.IP(); ip != nil {
				n.Gateways = append(n.Gateways, ip.String())
			}
		}
		for d := a.FirstDnsServerAddress; d != nil; d = d.Next {
			if ip := d.Address.IP(); ip != nil && !ip.IsLinkLocalUnicast() {
				n.DNS = append(n.DNS, ip.String())
			}
		}
		if n.Up && a.ReceiveLinkSpeed != ^uint64(0) {
			n.LinkBps = a.ReceiveLinkSpeed
		}
		// Virtual adapters with no address and nothing behind them are noise.
		if n.Kind == "Other" && len(n.IPs) == 0 {
			continue
		}
		out = append(out, n)
	}
	return out
}

func fastStartup() bool {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\Session Manager\Power`, registry.QUERY_VALUE)
	if err != nil {
		return false
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue("HiberbootEnabled")
	return err == nil && v == 1
}

// eventsScript reads the System log's critical and error events of the
// last days. Get-WinEvent says "No events were found" by failing; that is
// an empty list.
const eventsScript = `try { $e=@(Get-WinEvent -FilterHashtable @{LogName='System';Level=1,2;StartTime=(Get-Date).AddDays(-%d)} -MaxEvents 500 -ErrorAction Stop | ForEach-Object { @{src="$($_.ProviderName)";id=[int]$_.Id;level=[int]$_.Level;msg="$($_.Message)";t=$_.TimeCreated.ToUniversalTime().ToString('o')} }) } catch { if ($_.FullyQualifiedErrorId -like 'NoMatchingEventsFound*') { $e=@() } else { throw } }
ConvertTo-Json -InputObject $e -Depth 3 -Compress`

type psEvent struct {
	Src   string
	ID    int
	Level int
	Msg   string
	T     string
}

func readEvents(ctx context.Context, since time.Time) ([]core.HealthEvent, error) {
	days := max(int(time.Since(since).Hours()/24+0.5), 1)
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	var raw []psEvent
	if err := winps.JSON(ctx, fmt.Sprintf(eventsScript, days), &raw); err != nil {
		return nil, fmt.Errorf("the Windows event log couldn't be read: %w", err)
	}
	return toEvents(raw), nil
}

func toEvents(raw []psEvent) []core.HealthEvent {
	out := make([]core.HealthEvent, 0, len(raw))
	for _, e := range raw {
		t, _ := time.Parse(time.RFC3339Nano, e.T)
		out = append(out, core.HealthEvent{Source: e.Src, ID: e.ID, Level: max(e.Level, 1), Message: e.Msg, Last: t})
	}
	return out
}
