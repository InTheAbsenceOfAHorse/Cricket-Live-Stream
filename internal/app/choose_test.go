package app

import (
	"testing"
	"time"

	"cricketstream/internal/console"
)

var _ console.Chooser = (*asker)(nil) // the window offers a list, not a typed number

// "Which match is this laptop for?" in the window: a button per option, the answer its
// number; an answer the page couldn't make sense of is the one offered first.
func TestChooseInTheWindow(t *testing.T) {
	a := newAsker()
	for _, c := range []struct {
		text string
		want int
	}{{"0", 0}, {"", 1}, {"7", 1}} {
		done := make(chan int, 1)
		go func() { n, _ := a.Choose("Which match?", []string{"1st XI", "2nd XI"}, 1); done <- n }()
		var q *question
		for deadline := time.Now().Add(2 * time.Second); q == nil && time.Now().Before(deadline); {
			q = a.Current()
			time.Sleep(time.Millisecond)
		}
		if q == nil || q.Kind != "choose" || len(q.Options) != 2 || q.Choice != 1 {
			t.Fatalf("question %+v", q)
		}
		a.Answer(q.ID, answer{Text: c.text})
		if got := <-done; got != c.want {
			t.Errorf("answer %q: %d, want %d", c.text, got, c.want)
		}
	}
}
