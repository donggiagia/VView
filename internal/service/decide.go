package service

import "time"

// Mode is what the agent does.
type Mode int

const (
	// Off: not on the network at all.
	Off Mode = iota
	// Side: under the service's own ID, for the person who already controls
	// the owner's VView.
	Side
	// Main: under the machine's usual ID, because no VView is running that
	// could be. This is how the sign-in screen is reached after a restart.
	Main
)

// Who is signed in at the machine's own screen.
type user int

const (
	nobody user = iota
	owner
	other
)

// handOver is how long someone who just signed in remotely keeps the picture
// while the owner's VView starts.
const handOver = 90 * time.Second

type situation struct {
	known    bool // the owner's VView has been here before
	quit     bool // and was closed on purpose
	attached bool // it is running
	active   bool // and being controlled
	user     user
	since    time.Duration // since they signed in
	inUse    bool          // the agent is being controlled as Main
}

func decide(s situation) Mode {
	switch {
	case !s.known || s.quit || s.user == other:
		return Off
	case s.attached && s.active:
		return Side
	case s.attached:
		return Off
	case s.user == nobody, s.inUse && s.since < handOver:
		return Main
	}
	return Off
}
