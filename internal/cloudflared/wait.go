package cloudflared

import "time"

var waitAWhile = func() { time.Sleep(500 * time.Millisecond) }
