# Della

<div align="center">
  <img src="frontend/src/assets/images/mascot.png" alt="Della mascot" width="200" />
</div>

A desktop application built with [Wails](https://wails.io) (Go + React) that provides a GUI for the `dellad` daemon.

## Architecture

```
della (Wails app)
  └── dellad (embedded daemon, communicates via gRPC)
```

- **Frontend**: React + TypeScript with auto-generated gRPC hooks
- **Backend**: Go with Wails runtime, manages the daemon lifecycle
- **Daemon**: `dellad` binary is embedded at build time and extracted to cache on first run

## Prerequisites

- [Go](https://go.dev/) 1.21+
- [Node.js](https://nodejs.org/) 18+
- [Wails CLI](https://wails.io/docs/gettingstarted/installation) (`go install github.com/wailsapp/wails/v2/cmd/wails@latest`)
- [Task](https://taskfile.dev/) (optional but recommended)

Verify your setup:

```bash
wails doctor
```

## Development

### Quick Start

```bash
# Install frontend dependencies
cd frontend && npm install && cd ..

# Start development mode (builds daemon, generates code, starts app with hot reload)
task dev
```

This will:
1. Build the `dellad` daemon for your platform
2. Generate the Go bridge and TypeScript hooks from gRPC definitions
3. Start Wails in dev mode with hot reload

### Code Generation

When the `dellad` gRPC API changes, regenerate the bridge code:

```bash
task generate
```

This generates:
- `app_gen.go` - Go methods that bridge Wails to gRPC
- `frontend/src/grpc/rpc.ts` - TypeScript types and React hooks
- `frontend/src/grpc/index.ts` - Re-exports

### Building

```bash
# Build for current platform
task build

# Build for macOS (universal binary)
task build:darwin:universal
```

Production builds output to `build/bin/`.

## Project Structure

```
├── app.go              # App lifecycle (startup/shutdown)
├── app_gen.go          # Generated gRPC bridge (DO NOT EDIT)
├── main.go             # Wails entry point
├── cmd/generate/       # Code generator for gRPC bridge
├── internal/
│   ├── bindata/        # Embedded dellad binaries
│   └── daemon/         # Daemon lifecycle manager
├── frontend/
│   └── src/
│       ├── grpc/       # Generated TypeScript hooks (DO NOT EDIT)
│       └── App.tsx     # Main React component
└── Taskfile.yml        # Build automation
```

## Using the gRPC Hooks

The frontend uses auto-generated React hooks to call the daemon:

```tsx
import { useQuery, useMutation, Procedure } from './grpc';

// Query with automatic refetching
const { data, isLoading } = useQuery(Procedure.ListCollections, {});

// Mutation with callbacks
const mutation = useMutation(Procedure.LinkCollection, {
  onSuccess: () => refetch(),
});
mutation.mutate({ path: '/path/to/collection' });
```
