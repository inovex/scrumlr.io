package boards

import (
	"context"
	"sync"

	"scrumlr.io/server/instancesettings"
)

// staticSettings is a test double for instancesettings.Reader whose values can be changed between calls.
type staticSettings struct {
	mu        sync.Mutex
	effective instancesettings.Effective
}

func newStaticSettings(effective instancesettings.Effective) *staticSettings {
	return &staticSettings{effective: effective}
}

func (s *staticSettings) Current(_ context.Context) instancesettings.Effective {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.effective
}

func (s *staticSettings) update(change func(e *instancesettings.Effective)) {
	s.mu.Lock()
	defer s.mu.Unlock()
	change(&s.effective)
}
