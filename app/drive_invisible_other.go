//go:build !darwin || ios

package app

func setupInvisible() { SetupQuiet() }
