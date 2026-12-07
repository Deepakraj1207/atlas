package core

// The weekly report is StellarHub's (engine/weekly.py, GPL-3.0): once a
// week, a short summary of what ATLAS did and how the PC's health is
// trending, with one useful tip.

// WeeklyLine is one line of a report. K is "freed" (GB), "upd" (Apps and
// Drv), "rm", "fixed" or "runs" (N).
type WeeklyLine struct {
	K    string  `json:"k"`
	GB   float64 `json:"gb,omitempty"`
	N    int     `json:"n,omitempty"`
	Apps int     `json:"apps,omitempty"`
	Drv  int     `json:"drv,omitempty"`
}

// WeeklyHealth is Health over time's line for the week: Level is ok, info,
// warn or bad; Text its own words (may be empty).
type WeeklyHealth struct {
	Level string `json:"level"`
	Text  string `json:"text,omitempty"`
}

// WeeklyTip is the report's one tip. K is alert, updates (N), junk (GB),
// restore, boot or routines. An alert carries Health over time's alert.
type WeeklyTip struct {
	K     string  `json:"k"`
	N     int     `json:"n,omitempty"`
	GB    float64 `json:"gb,omitempty"`
	ID    string  `json:"id,omitempty"`
	Level string  `json:"level,omitempty"`
	Text  string  `json:"text,omitempty"`
}

// WeeklyReport is one week's report. ID is the ISO week ("2026-W48");
// From and To are dates (YYYY-MM-DD); At is when it was made (epoch s).
type WeeklyReport struct {
	ID     string        `json:"id"`
	From   string        `json:"from"`
	To     string        `json:"to"`
	At     int64         `json:"at"`
	Lines  []WeeklyLine  `json:"lines"`
	Health *WeeklyHealth `json:"health"`
	Tip    *WeeklyTip    `json:"tip"`
	Seen   bool          `json:"seen"`
}

// WeeklyService reads the reports. The reports are made by the Scheduled
// Tasks loop.
type WeeklyService interface {
	// Latest is the last report.
	Latest() (WeeklyReport, bool)
	// Dismiss marks it seen (its sheet was closed).
	Dismiss(id string) bool
}

// WeekCounts is what the routines did in a week (StellarHub's
// autopilot.week_counts): runs, GB freed, programs updated and, of those,
// drivers, and runs that failed.
type WeekCounts struct {
	Runs, Upd, Drv, Bad int
	GB                  float64
}
