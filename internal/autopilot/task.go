package autopilot

import (
	"bytes"
	"encoding/xml"
	"strconv"
	"unicode/utf16"

	"github.com/deepakraj1207/atlas/internal/winps"
)

func itoa(n int) string { return strconv.Itoa(n) }

// logonTaskXML is the Task Scheduler task that starts ATLAS's background
// process when you sign in (StellarHub's "Opens with Windows"). It runs as
// you, with no time limit, on battery too, and never twice at once.
// PowerShell starts it with a hidden window so nothing pops up.
func logonTaskXML(exe string) string {
	args := "-NoProfile -NonInteractive -WindowStyle Hidden -Command \"& " + winps.Quote(exe) + " -autopilot\""
	return `<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <RegistrationInfo><Author>ATLAS</Author><Description>` + xmlEsc("Runs your ATLAS scheduled tasks in the background. Steps that change the PC wait for you in ATLAS. Turn it off in ATLAS › Scheduled Tasks › Notifications.") + `</Description></RegistrationInfo>
  <Triggers>
    <LogonTrigger><Enabled>true</Enabled></LogonTrigger>
  </Triggers>
  <Settings>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>
    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
    <ExecutionTimeLimit>PT0S</ExecutionTimeLimit>
    <Enabled>true</Enabled>
  </Settings>
  <Actions Context="Author">
    <Exec>
      <Command>powershell.exe</Command>
      <Arguments>` + xmlEsc(args) + `</Arguments>
    </Exec>
  </Actions>
</Task>
`
}

func xmlEsc(s string) string {
	var b bytes.Buffer
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}

// utf16File is how schtasks /XML wants the file: UTF-16 LE with a BOM.
func utf16File(s string) []byte {
	u := utf16.Encode([]rune(s))
	out := make([]byte, 2, 2+2*len(u))
	out[0], out[1] = 0xFF, 0xFE
	for _, c := range u {
		out = append(out, byte(c), byte(c>>8))
	}
	return out
}

// serviceUnit is the systemd user service that starts the background
// process when you sign in (Linux).
func serviceUnit(exe string) string {
	return "[Unit]\nDescription=ATLAS scheduled tasks (steps that change the PC wait for you in ATLAS)\n\n" +
		"[Service]\nExecStart=" + strconv.Quote(exe) + " -autopilot\nRestart=on-failure\nRestartSec=30\n\n" +
		"[Install]\nWantedBy=default.target\n"
}
