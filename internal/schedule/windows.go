//go:build windows

package schedule

import (
	"context"
	"errors"
	"os/exec"
	"strings"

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
// no saved password). PowerShell starts ATLAS with a hidden window so the
// job doesn't pop up a console.
func (winPlatform) set(ctx context.Context, j Job, every, exe string) error {
	action := "powershell.exe -NoProfile -WindowStyle Hidden -Command \"& " + winps.Quote(exe) + " -run " + string(j.Job) + "\""
	if len(action) > 261 {
		return errors.New("ATLAS's folder path is too long for Task Scheduler; move ATLAS to a shorter path")
	}
	args := []string{"/Create", "/F", "/TN", taskName(j), "/TR", action, "/ST", "12:37"}
	switch every {
	case "daily":
		args = append(args, "/SC", "DAILY")
	case "weekly":
		args = append(args, "/SC", "WEEKLY", "/D", "SUN")
	case "monthly":
		args = append(args, "/SC", "MONTHLY", "/D", "1")
	}
	return schtasks(ctx, args...)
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
