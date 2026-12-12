package session

import (
	"context"
	"encoding/json"
	"fmt"
	"testing"
	"time"

	"veylo/internal/agent/core"
	agentstore "veylo/internal/agent/store"
)

// BenchmarkSessionOpen replays a log into a new actor. V6 asks for the open
// cost on a large session; this is the harness, not a recorded result.
func BenchmarkSessionOpen(b *testing.B) {
	log := agentstore.NewMemory()
	sid := core.NewSessionID()
	at := time.Now()
	var events []core.SessionEvent
	for i := 0; i < 1000; i++ {
		msg := core.Message{
			ID:   fmt.Sprintf("m%d", i),
			Role: core.RoleUser,
			Parts: []core.Part{{
				Kind: core.PartText, Text: "message " + fmt.Sprint(i),
			}},
		}
		payload, _ := json.Marshal(core.MessageData{Message: msg})
		events = append(events, core.SessionEvent{
			Session: sid, Seq: uint64(i + 1), Type: core.TypeMessageUser,
			At: at, Payload: payload,
		})
	}
	if err := log.Append(context.Background(), sid, core.Chain(events)); err != nil {
		b.Fatal(err)
	}
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		actor, err := NewActor(context.Background(), ActorDeps{Log: log}, sid)
		if err != nil {
			b.Fatal(err)
		}
		actor.Close()
	}
}

// BenchmarkEventAppend measures one durable append through the actor.
func BenchmarkEventAppend(b *testing.B) {
	log := agentstore.NewMemory()
	actor, err := NewActor(context.Background(), ActorDeps{Log: log}, core.NewSessionID())
	if err != nil {
		b.Fatal(err)
	}
	defer actor.Close()
	payload, _ := json.Marshal(core.MessageData{Message: core.Message{
		Role: core.RoleUser, Parts: []core.Part{{Kind: core.PartText, Text: "hi"}},
	}})
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		if err := actor.Append(context.Background(), core.SessionEvent{
			Type: core.TypeMessageUser, Payload: payload,
		}); err != nil {
			b.Fatal(err)
		}
	}
}
