package nav

import "testing"

func TestSectionOrderAndTitles(t *testing.T) {
	want := []string{
		"Home", "Live Monitor", "Driver Updater", "Program Remover", "Program Updater",
		"App Hangar", "Storage Checker", "Super Optimizer", "Privacy & Security",
		"Benchmark Testing", "Device Tester", "Scheduled Tasks", "AI Tools", "Settings",
	}
	all := All()
	if len(all) != len(want) {
		t.Fatalf("got %d sections, want %d", len(all), len(want))
	}
	for i, s := range all {
		if s.Title() != want[i] {
			t.Errorf("section %d title = %q, want %q", i, s.Title(), want[i])
		}
		want := string(rune('1' + i))
		switch s {
		case BenchmarkTesting:
			want = "0"
		case DeviceTester:
			want = "-"
		case ScheduledTasks:
			want = "="
		case AITools:
			want = "."
		case Settings:
			want = ","
		}
		if s.Shortcut() != want {
			t.Errorf("section %d shortcut = %q", i, s.Shortcut())
		}
		if s.Info().Summary == "" {
			t.Errorf("section %q has no summary", s.Title())
		}
	}
}

func TestComingSoonSectionsHavePlanAndPhase(t *testing.T) {
	for _, s := range All() {
		info := s.Info()
		switch info.Availability {
		case Available:
			switch s {
			case Home, LiveMonitor, DriverUpdater, ProgramRemover, ProgramUpdater, AppHangar, StorageChecker,
				SuperOptimizer, PrivacySecurity, BenchmarkTesting, DeviceTester, ScheduledTasks, AITools, Settings:
			default:
				t.Errorf("%q marked Available but is not built yet", s.Title())
			}
		case ComingSoon:
			if len(info.Plan) == 0 || info.Phase < 6 {
				t.Errorf("%q is ComingSoon but lacks a plan or phase: %+v", s.Title(), info)
			}
		}
	}
}

func TestNextPrevWrap(t *testing.T) {
	st := NewState()
	if st.Current() != Home {
		t.Fatal("should start at Home")
	}
	st.Prev()
	if st.Current() != Settings {
		t.Errorf("Prev from Home = %v, want Settings", st.Current())
	}
	st.Next()
	if st.Current() != Home {
		t.Errorf("Next from Settings = %v, want Home", st.Current())
	}
	for i := 0; i < Count(); i++ {
		st.Next()
	}
	if st.Current() != Home {
		t.Errorf("full cycle should return to Home, got %v", st.Current())
	}
}

func TestGoAndShortcut(t *testing.T) {
	st := NewState()
	for key, want := range map[string]Section{"3": DriverUpdater, "9": PrivacySecurity, "0": BenchmarkTesting,
		"-": DeviceTester, "=": ScheduledTasks, ".": AITools, ",": Settings} {
		if !st.GoShortcut(key) || st.Current() != want {
			t.Errorf("shortcut %s should open %v, got %v", key, want.Title(), st.Current().Title())
		}
	}
	st.GoShortcut("3")
	if st.GoShortcut("x") || st.GoShortcut("12") {
		t.Error("invalid shortcuts must be rejected")
	}
	if st.Current() != DriverUpdater {
		t.Error("rejected shortcut must not move")
	}
	if st.Go(Section(42)) {
		t.Error("invalid section must be rejected")
	}
	if !st.Go(Settings) || st.Current() != Settings {
		t.Error("Go(Settings) failed")
	}
	if Section(-1).Valid() || Section(99).Valid() {
		t.Error("out-of-range sections must be invalid")
	}
	if Section(99).Shortcut() != "" {
		t.Error("invalid section must have no shortcut")
	}
}
