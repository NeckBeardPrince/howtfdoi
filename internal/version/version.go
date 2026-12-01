package version

import (
	"runtime/debug"
)

var (
	// Version is set at build time via -ldflags, or read from Go module info
	Version = ""
	// Repository URL for documentation and downloads
	Repository = "https://github.com/NeckBeardPrince/howtfdoi"
)

func init() {
	if Version != "" {
		return
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		Version = info.Main.Version
	} else {
		Version = "unknown"
	}
}
