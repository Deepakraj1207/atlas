//go:build windows

package updater

import (
	"context"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/winps"
)

// NewWindows is Windows Update, Defender, the pause and the Store setting.
func NewWindows() Windows { return winSys{} }

type winSys struct{}

func (winSys) Admin() bool { return windows.GetCurrentProcessToken().IsElevated() }

func (winSys) Scan(ctx context.Context) (core.WinScan, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	out, err := winps.Run(ctx, WUScript)
	if err != nil && len(out) == 0 {
		return core.WinScan{}, err
	}
	w, err := ParseWU(string(out))
	w.Admin = winSys{}.Admin()
	return w, err
}

func (winSys) Install(ctx context.Context, uid string, report func(core.UpdProgress)) core.UpdResult {
	r := core.UpdResult{St: "fail", Msg: "Windows Update didn't respond."}
	script := strings.Replace(WUInstallScript, "%s", winps.Quote(uid), 1)
	ctx, cancel := context.WithTimeout(ctx, 2*time.Hour)
	defer cancel()
	_, _, err := execStream(ctx, func(s string) {
		switch {
		case strings.HasPrefix(s, "PHASE|down"):
			report(core.UpdProgress{St: "down", P: .5})
		case strings.HasPrefix(s, "PHASE|inst"):
			report(core.UpdProgress{St: "inst", P: 1})
		case strings.HasPrefix(s, "RESULT|"):
			ParseWUInstall(s, &r)
		}
	}, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", script)
	if ctx.Err() != nil {
		return core.UpdResult{St: "cancel", Msg: "Cancelled"}
	}
	if err != nil && r.St != "done" {
		r.Msg = core.Sentence(err.Error())
	}
	return r
}

func (winSys) Defender(ctx context.Context) core.UpdResult {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Minute)
	defer cancel()
	code, out, _ := execStream(ctx, nil, "powershell.exe", "-NoProfile", "-Command", "Update-MpSignature -ErrorAction Stop; 'ok'")
	if ctx.Err() != nil {
		return core.UpdResult{St: "cancel", Msg: "Cancelled"}
	}
	// The 'ok' line, not "ok" anywhere: PowerShell's error text has it too.
	for _, l := range strings.Split(out, "\n") {
		if code == 0 && strings.TrimSpace(l) == "ok" {
			return core.UpdResult{St: "done"}
		}
	}
	return core.UpdResult{St: "fail", Msg: "Defender isn't active or couldn't be updated."}
}

const pausePath = `SOFTWARE\Microsoft\WindowsUpdate\UX\Settings`

var pauseKeys = []string{"PauseFeatureUpdatesStartTime", "PauseFeatureUpdatesEndTime", "PauseQualityUpdatesStartTime",
	"PauseQualityUpdatesEndTime", "PauseUpdatesStartTime", "PauseUpdatesExpiryTime"}

// SetPause writes the same values Settings writes.
func (winSys) SetPause(_ context.Context, weeks int) (time.Time, error) {
	k, _, err := registry.CreateKey(registry.LOCAL_MACHINE, pausePath, registry.SET_VALUE|registry.WOW64_64KEY)
	if err != nil {
		return time.Time{}, err
	}
	defer k.Close()
	if weeks <= 0 {
		for _, n := range pauseKeys {
			_ = k.DeleteValue(n)
		}
		return time.Time{}, nil
	}
	now := time.Now().UTC()
	end := now.Add(time.Duration(weeks) * 7 * 24 * time.Hour)
	f := func(t time.Time) string { return t.Format("2006-01-02T15:04:05Z") }
	for _, n := range pauseKeys {
		v := f(end)
		if strings.HasSuffix(n, "StartTime") {
			v = f(now)
		}
		if err := k.SetStringValue(n, v); err != nil {
			return time.Time{}, err
		}
	}
	return end, nil
}

const storePolicy = `SOFTWARE\Policies\Microsoft\WindowsStore`

// StoreAuto: the AutoDownload policy, 2 is off, 4 or none is on.
func (winSys) StoreAuto(context.Context) (core.StoreAuto, error) {
	k, err := registry.OpenKey(registry.LOCAL_MACHINE, storePolicy, registry.QUERY_VALUE)
	if err != nil {
		return core.StoreAuto{On: true}, nil
	}
	defer k.Close()
	v, _, err := k.GetIntegerValue("AutoDownload")
	if err != nil {
		return core.StoreAuto{On: true}, nil
	}
	return core.StoreAuto{On: v != 2, Policy: true}, nil
}

func (w winSys) SetStoreAuto(ctx context.Context, on bool) (core.StoreAuto, error) {
	k, _, err := registry.CreateKey(registry.LOCAL_MACHINE, storePolicy, registry.SET_VALUE)
	if err != nil {
		return core.StoreAuto{}, err
	}
	if on {
		_ = k.DeleteValue("AutoDownload")
	} else {
		err = k.SetDWordValue("AutoDownload", 2)
	}
	k.Close()
	if err != nil {
		return core.StoreAuto{}, err
	}
	return w.StoreAuto(ctx)
}

const webview2Client = `Microsoft\EdgeUpdate\Clients\{F3017226-FE2A-4295-8BDF-00C3A9A7E4C5}`

func (winSys) WebView2() string {
	for _, p := range []struct {
		root registry.Key
		path string
	}{{registry.LOCAL_MACHINE, `SOFTWARE\WOW6432Node\` + webview2Client}, {registry.CURRENT_USER, `Software\` + webview2Client}} {
		k, err := registry.OpenKey(p.root, p.path, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		v, _, err := k.GetStringValue("pv")
		k.Close()
		if err == nil && v != "" && v != "0.0.0.0" {
			return v
		}
	}
	return ""
}
