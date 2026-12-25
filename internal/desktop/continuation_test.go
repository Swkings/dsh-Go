package desktop

import (
	"testing"

	"github.com/Swkings/dsh-Go/internal/dsh"
)

func TestContinuationRepeatedProjection(t *testing.T) {
	var state continuationState
	state.replace(&dsh.Continuation{Seq: 5})
	state.replace(&dsh.Continuation{Seq: 5})
	state.retire(5)
	if offer, changed := state.replace(&dsh.Continuation{Seq: 5}); offer != nil || changed {
		t.Fatal("retry for the same turn re-enabled")
	}
	state.replace(&dsh.Continuation{Seq: 9})
	state.retire(5)
	if state.offer == nil || state.offer.Seq != 9 {
		t.Fatal("new retry discarded by a late response")
	}
}
