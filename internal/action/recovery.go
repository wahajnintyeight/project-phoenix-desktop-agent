package action

// Stall notices when the same action keeps producing nothing.
type Stall struct {
	recent []string // signatures of actions that changed nothing, newest last
}

// Verdict is what to do after an action.
type Verdict int

const (
	Progressing Verdict = iota
	Reassess            // stop repeating: look again and try another way
	GiveUp              // still stuck: ask the user
)

// Record adds an outcome. An action that visibly changed something clears the history.
func (s *Stall) Record(signature string, changed bool) Verdict {
	if changed {
		s.recent = s.recent[:0]
		return Progressing
	}
	s.recent = append(s.recent, signature)
	if len(s.recent) > 12 {
		s.recent = s.recent[1:]
	}
	same := 0
	for _, r := range s.recent {
		if r == signature {
			same++
		}
	}
	switch {
	case same >= 5 || len(s.recent) >= 10:
		return GiveUp
	case same >= 3 || len(s.recent) == 6:
		return Reassess
	}
	return Progressing
}

// Reset forgets the history, for a new instruction or after the user helped.
func (s *Stall) Reset() { s.recent = s.recent[:0] }
