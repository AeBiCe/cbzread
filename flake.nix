{
  description = "A small, secure comic book reader for CBZ files";

  inputs.nixpkgs.url = "github:NixOS/nixpkgs/nixpkgs-unstable";

  outputs = { self, nixpkgs }:
    let
      systems = [ "x86_64-linux" "aarch64-linux" ];
      each = f: nixpkgs.lib.genAttrs systems (s: f nixpkgs.legacyPackages.${s});
    in
    {
      packages = each (pkgs: {
        default = pkgs.callPackage ./package.nix { };
        bubbles = pkgs.callPackage ./package.nix { withBubbles = true; };
      });

      devShells = each (pkgs: {
        default = pkgs.mkShell {
          inputsFrom = [ self.packages.${pkgs.stdenv.hostPlatform.system}.default ];
          packages = [ pkgs.gopls ];
          # Wayland only; see tags in package.nix.
          GOFLAGS = "-tags=nox11,novulkan";
          LD_LIBRARY_PATH = pkgs.lib.makeLibraryPath [ pkgs.libGL ];
        };
      });
    };
}
