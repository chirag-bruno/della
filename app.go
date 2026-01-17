package main

import (
	"context"
	"fmt"

	"della/internal/daemon"
)

// App struct
type App struct {
	ctx    context.Context
	daemon *daemon.Manager
}

// NewApp creates a new App application struct
func NewApp() *App {
	return &App{
		daemon: daemon.NewManager(),
	}
}

// startup is called when the app starts. The context is saved
// so we can call the runtime methods
func (a *App) startup(ctx context.Context) {
	a.ctx = ctx

	// Start the dellad daemon
	if err := a.daemon.Start(ctx); err != nil {
		fmt.Printf("Warning: Failed to start daemon: %v\n", err)
	}
}

// shutdown is called when the app is closing
func (a *App) shutdown(ctx context.Context) {
	if err := a.daemon.Stop(); err != nil {
		fmt.Printf("Warning: Failed to stop daemon: %v\n", err)
	}
}
