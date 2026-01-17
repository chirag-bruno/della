package bindata

import (
	"embed"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
)

//go:embed bin/*
var binFS embed.FS

// GetDaemonBinary returns the path to the extracted dellad binary.
// It extracts the embedded binary to a cache directory if not already present.
func GetDaemonBinary() (string, error) {
	binaryName := "dellad"
	if runtime.GOOS == "windows" {
		binaryName = "dellad.exe"
	}

	// Determine the platform-specific binary path in the embedded FS
	embeddedPath := fmt.Sprintf("bin/%s-%s/%s", runtime.GOOS, runtime.GOARCH, binaryName)

	// Get cache directory for extracted binary
	cacheDir, err := getCacheDir()
	if err != nil {
		return "", fmt.Errorf("failed to get cache directory: %w", err)
	}

	extractedPath := filepath.Join(cacheDir, binaryName)

	// Check if binary already exists and matches embedded version
	if needsExtraction(embeddedPath, extractedPath) {
		if err := extractBinary(embeddedPath, extractedPath); err != nil {
			return "", fmt.Errorf("failed to extract binary: %w", err)
		}
	}

	return extractedPath, nil
}

// getCacheDir returns the cache directory for della
func getCacheDir() (string, error) {
	var baseDir string

	switch runtime.GOOS {
	case "darwin":
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		baseDir = filepath.Join(home, "Library", "Caches", "della")
	case "windows":
		baseDir = filepath.Join(os.Getenv("LOCALAPPDATA"), "della", "cache")
	default: // Linux and others
		cacheHome := os.Getenv("XDG_CACHE_HOME")
		if cacheHome == "" {
			home, err := os.UserHomeDir()
			if err != nil {
				return "", err
			}
			cacheHome = filepath.Join(home, ".cache")
		}
		baseDir = filepath.Join(cacheHome, "della")
	}

	// Create directory if it doesn't exist
	if err := os.MkdirAll(baseDir, 0755); err != nil {
		return "", err
	}

	return baseDir, nil
}

// needsExtraction checks if the binary needs to be extracted
func needsExtraction(embeddedPath, extractedPath string) bool {
	// Check if extracted file exists
	extractedInfo, err := os.Stat(extractedPath)
	if os.IsNotExist(err) {
		return true
	}
	if err != nil {
		return true
	}

	// Check if embedded file exists
	embeddedInfo, err := fs.Stat(binFS, embeddedPath)
	if err != nil {
		return true
	}

	// Compare sizes (simple check - could add hash comparison for more robustness)
	return extractedInfo.Size() != embeddedInfo.Size()
}

// extractBinary extracts the embedded binary to the target path
func extractBinary(embeddedPath, extractedPath string) error {
	// Open embedded file
	embeddedFile, err := binFS.Open(embeddedPath)
	if err != nil {
		return fmt.Errorf("failed to open embedded binary: %w", err)
	}
	defer embeddedFile.Close()

	// Create target directory if needed
	if err := os.MkdirAll(filepath.Dir(extractedPath), 0755); err != nil {
		return fmt.Errorf("failed to create target directory: %w", err)
	}

	// Create target file
	targetFile, err := os.OpenFile(extractedPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0755)
	if err != nil {
		return fmt.Errorf("failed to create target file: %w", err)
	}
	defer targetFile.Close()

	// Copy contents
	if _, err := io.Copy(targetFile, embeddedFile); err != nil {
		return fmt.Errorf("failed to copy binary: %w", err)
	}

	return nil
}

// HasEmbeddedBinary checks if the binary for the current platform is embedded
func HasEmbeddedBinary() bool {
	binaryName := "dellad"
	if runtime.GOOS == "windows" {
		binaryName = "dellad.exe"
	}
	embeddedPath := fmt.Sprintf("bin/%s-%s/%s", runtime.GOOS, runtime.GOARCH, binaryName)

	_, err := fs.Stat(binFS, embeddedPath)
	return err == nil
}
