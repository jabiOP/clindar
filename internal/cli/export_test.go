package cli

import (
	"context"
	"log/slog"
)

// DaemonSync is one round of the daemon, for the tests outside this package.
func DaemonSync(app *App) func(context.Context) error {
	return daemonSync(app, slog.New(slog.DiscardHandler))
}
