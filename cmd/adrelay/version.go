package main

import "runtime/debug"

// version is the release, set by the release build with
// -ldflags "-X main.version=v0.1.0"; empty means a go install or a local
// build, whose version the module info gives.
var version string

// releaseVersion is the release set at build time, else the module version
// a go install recorded, else devel for a build from a checkout.
func releaseVersion() string {
	if version != "" {
		return version
	}
	if info, ok := debug.ReadBuildInfo(); ok {
		if v := info.Main.Version; v != "" && v != "(devel)" {
			return v
		}
	}
	return "devel"
}
