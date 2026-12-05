//go:build windows

package drivers

import (
	"context"
	"fmt"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/winps"
)

type winPlatform struct{}

func newPlatform() platform { return winPlatform{} }

const driversScript = `$d=@(Get-CimInstance Win32_PnPSignedDriver -ErrorAction Stop|?{$_.DeviceName -and $_.DriverProviderName}|%{@{d=[string]$_.DeviceName;c=[string]$_.DeviceClass;p=[string]$_.DriverProviderName;v=[string]$_.DriverVersion;t=$(if($_.DriverDate){$_.DriverDate.ToString('yyyy-MM-dd')}else{''});s=[bool]$_.IsSigned;f=[string]$_.InfName}})
$p=@(Get-CimInstance Win32_PnPEntity -Filter 'ConfigManagerErrorCode<>0' -ErrorAction SilentlyContinue|%{@{d=[string]$_.Name;c=[string]$_.PNPClass;code=[int]$_.ConfigManagerErrorCode}})
ConvertTo-Json -Compress -Depth 3 -InputObject @{drivers=$d;problems=$p}`

type psDriver struct {
	D, C, P, V, T, F string
	S                bool
}

func (winPlatform) drivers(ctx context.Context) ([]core.Driver, []rawProblem, []string, error) {
	var out struct {
		Drivers  []psDriver   `json:"drivers"`
		Problems []rawProblem `json:"problems"`
	}
	if err := winps.JSON(ctx, driversScript, &out); err != nil {
		return nil, nil, nil, fmt.Errorf("couldn't read the drivers: %w", err)
	}
	var ds []core.Driver
	seen := map[string]bool{}
	for _, d := range out.Drivers {
		k := d.D + "|" + d.V + "|" + d.F
		if seen[k] {
			continue
		}
		seen[k] = true
		ds = append(ds, core.Driver{Device: d.D, Class: className(d.C), Provider: d.P, Version: d.V, Date: d.T, Signed: d.S, File: d.F})
	}
	for i := range out.Problems {
		out.Problems[i].Class = className(out.Problems[i].Class)
	}
	return ds, out.Problems, nil, nil
}

// className makes Windows' device classes readable.
func className(c string) string {
	switch c {
	case "DISPLAY", "Display":
		return "Display"
	case "NET", "Net":
		return "Network"
	case "MEDIA", "Media":
		return "Sound"
	case "HIDClass", "HIDCLASS":
		return "Input"
	case "USB", "USBDevice":
		return "USB"
	case "DiskDrive", "DISKDRIVE":
		return "Drive"
	case "SCSIAdapter", "HDC", "hdc", "SCSIADAPTER":
		return "Storage controller"
	case "Bluetooth", "BLUETOOTH":
		return "Bluetooth"
	case "Camera", "Image":
		return "Camera"
	case "Monitor", "MONITOR":
		return "Screen"
	case "System", "SYSTEM":
		return "System"
	case "":
		return "Other"
	}
	return c
}

const updatesScript = `$s=(New-Object -ComObject Microsoft.Update.Session).CreateUpdateSearcher();$s.Online=$true
$r=$s.Search("IsInstalled=0 and Type='Driver' and IsHidden=0")
ConvertTo-Json -Compress -InputObject @($r.Updates|%{@{t=[string]$_.Title;m=[string]$_.DriverModel;p=[string]$_.DriverProvider;d=$(if($_.DriverVerDate){([datetime]$_.DriverVerDate).ToString('yyyy-MM-dd')}else{''});s=[int64]$_.MaxDownloadSize}})`

func (winPlatform) updates(ctx context.Context) ([]core.DriverUpdate, string, string, error) {
	var raw []struct {
		T, M, P, D string
		S          int64
	}
	how := "Windows installs driver updates from Settings › Windows Update › Advanced options › Optional updates. ATLAS opens that page; Windows shows what changes and can roll a driver back."
	if err := winps.JSON(ctx, updatesScript, &raw); err != nil {
		return nil, "Windows Update", how, fmt.Errorf("Windows Update didn't answer: %w", err)
	}
	var us []core.DriverUpdate
	for _, u := range raw {
		us = append(us, core.DriverUpdate{Title: u.T, Device: u.M, Provider: u.P, Date: u.D, Size: u.S})
	}
	return us, "Windows Update", how, nil
}

func (winPlatform) openInstaller() error {
	return winps.Open("ms-settings:windowsupdate-optionalupdates")
}

func (winPlatform) openDeviceManager() error { return winps.Open("devmgmt.msc") }
