package applications

import "testing"

func TestCampaignReportRange(t *testing.T) {
	from, end, err := campaignReportRange("2026-12-20", "2026-12-21")
	if err != nil || from.UTC().Format("2006-01-02T15:04:05Z") != "2026-12-19T17:00:00Z" ||
		end.UTC().Format("2006-01-02T15:04:05Z") != "2026-12-21T17:00:00Z" {
		t.Fatalf("unexpected Jakarta range %v to %v, error %v", from, end, err)
	}
	for _, test := range []struct{ start, end string }{
		{"", "2026-12-21"}, {"2026-02-30", "2026-12-21"}, {"2026-12-21", "2026-12-20"},
		{"2026-01-01", "2027-01-02"},
	} {
		if _, _, err := campaignReportRange(test.start, test.end); err != errCampaignReportDates {
			t.Errorf("expected invalid date range %q to %q, got %v", test.start, test.end, err)
		}
	}
	if _, _, err := campaignReportRange("2026-01-01", "2027-01-01"); err != nil {
		t.Fatalf("366 inclusive days should be accepted: %v", err)
	}
}
