package schedule

import (
	"bytes"
	"encoding/xml"
	"time"
	"unicode/utf16"

	"github.com/deepakraj1207/atlas/internal/winps"
)

// taskXML describes a Task Scheduler task. ATLAS creates tasks from XML
// rather than with schtasks /TR because /TR turns every ' into ", which
// breaks a path such as C:\Users\O'Brien\…, and caps the command at 261
// characters. Here the program and its arguments are separate fields that
// Task Scheduler passes on unchanged.
//
// The task runs as the signed-in user, starts late if the computer was off
// at the time (like Persistent=true on Linux), runs on battery, and is
// stopped after an hour.
func taskXML(job Job, every, exe string, now time.Time) string {
	args := "-NoProfile -NonInteractive -WindowStyle Hidden -Command \"& " + winps.Quote(exe) + " -run " + string(job.Job) + "\""
	var schedule string
	switch every {
	case "daily":
		schedule = `<ScheduleByDay><DaysInterval>1</DaysInterval></ScheduleByDay>`
	case "monthly":
		schedule = `<ScheduleByMonth><DaysOfMonth><Day>1</Day></DaysOfMonth><Months>` +
			`<January/><February/><March/><April/><May/><June/><July/><August/><September/><October/><November/><December/>` +
			`</Months></ScheduleByMonth>`
	default: // weekly
		schedule = `<ScheduleByWeek><DaysOfWeek><Sunday/></DaysOfWeek><WeeksInterval>1</WeeksInterval></ScheduleByWeek>`
	}
	start := time.Date(now.Year(), now.Month(), now.Day(), 12, 37, 0, 0, time.Local).Format("2006-01-02T15:04:05")
	return `<?xml version="1.0" encoding="UTF-16"?>
<Task version="1.2" xmlns="http://schemas.microsoft.com/windows/2004/02/mit/task">
  <RegistrationInfo><Author>ATLAS</Author><Description>` + esc(job.Title+". Made by ATLAS; it only reads and records. Change or remove it in ATLAS › System › Schedule.") + `</Description></RegistrationInfo>
  <Triggers>
    <CalendarTrigger>
      <StartBoundary>` + start + `</StartBoundary>
      <Enabled>true</Enabled>
      ` + schedule + `
    </CalendarTrigger>
  </Triggers>
  <Settings>
    <MultipleInstancesPolicy>IgnoreNew</MultipleInstancesPolicy>
    <DisallowStartIfOnBatteries>false</DisallowStartIfOnBatteries>
    <StopIfGoingOnBatteries>false</StopIfGoingOnBatteries>
    <StartWhenAvailable>true</StartWhenAvailable>
    <ExecutionTimeLimit>PT1H</ExecutionTimeLimit>
    <Enabled>true</Enabled>
  </Settings>
  <Actions Context="Author">
    <Exec>
      <Command>powershell.exe</Command>
      <Arguments>` + esc(args) + `</Arguments>
    </Exec>
  </Actions>
</Task>
`
}

func esc(s string) string {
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
