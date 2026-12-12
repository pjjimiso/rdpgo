{
    description = "rdpgo: TUI for RDP over SSH tunnels";
    inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";

    outputs = { self, nixpkgs }:
        let
            systems = [ "x86_64-linux" "aarch64-linux" ];
            forAll = f: nixpkgs.lib.genAttrs systems (system: f nixpkgs.legacyPackages.${system});
        in {
            packages = forAll (pkgs: rec {
                rdpgo = pkgs.buildGo126Module {
                    pname = "rdpgo";
                    version = self.shortRev or self.dirtyShortRev or "dev";
                    src = self;
                    subPackages = [ "cmd/rdpgo" ];
                    # Update when go.mod/go.sum change: see README.
                    vendorHash = "sha256-ZfAjxdubFu+vLddI3EOSHVrzbRd9uYzDbhJqrLA93yY=";
                    ldflags = [ "-s" "-w" ];
                    meta.mainProgram = "rdpgo";
                };
                default = rdpgo;
            });

            devShells = forAll (pkgs: {
                default = pkgs.mkShell {
                    # socat: fake ssh listener in conn tests.
                    packages = [ pkgs.go_1_26 pkgs.gopls pkgs.socat ];
                };
            });
        };
}
