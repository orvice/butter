package memory

import "time"

// AgeDeletions makes the recorded deletions older.
func (s *Store) AgeDeletions(by time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, deletions := range s.deletions {
		for i := range deletions {
			deletions[i] = deletions[i].Add(-by)
		}
	}
}
