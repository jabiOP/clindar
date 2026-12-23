package main

import (
	"os"
	"runtime/debug"
	_ "time/tzdata" // embed timezone database so LoadLocation works everywhere

	"github.com/jabiOP/clindar/internal/cli"
)

// version is overwritten at release time with -ldflags "-X main.version=v0.1.0".
var version = "dev"

func main() {
	cli.Version = buildVersion(version)
	os.Exit(cli.Main())
}

// buildVersion is the release version, else the one Go stamped into the build:
// the tag for 'go install …@v0.1.0', or a pseudo-version naming the commit for
// 'make install' from a clone (with "+dirty" if it had uncommitted changes).
func buildVersion(release string) string {
	if release != "dev" {
		return release
	}
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" && info.Main.Version != "(devel)" {
		return info.Main.Version
	}
	return release
}
