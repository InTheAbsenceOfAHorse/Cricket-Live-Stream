package server

// The highlight cards wait for "replay_done": every replay the overlay asked for has
// finished. Two close together finish as one, and an unread one from before a new replay
// is dropped, or the cards would come up over the new one.

import "testing"

func TestReplayDoneWhenTheLastReplayFinishes(t *testing.T) {
	replaysInFlight.Store(0)
	popCommands()
	t.Cleanup(func() { replaysInFlight.Store(0); popCommands() })

	replayAsked()
	replayAsked()
	replayFinished()
	if popCommands()["replay_done"] == true {
		t.Fatal("replay_done while a second replay is still on")
	}
	replayFinished()
	if popCommands()["replay_done"] != true {
		t.Fatal("no replay_done once both replays finished")
	}

	// Finished but not yet read when the next replay is asked for: not this one's.
	replayAsked()
	replayFinished()
	replayAsked()
	if popCommands()["replay_done"] == true {
		t.Fatal("an older replay's replay_done was left for the new one")
	}
	replayFinished()
	if popCommands()["replay_done"] != true {
		t.Fatal("no replay_done for the new replay")
	}
}
