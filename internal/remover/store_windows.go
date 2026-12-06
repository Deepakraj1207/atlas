//go:build windows

package remover

import (
	"context"
	"encoding/xml"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/deepakraj1207/atlas/internal/winps"
)

var (
	msiGetProductInfo  = msi.NewProc("MsiGetProductInfoW")
	shlwapi            = windows.NewLazySystemDLL("shlwapi.dll")
	shLoadIndirectStrW = shlwapi.NewProc("SHLoadIndirectString")
)

// MSILocation is the InstallLocation Windows Installer keeps for a product.
func (m *WinMachine) MSILocation(code string) string {
	if msiGetProductInfo.Find() != nil {
		return ""
	}
	c, err1 := windows.UTF16PtrFromString(code)
	prop, err2 := windows.UTF16PtrFromString("InstallLocation")
	if err1 != nil || err2 != nil {
		return ""
	}
	buf := make([]uint16, 2048)
	n := uint32(len(buf))
	r, _, _ := msiGetProductInfo.Call(uintptr(unsafe.Pointer(c)), uintptr(unsafe.Pointer(prop)), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&n)))
	if r != 0 {
		return ""
	}
	return windows.UTF16ToString(buf[:n])
}

func indirectString(s string) string {
	if !strings.HasPrefix(s, "@") || shLoadIndirectStrW.Find() != nil {
		return s
	}
	in, err := windows.UTF16PtrFromString(s)
	if err != nil {
		return ""
	}
	buf := make([]uint16, 1024)
	r, _, _ := shLoadIndirectStrW.Call(uintptr(unsafe.Pointer(in)), uintptr(unsafe.Pointer(&buf[0])), 1024, 0)
	if r != 0 {
		return ""
	}
	return windows.UTF16ToString(buf)
}

// resolveResource turns "ms-resource:AppName" into the text it names.
func resolveResource(s, full, name string) string {
	s = strings.TrimSpace(s)
	if s == "" || !strings.HasPrefix(strings.ToLower(s), "ms-resource:") {
		return s
	}
	key := s[len("ms-resource:"):]
	cands := []string{"ms-resource://" + name + "/resources/" + key, "ms-resource://" + name + "/" + key, "ms-resource:///resources/" + key}
	if strings.HasPrefix(key, "//") {
		cands = []string{"ms-resource:" + key}
	}
	for _, c := range cands {
		if v := indirectString("@{" + full + "?" + c + "}"); v != "" && !strings.HasPrefix(strings.ToLower(v), "ms-resource") {
			return v
		}
	}
	return ""
}

type appxManifest struct {
	Properties struct {
		DisplayName          string `xml:"DisplayName"`
		PublisherDisplayName string `xml:"PublisherDisplayName"`
	} `xml:"Properties"`
}

// StoreApps are the Store apps that can be removed. Manifests are read
// from disk: asking Windows for each one is far slower.
func (m *WinMachine) StoreApps(ctx context.Context) []Program {
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	var data []struct {
		Name, Full, Family, Ver, Loc string
	}
	script := "@(Get-AppxPackage | Where-Object { -not $_.IsFramework -and -not $_.NonRemovable -and $_.SignatureKind -ne 'System' -and " +
		"-not $_.IsResourcePackage } | ForEach-Object { [pscustomobject]@{ Name=$_.Name; Full=$_.PackageFullName; " +
		"Family=$_.PackageFamilyName; Ver=[string]$_.Version; Loc=[string]$_.InstallLocation } }) | ConvertTo-Json -Compress"
	if err := winps.JSON(ctx, script, &data); err != nil {
		return nil
	}
	var out []Program
	for _, a := range data {
		var mf appxManifest
		if b, err := os.ReadFile(filepath.Join(a.Loc, "AppxManifest.xml")); err == nil {
			_ = xml.Unmarshal(b, &mf)
		}
		date := ""
		if fi, err := os.Stat(a.Loc); err == nil {
			date = fi.ModTime().Format("2006-01-02")
		}
		out = append(out, StoreProgram(a.Name, a.Full, a.Family, a.Ver, a.Loc,
			resolveResource(mf.Properties.DisplayName, a.Full, a.Name),
			resolveResource(mf.Properties.PublisherDisplayName, a.Full, a.Name), date))
	}
	return out
}
