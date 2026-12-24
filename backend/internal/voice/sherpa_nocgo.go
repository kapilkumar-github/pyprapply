//go:build !cgo

package voice

import "errors"

type SherpaConfig struct {
	ModelsDir, Provider, Whisper string
	Speaker, Threads             int
}

// NewSherpa needs cgo: the speech engines are C libraries.
func NewSherpa(SherpaConfig) (Engines, error) {
	return Engines{}, errors.New("the speech engines need cgo: build with CGO_ENABLED=1")
}
