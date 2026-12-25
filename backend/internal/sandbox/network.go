package sandbox

import (
	"net"
	"time"
)

// CheckNetwork reports whether this machine can reach the internet. The service refuses to run code when it can: a candidate's program must
// not be able to call out, and that is enforced by the place the service runs, so it is checked rather than assumed.
func CheckNetwork() (reachable bool) {
	for _, addr := range []string{"1.1.1.1:53", "8.8.8.8:53", "9.9.9.9:53"} {
		c, err := net.DialTimeout("tcp", addr, 700*time.Millisecond)
		if err == nil {
			_ = c.Close()
			return true
		}
	}
	return false
}
