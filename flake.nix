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

        # Has what the tests of the windows need, also on a computer without a screen or
        # a graphics card: nix develop .#test -c go test ./...
        test = pkgs.mkShell {
          inputsFrom = [ self.packages.${pkgs.stdenv.hostPlatform.system}.default ];
          packages = [ pkgs.sway-unwrapped pkgs.wtype ];
          GOFLAGS = "-tags=nox11,novulkan";
          LD_LIBRARY_PATH = pkgs.lib.makeLibraryPath [ pkgs.libGL ];
          CBZREAD_TEST_WINDOWS = "1"; # They fail if they cannot run.
          __EGL_VENDOR_LIBRARY_FILENAMES = "${pkgs.mesa}/share/glvnd/egl_vendor.d/50_mesa.json";
          LIBGL_DRIVERS_PATH = "${pkgs.mesa}/lib/dri";
        };
      });
    };
}
