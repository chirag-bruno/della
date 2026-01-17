{
  description = "della - A Wails-based API client with React-TypeScript frontend";

  inputs = {
    nixpkgs.url = "nixpkgs/nixos-25.11";
  };

  outputs = { self, nixpkgs }:
    let
      # System types to support
      supportedSystems = [ "x86_64-linux" "aarch64-linux" "x86_64-darwin" "aarch64-darwin" ];
      
      # Helper function to generate an attribute set for each supported system
      forAllSystems = nixpkgs.lib.genAttrs supportedSystems;
      
      # Import nixpkgs for each system
      pkgs = forAllSystems (system: import nixpkgs {
        inherit system;
      });
    in
    {
      devShells = forAllSystems (system:
        let
          pkgs' = pkgs.${system};
        in
        {
          default = pkgs'.mkShell {
            buildInputs = with pkgs'; [
              # Go (latest from nixpkgs)
              go
              
              # Wails for desktop app development
              wails
              
              # Node.js for frontend development
              nodejs_22
              
              # gRPC tools (for debugging/testing)
              grpcurl
              
              # Task (taskfile) for build automation
              go-task
              
              # Additional development tools
              nodePackages.typescript
            ];

            shellHook = ''
              echo "🖥️  della development environment"
              echo "Go version: $(go version)"
              echo "Wails version: $(wails version 2>/dev/null || echo 'run: wails doctor')"
              echo "Node version: $(node --version)"
              echo "task version: $(go-task --version)"
              echo ""
              echo "Commands:"
              echo "  task dev      - Start development mode (builds dellad first)"
              echo "  task build    - Build production app with bundled dellad"
              echo "  task doctor   - Check Wails dependencies"
            '';
          };
        }
      );
    };
}
