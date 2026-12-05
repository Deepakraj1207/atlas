//go:build windows

package schedule

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"strings"
	"time"

	"github.com/deepakraj1207/atlas/internal/core"
	"github.com/deepakraj1207/atlas/internal/winps"
)

type winPlatform struct{}

func newPlatform() platform { return winPlatform{} }

func (winPlatform) supported() (bool, string) { return true, "" }

func taskName(j Job) string { return `ATLAS\` + string(j.Job) }

const listScript = `ConvertTo-Json -Compress -InputObject @(Get-ScheduledTask -TaskPath '\ATLAS\' -ErrorAction SilentlyContinue|%{$i=$_|Get-ScheduledTaskInfo;@{n=$_.TaskName;next=$(if($i.NextRunTime){$i.NextRunTime.ToString('yyyy-MM-dd HH:mm')}else{''});last=$(if($i.LastRunTime -and $i.LastRunTime.Year -gt 2000){$i.LastRunTime.ToString('yyyy-MM-dd HH:mm')}else{''})}})`

func (winPlatform) list(ctx context.Context) (map[core.ScheduleJob]taskInfo, error) {
	var raw []struct{ N, Next, Last string }
	if err := winps.JSON(ctx, listScript, &raw); err != nil {
		return nil, err
	}
	out := map[core.ScheduleJob]taskInfo{}
	for _, r := range raw {
		out[core.ScheduleJob(r.N)] = taskInfo{exists: true, next: r.Next, last: r.Last, where: `Task Scheduler › ATLAS › ` + r.N}
	}
	return out, nil
}

// set creates the task for the signed-in user (no administrator rights,
// no saved password) from an XML description; see taskXML for why.
// PowerShell starts ATLAS with a hidden window so the job doesn't pop up
// a console.
func (winPlatform) set(ctx context.Context, j Job, every, exe string) error {
	f, err := os.CreateTemp("", "atlas-task-*.xml")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(utf16File(taskXML(j, every, exe, time.Now())))
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return schtasks(ctx, "/Create", "/F", "/TN", taskName(j), "/XML", f.Name())
}

func (winPlatform) remove(ctx context.Context, j Job) error {
	err := schtasks(ctx, "/Delete", "/F", "/TN", taskName(j))
	if err != nil && strings.Contains(strings.ToLower(err.Error()), "cannot find") {
		return nil
	}
	return err
}

func schtasks(ctx context.Context, args ...string) error {
	out, err := exec.CommandContext(ctx, "schtasks.exe", args...).CombinedOutput()
	if err != nil {
		msg := strings.TrimSpace(string(out))
		if msg == "" {
			msg = err.Error()
		}
		return errors.New(strings.TrimPrefix(msg, "ERROR: "))
	}
	return nil
}

// schtasksQuery shows ATLAS's tidy task in full (tests).
func schtasksQuery(ctx context.Context) (string, error) {
	out, err := exec.CommandContext(ctx, "schtasks.exe", "/Query", "/TN", `ATLAS\tidy`, "/V", "/FO", "LIST").CombinedOutput()
	return string(out), err
}
