{
    description = "Dev environment with Go 1.26";
    inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixos-unstable";

    outputs = { self, nixpkgs }:
        let
            system = "x86_64-linux";
            pkgs = import nixpkgs { inherit system; };
            go = pkgs.go_1_26;
            gopls = pkgs.gopls;
        in {
            devShells.${system}.default = pkgs.mkShell {
                packages = [ go gopls ];
            };
        };
}
