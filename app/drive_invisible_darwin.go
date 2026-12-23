//go:build darwin && !ios

package app

import "go.hasen.dev/shirei/cocoabackend"

func setupInvisible() { cocoabackend.SetupInvisible() }
