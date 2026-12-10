// Temporary aliases while code moves to model/ and lib/ (MES-2); removed with internal/.
package plc

import (
	"github.com/ptapayan9/dataset/lib/errorhandler"
	"github.com/ptapayan9/dataset/model"
)

type (
	EventType   = model.EventType
	Registry    = model.Registry
	Customer    = model.Customer
	Event       = model.Event
	OrderState  = model.OrderState
	CycleStatus = model.CycleStatus
	Window      = model.Window
	Fault       = model.Fault
	Code        = errorhandler.Code
	Error       = errorhandler.Error
)

const (
	TypeJobCreated             = model.TypeJobCreated
	TypeToolReady              = model.TypeToolReady
	TypeJobStarted             = model.TypeJobStarted
	TypeCycleStart             = model.TypeCycleStart
	TypeCycleCompleted         = model.TypeCycleCompleted
	TypeInspectionPassed       = model.TypeInspectionPassed
	TypeInspectionFailed       = model.TypeInspectionFailed
	TypeJobBlocked             = model.TypeJobBlocked
	TypeJobUnblocked           = model.TypeJobUnblocked
	TypeJobHold                = model.TypeJobHold
	TypeJobCompleted           = model.TypeJobCompleted
	TypeShiftHandoff           = model.TypeShiftHandoff
	TypeMaintenancePing        = model.TypeMaintenancePing
	TypeSensorGlitch           = model.TypeSensorGlitch
	TypeMaterialLotScan        = model.TypeMaterialLotScan
	StateWIP                   = model.StateWIP
	StateCompleted             = model.StateCompleted
	StateScrap                 = model.StateScrap
	StateHoldNC                = model.StateHoldNC
	CycleOpen                  = model.CycleOpen
	CycleMissingStart          = model.CycleMissingStart
	CyclePassed                = model.CyclePassed
	CycleFailed                = model.CycleFailed
	UnknownMachine             = model.UnknownMachine
	MaxIDLength                = model.MaxIDLength
	CodeMalformedJSON          = errorhandler.CodeMalformedJSON
	CodeMissingField           = errorhandler.CodeMissingField
	CodeInvalidType            = errorhandler.CodeInvalidType
	CodeNegativeQuantity       = errorhandler.CodeNegativeQuantity
	CodeInvalidTimestamp       = errorhandler.CodeInvalidTimestamp
	CodeUnknownEventType       = errorhandler.CodeUnknownEventType
	CodeDuplicateConflict      = errorhandler.CodeDuplicateConflict
	CodeInvalidValue           = errorhandler.CodeInvalidValue
	CodeMachineIDMissing       = errorhandler.CodeMachineIDMissing
	CodePartMismatch           = errorhandler.CodePartMismatch
	CodeCustomerMismatch       = errorhandler.CodeCustomerMismatch
	CodeCycleTimeMismatch      = errorhandler.CodeCycleTimeMismatch
	CodeBodyTooLarge           = errorhandler.CodeBodyTooLarge
	CodeUnsupportedContentType = errorhandler.CodeUnsupportedContentType
	CodeInvalidQuery           = errorhandler.CodeInvalidQuery
	CodeNotFound               = errorhandler.CodeNotFound
	CodeDBUnavailable          = errorhandler.CodeDBUnavailable
)
