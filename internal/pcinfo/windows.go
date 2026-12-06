//go:build windows

package pcinfo

import (
	"context"
	"strings"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/winps"
)

// pcScript is StellarHub's SCRIPT, SCRIPT_SYSDISK and SCRIPT_NETS in one
// run. Video memory comes from the display adapters' registry entries
// (AdapterRAM stops at 4 GB). It only reads.
const pcScript = `
$cs = Get-CimInstance Win32_ComputerSystem; $en = Get-CimInstance Win32_SystemEnclosure; $os = Get-CimInstance Win32_OperatingSystem
$bb = Get-CimInstance Win32_BaseBoard | Select-Object -First 1
$cpu = Get-CimInstance Win32_Processor | Select-Object -First 1; $bios = Get-CimInstance Win32_BIOS
$disp = (Get-ItemProperty 'HKLM:\SOFTWARE\Microsoft\Windows NT\CurrentVersion')
$vram = @{}; Get-ItemProperty 'HKLM:\SYSTEM\CurrentControlSet\Control\Class\{4d36e968-e325-11ce-bfc1-08002be10318}\0*' -ErrorAction SilentlyContinue | ForEach-Object {
  $q = $_.'HardwareInformation.qwMemorySize'; if ($q -and $_.DriverDesc) { $vram["$($_.DriverDesc)"] = [uint64]$q } }
$sizes = @{}; Get-CimInstance -Namespace root\wmi WmiMonitorBasicDisplayParams -ErrorAction SilentlyContinue | ForEach-Object { $sizes[$_.InstanceName] = $_ }
$conn = @{}; Get-CimInstance -Namespace root\wmi WmiMonitorConnectionParams -ErrorAction SilentlyContinue | ForEach-Object { $conn[$_.InstanceName] = [int64]$_.VideoOutputTechnology }
$mons = @(Get-CimInstance -Namespace root\wmi WmiMonitorID -ErrorAction SilentlyContinue | ForEach-Object {
  $n = ($_.UserFriendlyName | Where-Object {$_}); $m = ($_.ManufacturerName | Where-Object {$_}); $c = ($_.ProductCodeID | Where-Object {$_})
  $s = $sizes[$_.InstanceName]
  [pscustomobject]@{ name=(-join ($n | ForEach-Object {[char]$_})); maker=(-join ($m | ForEach-Object {[char]$_})); code=(-join ($c | ForEach-Object {[char]$_}))
    wcm=[int]$(if ($s) { $s.MaxHorizontalImageSize } else { 0 }); hcm=[int]$(if ($s) { $s.MaxVerticalImageSize } else { 0 }); tech=$(if ($conn.ContainsKey($_.InstanceName)) { $conn[$_.InstanceName] } else { -1 }) } })
$sys = $null; try { $sys = "$((Get-Partition -DriveLetter $env:SystemDrive[0] -ErrorAction Stop | Select-Object -First 1).DiskNumber)" } catch {}
$disks = @(); try { $disks = @(Get-PhysicalDisk -ErrorAction Stop | ForEach-Object { [pscustomobject]@{ id="$($_.DeviceId)"; name="$($_.FriendlyName)"; media="$($_.MediaType)"; bus="$($_.BusType)"; size=[uint64]$_.Size } }) } catch {}
$nets = @(); try { $nets = @(Get-NetAdapter -Physical -ErrorAction Stop | Where-Object Status -eq 'Up' | ForEach-Object { [pscustomobject]@{ name="$($_.InterfaceDescription)"; speed="$($_.LinkSpeed)"; media="$($_.PhysicalMediaType)" } }) } catch {}
$bat = Get-CimInstance Win32_Battery -ErrorAction SilentlyContinue | Select-Object -First 1
[pscustomobject]@{
  maker="$($cs.Manufacturer)"; model="$($cs.Model)"; family="$($cs.SystemFamily)"; sku="$($cs.SystemSKUNumber)"; chassis=@($en.ChassisTypes | ForEach-Object { [int]$_ }); pctype=[int]$cs.PCSystemType; pctypeex=[int]$cs.PCSystemTypeEx
  os="$($os.Caption)"; osver="$($disp.DisplayVersion)"; build="$($os.BuildNumber)"; ubr=[int]$disp.UBR
  bios="$($bios.SMBIOSBIOSVersion)"; board="$($bb.Product)"; boardmaker="$($bb.Manufacturer)"
  cpu=[pscustomobject]@{ name="$($cpu.Name)".Trim(); cores=[int]$cpu.NumberOfCores; threads=[int]$cpu.NumberOfLogicalProcessors; maxmhz=[int]$cpu.MaxClockSpeed; l2=[int]$cpu.L2CacheSize; l3=[int]$cpu.L3CacheSize }
  gpus=@(Get-CimInstance Win32_VideoController | ForEach-Object { $v = $vram["$($_.Name)"]; if (-not $v) { $v = [uint64]$_.AdapterRAM }; [pscustomobject]@{ name="$($_.Name)"; driver="$($_.DriverVersion)"; vram=[uint64]$v } })
  ram=@(Get-CimInstance Win32_PhysicalMemory | ForEach-Object { [pscustomobject]@{ cap=[uint64]$_.Capacity; speed=[int]$_.Speed; maker="$($_.Manufacturer)".Trim(); type=[int]$_.SMBIOSMemoryType } })
  slots=[int](Get-CimInstance Win32_PhysicalMemoryArray | Measure-Object -Property MemoryDevices -Sum).Sum
  disks=$disks; sysdisk=$sys
  audio=@(Get-CimInstance Win32_SoundDevice | Where-Object { $_.Status -eq 'OK' } | ForEach-Object { "$($_.Name)" })
  monitors=$mons; nets=$nets
  battery=[bool]$bat; batterypct=[int]$(if ($bat) { $bat.EstimatedChargeRemaining } else { 0 }); plugged=[bool]$(if ($bat) { $bat.BatteryStatus -eq 2 -or $bat.BatteryStatus -ge 6 } else { $false })
} | ConvertTo-Json -Depth 4 -Compress`

