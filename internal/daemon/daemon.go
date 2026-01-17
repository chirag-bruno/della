package daemon

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sync"
	"time"

	"della/internal/bindata"

	"google.golang.org/grpc"
	"google.golang.org/grpc/credentials/insecure"

	v1 "github.com/chirag-bruno/dellad/gen/proto/v1"
)

const (
	defaultPort    = "50051"
	defaultAddress = "localhost:50051"
	startupTimeout = 10 * time.Second
)

// Manager handles the lifecycle of the dellad daemon process
type Manager struct {
	mu      sync.Mutex
	cmd     *exec.Cmd
	conn    *grpc.ClientConn
	address string

	// gRPC service clients
	Root        v1.RootServiceClient
	Collections v1.CollectionsServiceClient
	Events      v1.EventsServiceClient
	Scenarios   v1.ScenariosServiceClient
	MockServer  v1.MockServerServiceClient
}

// NewManager creates a new daemon manager
func NewManager() *Manager {
	return &Manager{
		address: defaultAddress,
	}
}

// Start launches the dellad daemon and establishes a gRPC connection
func (m *Manager) Start(ctx context.Context) error {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.cmd != nil {
		return fmt.Errorf("daemon already running")
	}

	// Find the dellad binary
	binaryPath, err := m.findBinary()
	if err != nil {
		return fmt.Errorf("failed to find dellad binary: %w", err)
	}

	// Start the daemon process
	m.cmd = exec.CommandContext(ctx, binaryPath, "--port", defaultPort)
	m.cmd.Stdout = os.Stdout
	m.cmd.Stderr = os.Stderr

	if err := m.cmd.Start(); err != nil {
		m.cmd = nil
		return fmt.Errorf("failed to start daemon: %w", err)
	}

	// Wait for the daemon to be ready
	if err := m.waitForReady(ctx); err != nil {
		m.Stop()
		return fmt.Errorf("daemon failed to become ready: %w", err)
	}

	// Initialize gRPC clients
	m.Root = v1.NewRootServiceClient(m.conn)
	m.Collections = v1.NewCollectionsServiceClient(m.conn)
	m.Events = v1.NewEventsServiceClient(m.conn)
	m.Scenarios = v1.NewScenariosServiceClient(m.conn)
	m.MockServer = v1.NewMockServerServiceClient(m.conn)

	return nil
}

// Stop gracefully shuts down the daemon
func (m *Manager) Stop() error {
	m.mu.Lock()
	defer m.mu.Unlock()

	var errs []error

	// Close gRPC connection
	if m.conn != nil {
		if err := m.conn.Close(); err != nil {
			errs = append(errs, fmt.Errorf("failed to close gRPC connection: %w", err))
		}
		m.conn = nil
	}

	// Stop the daemon process
	if m.cmd != nil && m.cmd.Process != nil {
		if err := m.cmd.Process.Signal(os.Interrupt); err != nil {
			// If interrupt fails, try kill
			if killErr := m.cmd.Process.Kill(); killErr != nil {
				errs = append(errs, fmt.Errorf("failed to kill daemon: %w", killErr))
			}
		}
		m.cmd.Wait()
		m.cmd = nil
	}

	// Clear clients
	m.Root = nil
	m.Collections = nil
	m.Events = nil
	m.Scenarios = nil
	m.MockServer = nil

	if len(errs) > 0 {
		return errs[0]
	}
	return nil
}

// IsRunning returns true if the daemon is running
func (m *Manager) IsRunning() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.cmd != nil && m.cmd.Process != nil
}

// findBinary locates the dellad binary
func (m *Manager) findBinary() (string, error) {
	// Priority 1: Try to extract from embedded binary
	if bindata.HasEmbeddedBinary() {
		path, err := bindata.GetDaemonBinary()
		if err == nil {
			return path, nil
		}
		// Log but continue to fallback options
		fmt.Printf("Warning: failed to extract embedded binary: %v\n", err)
	}

	// Priority 2: Check alongside the executable (for development)
	execPath, err := os.Executable()
	if err == nil {
		execDir := filepath.Dir(execPath)
		binaryName := "dellad"
		if runtime.GOOS == "windows" {
			binaryName = "dellad.exe"
		}

		searchPaths := []string{
			filepath.Join(execDir, binaryName),
			filepath.Join(execDir, "..", "Resources", binaryName), // macOS app bundle
		}

		for _, path := range searchPaths {
			if _, err := os.Stat(path); err == nil {
				return path, nil
			}
		}
	}

	// Priority 3: Check PATH
	binaryName := "dellad"
	if runtime.GOOS == "windows" {
		binaryName = "dellad.exe"
	}
	if path, err := exec.LookPath(binaryName); err == nil {
		return path, nil
	}

	return "", fmt.Errorf("dellad binary not found: no embedded binary and not in PATH")
}

// waitForReady waits for the daemon to be ready to accept connections
func (m *Manager) waitForReady(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, startupTimeout)
	defer cancel()

	var lastErr error
	ticker := time.NewTicker(100 * time.Millisecond)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			if lastErr != nil {
				return fmt.Errorf("timeout waiting for daemon: %w", lastErr)
			}
			return ctx.Err()
		case <-ticker.C:
			conn, err := grpc.NewClient(
				m.address,
				grpc.WithTransportCredentials(insecure.NewCredentials()),
			)
			if err != nil {
				lastErr = err
				continue
			}

			// Try a health check
			client := v1.NewRootServiceClient(conn)
			_, err = client.Health(ctx, &v1.HealthRequest{})
			if err != nil {
				conn.Close()
				lastErr = err
				continue
			}

			m.conn = conn
			return nil
		}
	}
}
