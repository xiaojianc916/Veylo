package core

import "encoding/json"

// LatestVersion is the payload version this build writes and understands for an
// event type. Every type is version 1 today; a future change bumps the entry
// here and adds a case to Upcast.
func LatestVersion(t SessionEventType) uint16 {
	switch t {
	case TypeSessionCreated, TypeSessionForked, TypeSessionModel, TypeSessionMode,
		TypeTurnStarted, TypeTurnEnded,
		TypeMessageUser, TypeMessageAssistant, TypeMessageReminder,
		TypeToolDecided, TypeToolStarted, TypeToolFinished,
		TypeInteractionRequested, TypeInteractionResolved,
		TypeCompactBoundary, TypeCompactMicro,
		TypeToolsActivated,
		TypeChangeRecorded, TypeChangeRestored,
		TypeSubagentSpawned, TypeSubagentFinished, TypeSubagentReport,
		TypeRecoveryApplied:
		return 1
	}
	return 0
}

// Known reports whether this build understands an event type. An unknown type
// comes from a newer build and is skipped with a warning; the log itself is
// never rewritten.
func Known(t SessionEventType) bool { return LatestVersion(t) > 0 }

// Upcast brings an old payload to the current shape. Version 1 is current, so
// it passes through unchanged. A payload newer than this build cannot be
// interpreted and is reported as not ok rather than guessed at.
func Upcast(t SessionEventType, v uint16, raw json.RawMessage) (json.RawMessage, bool) {
	latest := LatestVersion(t)
	if latest == 0 {
		return nil, false
	}
	if v == 0 {
		v = 1
	}
	if v > latest {
		return nil, false
	}
	// No old versions exist yet; the switch is where a v1→v2 migration would
	// live, and adding one never rewrites the stored bytes.
	return raw, true
}
