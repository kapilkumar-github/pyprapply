//go:build !cgo

package main

import "errors"

// The speech engines are C libraries, so these subcommands need cgo (and a C compiler).
func runSpeech([]string) error { return errors.New("speech needs cgo: build with CGO_ENABLED=1") }
func runLoad([]string) error   { return errors.New("load needs cgo: build with CGO_ENABLED=1") }