func query(ctx context.Context) (raw, error) {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	var r raw
	err := winps.JSON(ctx, pcScript, &r)
	sortDisks(r.Disks)
	return r, err
}

// healthScript is StellarHub's _health_ps.
const healthScript = `
$mp = Get-CimInstance -Namespace root/Microsoft/Windows/Defender -ClassName MSFT_MpComputerStatus -ErrorAction SilentlyContinue
$err = @(Get-CimInstance Win32_PnPEntity -Filter 'ConfigManagerErrorCode<>0' -ErrorAction SilentlyContinue | Where-Object { $_.ConfigManagerErrorCode -ne 22 })
$rp = $null; try { $rp = Get-ComputerRestorePoint -ErrorAction Stop | Sort-Object SequenceNumber | Select-Object -Last 1 } catch {}
$av = @(Get-CimInstance -Namespace root\SecurityCenter2 AntiVirusProduct -ErrorAction SilentlyContinue | ForEach-Object { "$($_.displayName)" })
[pscustomobject]@{
  defender = if ($mp) { [bool]$mp.RealTimeProtectionEnabled } else { $null }
  antivirus = $av
  deviceErrors = $err.Count
  errorNames = @($err | Select-Object -First 5 | ForEach-Object { "$($_.Name)" })
  restore = if ($rp) { $rp.ConvertToDateTime($rp.CreationTime).ToUniversalTime().ToString('o') } else { $null }
  restoreAccess = [bool]([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)
} | ConvertTo-Json -Depth 3 -Compress`

func readHealth(ctx context.Context) (core.PCHealth, error) {
	ctx, cancel := context.WithTimeout(ctx, 40*time.Second)
	defer cancel()
	var h core.PCHealth
	if err := winps.JSON(ctx, healthScript, &h); err != nil {
		return core.PCHealth{}, err
	}
	h.Known = true
	var names []string
	for _, n := range h.ErrorNames {
		if strings.TrimSpace(n) != "" {
			names = append(names, n)
		}
	}
	h.ErrorNames = names
	return h, nil
}
