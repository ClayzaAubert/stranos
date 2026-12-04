package releases

import (
	"testing"

	"github.com/stranos/stranos/internal/store"
)

func TestCanTransition(t *testing.T) {
	cases := []struct {
		from, to string
		want     bool
	}{
		{Queued, Building, true},
		{Queued, Canceled, true},
		{Queued, Failed, true},
		{Queued, Ready, false},
		{Building, Uploading, true},
		{Building, Canceled, true},
		{Building, Failed, true},
		{Building, Ready, false},
		{Uploading, Ready, true},
		{Uploading, Deploying, true},
		{Uploading, Failed, true},
		{Uploading, Canceled, false},
		{Ready, Deploying, true},
		{Ready, Failed, false},
		{Deploying, Ready, true},
		{Deploying, Failed, true},
		{Deploying, Deploying, false},
		{Failed, Deploying, true},
		{Failed, Ready, false},
		{Canceled, Building, false},
		{Canceled, Deploying, false},
		{Ready, Ready, false},
	}
	for _, tc := range cases {
		if got := CanTransition(tc.from, tc.to); got != tc.want {
			t.Errorf("CanTransition(%s, %s) = %v, want %v", tc.from, tc.to, got, tc.want)
		}
	}
}

func TestPromotable(t *testing.T) {
	live := "01ABC"
	deployFail := StageDeploy
	buildFail := StageBuild
	cases := []struct {
		name   string
		rel    *store.Release
		wantOK bool
	}{
		{"missing", nil, false},
		{"ready", &store.Release{ID: "01A", Status: Ready}, true},
		{"ready already live", &store.Release{ID: live, Status: Ready}, false},
		{"deploy failure retry", &store.Release{ID: "01A", Status: Failed, FailureStage: &deployFail}, true},
		{"build failure", &store.Release{ID: "01A", Status: Failed, FailureStage: &buildFail}, false},
		{"building", &store.Release{ID: "01A", Status: Building}, false},
		{"canceled", &store.Release{ID: "01A", Status: Canceled}, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			liveID := &live
			if tc.name != "ready already live" {
				liveID = nil
			}
			err := Promotable(tc.rel, liveID)
			if (err == nil) != tc.wantOK {
				t.Fatalf("err = %v, wantOK = %v", err, tc.wantOK)
			}
		})
	}
}

func TestPromotablePurged(t *testing.T) {
	rel := &store.Release{ID: "01A", Status: Ready}
	if err := Promotable(rel, nil); err != nil {
		t.Fatalf("unexpected: %v", err)
	}
}
