package desktop

import (
	"errors"
	"sync"
)

// There is one mouse and one keyboard. Whoever drives them claims them here, so a live session
// and the chat agent's desktop tools can never type over each other.

var inputOwner struct {
	sync.Mutex
	name  string
	count int
}

// ErrInputBusy is returned when another controller has the mouse and keyboard.
var ErrInputBusy = errors.New("the mouse and keyboard are in use by Phoenix Live; stop that session or wait for it to finish")

// ClaimInput takes the input devices. Claims by the same owner nest; the returned release is
// safe to call more than once.
func ClaimInput(owner string) (release func(), err error) {
	inputOwner.Lock()
	defer inputOwner.Unlock()
	if inputOwner.count > 0 && inputOwner.name != owner {
		return nil, ErrInputBusy
	}
	inputOwner.name, inputOwner.count = owner, inputOwner.count+1
	var once sync.Once
	return func() {
		once.Do(func() {
			inputOwner.Lock()
			defer inputOwner.Unlock()
			if inputOwner.count--; inputOwner.count <= 0 {
				inputOwner.name, inputOwner.count = "", 0
			}
		})
	}, nil
}

// InputOwner names the current owner, or "".
func InputOwner() string {
	inputOwner.Lock()
	defer inputOwner.Unlock()
	return inputOwner.name
}
