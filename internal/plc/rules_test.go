package plc

import (
	"testing"
	"time"
)

func TestNextState(t *testing.T) {
	tests := []struct {
		typ    EventType
		meta   map[string]any
		want   OrderState
		wantOK bool
	}{
		{TypeJobCreated, nil, StateWIP, true},
		{TypeToolReady, nil, StateWIP, true},
		{TypeJobStarted, nil, StateWIP, true},
		{TypeJobUnblocked, nil, StateWIP, true},
		{TypeJobBlocked, nil, StateHoldNC, true},
		{TypeJobHold, nil, StateHoldNC, true},
		{TypeJobCompleted, map[string]any{"good_quantity": 5.0, "scrap_quantity": 1.0}, StateCompleted, true},
		{TypeJobCompleted, map[string]any{"good_quantity": 0.0, "scrap_quantity": 9.0}, StateScrap, true},
		{TypeJobCompleted, nil, StateCompleted, true},
		{TypeCycleStart, nil, "", false},
		{TypeCycleCompleted, nil, "", false},
		{TypeInspectionPassed, nil, "", false},
		{TypeInspectionFailed, nil, "", false},
		{TypeShiftHandoff, nil, "", false},
		{TypeMaintenancePing, nil, "", false},
		{TypeSensorGlitch, nil, "", false},
		{TypeMaterialLotScan, nil, "", false},
	}
	for _, tt := range tests {
		got, ok := NextState(Event{Type: tt.typ, Metadata: tt.meta})
		if got != tt.want || ok != tt.wantOK {
			t.Errorf("NextState(%s, %v) = %q,%v want %q,%v", tt.typ, tt.meta, got, ok, tt.want, tt.wantOK)
		}
	}
}

func TestEvaluateCycle(t *testing.T) {
	w := Window{Min: 5 * time.Minute, Max: 15 * time.Minute}
	t0 := time.Date(2026, 7, 3, 12, 0, 0, 0, time.UTC)
	at := func(sec int) *time.Time { v := t0.Add(time.Duration(sec) * time.Second); return &v }
	tests := []struct {
		name       string
		start, end *time.Time
		want       CycleStatus
		wantDev    int
	}{
		{"start_only", at(0), nil, CycleOpen, 0},
		{"end_only", nil, at(0), CycleMissingStart, 0},
		{"min_edge", at(0), at(300), CyclePassed, 0},
		{"max_edge", at(0), at(900), CyclePassed, 0},
		{"too_short", at(0), at(299), CycleFailed, 1},
		{"too_long", at(0), at(1694), CycleFailed, 794},
	}
	for _, tt := range tests {
		got, dev := EvaluateCycle(tt.start, tt.end, w)
		if got != tt.want || dev != tt.wantDev {
			t.Errorf("%s: got %s,%d want %s,%d", tt.name, got, dev, tt.want, tt.wantDev)
		}
	}
}
