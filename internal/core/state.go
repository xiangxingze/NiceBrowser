package core

import "fmt"

var allowedTransitions = map[ProfileStatus][]ProfileStatus{
	StatusStopped:  {StatusStarting, StatusError},
	StatusStarting: {StatusRunning, StatusStopped, StatusError},
	StatusRunning:  {StatusStopping, StatusStopped, StatusError},
	StatusStopping: {StatusStopped, StatusError},
	StatusError:    {StatusStopped, StatusStarting},
}

// CanTransition returns true if moving from current status to next is permitted.
func CanTransition(from, to ProfileStatus) bool {
	if from == to {
		return true
	}
	for _, candidate := range allowedTransitions[from] {
		if candidate == to {
			return true
		}
	}
	return false
}

// ValidateTransition returns an error if the status transition is invalid.
func ValidateTransition(from, to ProfileStatus) error {
	if !CanTransition(from, to) {
		return fmt.Errorf("invalid profile state transition: %s -> %s", from, to)
	}
	return nil
}
