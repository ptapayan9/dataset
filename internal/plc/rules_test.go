package plc

import (
	"testing"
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
