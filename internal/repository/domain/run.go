package domain

import "github.com/google/uuid"

func ValidateSelection(ids []uuid.UUID) error {
	if len(ids) == 0 || len(ids) > 100 {
		return ErrInvalidInput
	}
	seen := make(map[uuid.UUID]bool, len(ids))
	for _, id := range ids {
		if id == uuid.Nil || seen[id] {
			return ErrInvalidInput
		}
		seen[id] = true
	}
	return nil
}

func ValidateSnapshot(id uuid.UUID, version int32, deleted bool) error {
	if id == uuid.Nil || version < 1 || deleted {
		return ErrInvalidInput
	}
	return nil
}

func InitialRunState(mode string, plan, environment *uuid.UUID, ids []uuid.UUID) (string, error) {
	if plan != nil && (ids != nil || *plan == uuid.Nil) {
		return "", ErrInvalidInput
	}
	if plan == nil && ValidateSelection(ids) != nil {
		return "", ErrInvalidInput
	}
	if mode == "express" && plan == nil && environment == nil {
		return "active", nil
	}
	if mode == "configured" && (environment == nil || *environment != uuid.Nil) {
		return "planned", nil
	}
	return "", ErrInvalidInput
}

func CanTransition(from, to string) bool {
	switch from {
	case "planned":
		return to == "active" || to == "aborted"
	case "active":
		return to == "paused" || to == "completed" || to == "aborted"
	case "paused":
		return to == "active" || to == "aborted"
	default:
		return false
	}
}

func CanAssign(state string, id *uuid.UUID, eligible bool) bool {
	open := state == "planned" || state == "active" || state == "paused"
	return open && (id == nil || (*id != uuid.Nil && eligible))
}
